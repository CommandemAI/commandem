// Package roadmapsource projects Commandem's authored roadmap objects into the
// provider-neutral Planning Sync contract. Provider mappings and transport stay
// outside this package.
package roadmapsource

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// OmissionKind names authored state that cannot yet enter the common Planning
// object without inventing identity or bypassing an existing binding owner.
type OmissionKind string

const (
	OmissionTaskIdentity    OmissionKind = "task_identity"
	OmissionRemoteBinding   OmissionKind = "remote_binding"
	OmissionMissionComments OmissionKind = "mission_comments"
)

// Omission keeps an incomplete source projection reviewable. It contains no
// task text, remote URL, or credential-bearing value.
type Omission struct {
	Kind   OmissionKind `json:"kind"`
	Count  int          `json:"count"`
	Reason string       `json:"reason"`
}

// MissionProjection is the common Mission source, its durably identified Task
// sources, and every intentionally deferred authored part. Callers project
// Tasks through the reviewed provider mapping just like Source; Omissions must
// remain visible beside those previews. Empty lists encode as [] rather than
// null so CLI and app consumers do not need compatibility branches.
type MissionProjection struct {
	Source    planningsync.PlanningObject   `json:"source"`
	Tasks     []planningsync.PlanningObject `json:"tasks"`
	Omissions []Omission                    `json:"omissions"`
}

// ProjectMission converts one roadmap Mission into an immutable common source
// revision. Campaign titles are resolved against the supplied roadmap because
// the common contract accepts only durable parent identities. Legacy ordinal
// Mission references are refused for the same reason.
func ProjectMission(project string, mission registry.Mission, campaigns []registry.Campaign) (MissionProjection, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return MissionProjection{}, fmt.Errorf("project identity is required")
	}
	if !validDurableID(mission.Id, "m-") {
		return MissionProjection{}, fmt.Errorf("Mission requires a durable m-xxxxxxxx id before Planning projection")
	}
	if err := registry.ValidateTaskIDs([]registry.Mission{mission}); err != nil {
		return MissionProjection{}, err
	}

	source := planningsync.PlanningObject{
		Ref:    planningsync.ObjectRef{Project: project, Kind: planningsync.KindMission, ID: mission.Id},
		Fields: make(map[planningsync.Field]string),
	}
	putField(source.Fields, planningsync.FieldTitle, mission.Title)
	putField(source.Fields, planningsync.FieldDescription, mission.Note)
	putField(source.Fields, planningsync.FieldStatus, mission.Status)
	putField(source.Fields, planningsync.FieldDue, mission.Due)
	putField(source.Fields, planningsync.FieldPlannedStart, mission.PlannedStart)
	putField(source.Fields, planningsync.FieldPlannedEnd, mission.PlannedEnd)
	if mission.Priority != nil {
		putField(source.Fields, planningsync.FieldPriority, strconv.Itoa(*mission.Priority))
	}
	putField(source.Fields, planningsync.FieldEstimate, mission.Estimate)
	putField(source.Fields, planningsync.FieldDesign, mission.Design)

	parent, err := campaignParent(project, mission.Campaign, campaigns)
	if err != nil {
		return MissionProjection{}, err
	}
	source.Parent = parent

	seenDependencies := make(map[planningsync.ObjectRef]bool, len(mission.DependsOn))
	for _, raw := range mission.DependsOn {
		ref, ok := roadmap.ParseRef(strings.TrimSpace(raw))
		if !ok || ref.ID == "" {
			return MissionProjection{}, fmt.Errorf("dependency %q is not a durable Project@m-xxxxxxxx reference", raw)
		}
		target := planningsync.ObjectRef{Project: ref.Project, Kind: planningsync.KindMission, ID: ref.ID}
		if target == source.Ref {
			return MissionProjection{}, fmt.Errorf("Mission %s cannot depend on itself", mission.Id)
		}
		if seenDependencies[target] {
			return MissionProjection{}, fmt.Errorf("duplicate dependency %q", raw)
		}
		seenDependencies[target] = true
		source.Relations = append(source.Relations, planningsync.Relation{Kind: planningsync.RelationDependsOn, Target: target})
	}
	sort.Slice(source.Relations, func(i, j int) bool {
		a, b := source.Relations[i].Target, source.Relations[j].Target
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.ID < b.ID
	})
	projection := MissionProjection{Source: source, Tasks: []planningsync.PlanningObject{}, Omissions: []Omission{}}
	missingTaskIDs := 0
	for index, task := range mission.Tasks {
		if task.Id == "" {
			missingTaskIDs++
			continue
		}
		taskSource := planningsync.PlanningObject{
			Ref:    planningsync.ObjectRef{Project: project, Kind: planningsync.KindTask, ID: task.Id},
			Parent: &planningsync.ObjectRef{Project: project, Kind: planningsync.KindMission, ID: mission.Id},
			Fields: map[planningsync.Field]string{
				planningsync.FieldTitle:  task.Title,
				planningsync.FieldStatus: task.TaskState(),
				planningsync.FieldOrder:  strconv.Itoa(index + 1),
			},
			Relations: []planningsync.Relation{},
		}
		taskSource.Revision, err = planningObjectRevision(taskSource)
		if err != nil {
			return MissionProjection{}, err
		}
		projection.Tasks = append(projection.Tasks, taskSource)
	}
	if missingTaskIDs > 0 {
		projection.Omissions = append(projection.Omissions, Omission{
			Kind: OmissionTaskIdentity, Count: missingTaskIDs,
			Reason: "roadmap tasks have no durable ids; synthesizing ids from titles or positions would break round-trip identity",
		})
	}
	if mission.Issue > 0 {
		projection.Omissions = append(projection.Omissions, Omission{
			Kind: OmissionRemoteBinding, Count: 1,
			Reason: "legacy Issue identity is repository-scoped and remains owned by the reviewed Planning binding migration",
		})
	}
	if len(mission.Comments) > 0 {
		projection.Omissions = append(projection.Omissions, Omission{
			Kind: OmissionMissionComments, Count: len(mission.Comments),
			Reason: "Mission comments remain owned by the collaboration thread contract; they are not merged into the Planning description",
		})
	}
	projection.Source.Revision, err = sourceRevision(projection.Source, projection.Omissions, mission.Tasks, mission.Comments, mission.Issue)
	if err != nil {
		return MissionProjection{}, err
	}
	return projection, nil
}

func planningObjectRevision(source planningsync.PlanningObject) (string, error) {
	source.Revision = ""
	raw, err := json.Marshal(source)
	if err != nil {
		return "", fmt.Errorf("encode roadmap Planning object: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func campaignParent(project, title string, campaigns []registry.Campaign) (*planningsync.ObjectRef, error) {
	if strings.TrimSpace(title) == "" {
		return nil, nil
	}
	var match *registry.Campaign
	for i := range campaigns {
		if campaigns[i].Title != title {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("Campaign title %q is ambiguous; Planning projection requires one durable parent", title)
		}
		match = &campaigns[i]
	}
	if match == nil {
		return nil, fmt.Errorf("Campaign %q does not resolve in this roadmap", title)
	}
	if !validDurableID(match.Id, "c-") {
		return nil, fmt.Errorf("Campaign %q requires a durable c-xxxxxxxx id before Planning projection", title)
	}
	return &planningsync.ObjectRef{Project: project, Kind: planningsync.KindCampaign, ID: match.Id}, nil
}

func putField(fields map[planningsync.Field]string, field planningsync.Field, value string) {
	if strings.TrimSpace(value) != "" {
		fields[field] = value
	}
}

type revisionOmission struct {
	Kind  OmissionKind `json:"kind"`
	Count int          `json:"count"`
}

type revisionTask struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	State string `json:"state"`
}

func sourceRevision(source planningsync.PlanningObject, omissions []Omission, tasks []registry.MissionTask, comments []registry.MissionComment, legacyIssue int) (string, error) {
	source.Revision = ""
	envelope := struct {
		Source    planningsync.PlanningObject `json:"source"`
		Omissions []revisionOmission          `json:"omissions"`
		Tasks     []revisionTask              `json:"tasks"`
		// Omitted comments bind the source hash but are never serialized into
		// the projection response. Omit an empty thread to retain revisions
		// for sources reviewed before this additive omission was supported.
		Comments []registry.MissionComment `json:"comments,omitempty"`
		// Bind the omitted local link without inferring a remote target. Keep
		// no-link revisions compatible with the earlier envelope.
		LegacyIssue int `json:"legacy_issue,omitempty"`
	}{Source: source, Omissions: make([]revisionOmission, 0, len(omissions)), Tasks: make([]revisionTask, 0, len(tasks)), Comments: comments}
	if legacyIssue > 0 {
		envelope.LegacyIssue = legacyIssue
	}
	for _, omission := range omissions {
		envelope.Omissions = append(envelope.Omissions, revisionOmission{Kind: omission.Kind, Count: omission.Count})
	}
	for _, task := range tasks {
		envelope.Tasks = append(envelope.Tasks, revisionTask{ID: task.Id, Title: task.Title, State: task.TaskState()})
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return "", fmt.Errorf("encode Mission Planning source: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func validDurableID(id, prefix string) bool {
	if len(id) != len(prefix)+8 || !strings.HasPrefix(id, prefix) {
		return false
	}
	for _, r := range id[len(prefix):] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
