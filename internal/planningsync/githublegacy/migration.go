// Package githublegacy plans a lossless migration from Commandem's shipped
// Mission-to-GitHub-Issue fields into Planning Sync binding state. It is pure:
// resolving the repository, reading/writing stores, and contacting GitHub stay
// with the eventual adapter and shared Connections engine.
package githublegacy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

const (
	Provider        = "github"
	RemoteKindIssue = "issue"
	MappingVersion  = "github-legacy-v1"
)

// ExistingBinding is the identity-bearing subset the migration needs from the
// future shared binding store. It deliberately excludes credentials.
type ExistingBinding struct {
	BindingID       string                 `json:"binding_id"`
	Source          planningsync.ObjectRef `json:"source"`
	RemoteContainer string                 `json:"remote_container"`
	RemoteKind      string                 `json:"remote_kind"`
	RemoteID        string                 `json:"remote_id"`
}

// Seed preserves every legacy identity/stamp needed to continue reconciling
// without creating a duplicate GitHub issue.
type Seed struct {
	BindingID            string                 `json:"binding_id"`
	Source               planningsync.ObjectRef `json:"source"`
	RemoteContainer      string                 `json:"remote_container"`
	RemoteKind           string                 `json:"remote_kind"`
	RemoteID             string                 `json:"remote_id"`
	MappingVersion       string                 `json:"mapping_version"`
	LegacySyncHash       string                 `json:"legacy_sync_hash,omitempty"`
	LegacySyncedAt       string                 `json:"legacy_synced_at,omitempty"`
	CurrentLocalRevision string                 `json:"current_local_revision"`
	NeedsReconcile       bool                   `json:"needs_reconcile"`
}

// Disposition is one deterministic migration decision.
type Disposition string

const (
	DispositionCreate   Disposition = "create"
	DispositionReuse    Disposition = "reuse"
	DispositionSkip     Disposition = "skip"
	DispositionConflict Disposition = "conflict"
)

// Entry records a decision for one legacy Mission in authored order.
type Entry struct {
	MissionIndex int         `json:"mission_index"`
	Disposition  Disposition `json:"disposition"`
	Seed         *Seed       `json:"seed,omitempty"`
	Reason       string      `json:"reason,omitempty"`
}

// Plan is reviewable and side-effect free. Blocked is true when any ambiguous
// identity would make an automatic migration unsafe.
type Plan struct {
	Project         string  `json:"project"`
	RemoteContainer string  `json:"remote_container"`
	Entries         []Entry `json:"entries"`
	Blocked         bool    `json:"blocked"`
}

// BuildPlan converts legacy issue links into binding seeds. repository must be
// the already-resolved owner/repo (or equivalent stable container identity):
// the old fields store only an issue number, so guessing a repository here
// could bind a Mission to the wrong remote object.
func BuildPlan(project, repository string, missions []registry.Mission, existing []ExistingBinding) (Plan, error) {
	project = strings.TrimSpace(project)
	repository = strings.TrimSpace(repository)
	if project == "" {
		return Plan{}, fmt.Errorf("project is required")
	}
	if repository == "" {
		return Plan{}, fmt.Errorf("resolved GitHub repository is required; legacy issue numbers are not globally unique")
	}
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repository, " \t\r\n") || strings.HasSuffix(repository, ".git") {
		return Plan{}, fmt.Errorf("resolved GitHub repository must be the exact owner/repo identity")
	}

	plan := Plan{Project: project, RemoteContainer: repository, Entries: make([]Entry, 0, len(missions))}
	bySource := make(map[string]ExistingBinding, len(existing))
	byRemote := make(map[string]ExistingBinding, len(existing))
	for _, binding := range existing {
		if binding.Source.Project == "" || binding.Source.ID == "" || binding.BindingID == "" {
			return Plan{}, fmt.Errorf("existing binding has incomplete identity")
		}
		if strings.TrimSpace(binding.RemoteContainer) == "" || strings.TrimSpace(binding.RemoteKind) == "" || strings.TrimSpace(binding.RemoteID) == "" {
			return Plan{}, fmt.Errorf("existing binding %q has incomplete remote identity", binding.BindingID)
		}
		sourceKey := objectKey(binding.Source)
		remoteKey := remoteKey(binding.RemoteContainer, binding.RemoteKind, binding.RemoteID)
		if prior, ok := bySource[sourceKey]; ok && prior.BindingID != binding.BindingID {
			return Plan{}, fmt.Errorf("source %s has multiple existing bindings", sourceKey)
		}
		if prior, ok := byRemote[remoteKey]; ok && prior.BindingID != binding.BindingID {
			return Plan{}, fmt.Errorf("remote %s has multiple existing bindings", remoteKey)
		}
		bySource[sourceKey] = binding
		byRemote[remoteKey] = binding
	}

	legacyRemoteOwner := make(map[string]planningsync.ObjectRef)
	legacySourceRemote := make(map[string]string)
	for i, mission := range missions {
		entry := Entry{MissionIndex: i + 1}
		if mission.Issue <= 0 {
			entry.Disposition = DispositionSkip
			entry.Reason = "Mission has no legacy GitHub issue link"
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		if strings.TrimSpace(mission.Id) == "" {
			entry.Disposition = DispositionConflict
			entry.Reason = "linked Mission has no durable id"
			plan.Blocked = true
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		source := planningsync.ObjectRef{Project: project, Kind: planningsync.KindMission, ID: mission.Id}
		remoteID := strconv.Itoa(mission.Issue)
		rKey := remoteKey(repository, RemoteKindIssue, remoteID)
		sKey := objectKey(source)
		if prior, ok := legacySourceRemote[sKey]; ok {
			entry.Disposition = DispositionConflict
			entry.Reason = fmt.Sprintf("durable Mission id %s appears more than once (issues %s and %s)", source.ID, prior, remoteID)
			plan.Blocked = true
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		legacySourceRemote[sKey] = remoteID
		if prior, ok := legacyRemoteOwner[rKey]; ok && prior != source {
			entry.Disposition = DispositionConflict
			entry.Reason = fmt.Sprintf("issue #%d is linked by both %s and %s", mission.Issue, prior.ID, source.ID)
			plan.Blocked = true
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		legacyRemoteOwner[rKey] = source

		seed := Seed{
			BindingID:            stableBindingID(project, repository, mission.Id),
			Source:               source,
			RemoteContainer:      repository,
			RemoteKind:           RemoteKindIssue,
			RemoteID:             remoteID,
			MappingVersion:       MappingVersion,
			LegacySyncHash:       mission.SyncHash,
			LegacySyncedAt:       mission.SyncedAt,
			CurrentLocalRevision: roadmap.MissionFingerprint(mission),
		}
		seed.NeedsReconcile = seed.LegacySyncHash == "" || seed.LegacySyncHash != seed.CurrentLocalRevision

		if current, ok := bySource[sKey]; ok {
			if !sameRemote(current, repository, RemoteKindIssue, remoteID) {
				entry.Disposition = DispositionConflict
				entry.Reason = fmt.Sprintf("Mission already binds to %s/%s/%s", current.RemoteContainer, current.RemoteKind, current.RemoteID)
				plan.Blocked = true
				plan.Entries = append(plan.Entries, entry)
				continue
			}
			seed.BindingID = current.BindingID
			entry.Disposition = DispositionReuse
			entry.Seed = &seed
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		if current, ok := byRemote[rKey]; ok && current.Source != source {
			entry.Disposition = DispositionConflict
			entry.Reason = fmt.Sprintf("issue #%d already binds to %s", mission.Issue, current.Source.ID)
			plan.Blocked = true
			plan.Entries = append(plan.Entries, entry)
			continue
		}
		entry.Disposition = DispositionCreate
		entry.Seed = &seed
		plan.Entries = append(plan.Entries, entry)
	}
	return plan, nil
}

func stableBindingID(project, repository, missionID string) string {
	sum := sha256.Sum256([]byte(project + "\x00" + repository + "\x00" + missionID))
	return "github-plan-" + hex.EncodeToString(sum[:8])
}

func objectKey(ref planningsync.ObjectRef) string {
	return ref.Project + "\x00" + string(ref.Kind) + "\x00" + ref.ID
}

func remoteKey(container, kind, id string) string {
	return container + "\x00" + kind + "\x00" + id
}

func sameRemote(binding ExistingBinding, container, kind, id string) bool {
	return binding.RemoteContainer == container && binding.RemoteKind == kind && binding.RemoteID == id
}
