package main

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Binding/capabilities are caller-supplied preview evidence, not a saved grant
// or a remote permission probe. Neither guard promises an apply-time reread.
type taskPlanningPreviewRequest struct {
	SchemaVersion           int                       `json:"schema_version"`
	LocalProject            string                    `json:"local_project"`
	MissionID               string                    `json:"mission_id"`
	TaskID                  string                    `json:"task_id"`
	ExpectedSourceRevision  string                    `json:"expected_source_revision,omitempty"`
	ExpectedMissionRevision string                    `json:"expected_mission_revision,omitempty"`
	Binding                 planningsync.Binding      `json:"binding"`
	Capabilities            planningsync.Capabilities `json:"capabilities"`
	Operation               planningsync.Operation    `json:"operation"`
}

// Parent revision/omissions are separately named read evidence, not Task
// fields or common approval-digest coverage. No sibling Task text is emitted.
type taskPlanningSource struct {
	Source          planningsync.PlanningObject `json:"source"`
	Parent          planningsync.ObjectRef      `json:"parent"`
	ParentRevision  string                      `json:"parent_revision"`
	ParentOmissions []roadmapsource.Omission    `json:"parent_omissions"`
}

func previewRegisteredTask(request taskPlanningPreviewRequest) (taskPlanningSource, planningsync.Preview, error) {
	var source taskPlanningSource
	var preview planningsync.Preview
	if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return source, preview, err
	}
	if request.TaskID == "" {
		return source, preview, fmt.Errorf("exact durable Task id is required; positions and titles are not identities")
	}
	manifest, mission, err := readRegisteredPlanningMission(request.LocalProject, request.MissionID)
	if err != nil {
		return source, preview, err
	}
	// Task identities are project-wide. ProjectMission validates only its parent,
	// which would otherwise miss a duplicate or corrupt ID in a sibling Mission.
	if err := registry.ValidateTaskIDs(manifest.Missions); err != nil {
		return source, preview, err
	}
	parent, err := roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
	if err != nil {
		return source, preview, err
	}
	found := false
	for _, task := range parent.Tasks {
		if task.Ref.ID == request.TaskID {
			source = taskPlanningSource{Source: task, Parent: parent.Source.Ref, ParentRevision: parent.Source.Revision, ParentOmissions: parent.Omissions}
			found = true
			break
		}
	}
	if !found {
		return source, preview, fmt.Errorf("durable Task id is absent from the named authored Mission; positions, titles and other parents are refused")
	}
	if request.ExpectedSourceRevision != "" && request.ExpectedSourceRevision != source.Source.Revision {
		return source, preview, fmt.Errorf("authored Task source changed or expected revision is invalid; reopen the preview before review")
	}
	if request.ExpectedMissionRevision != "" && request.ExpectedMissionRevision != source.ParentRevision {
		return source, preview, fmt.Errorf("authored parent Mission changed or expected revision is invalid; reopen the preview before review")
	}
	mapping := request.Binding.Mapping.Kinds[planningsync.KindTask]
	if (mapping.ProjectionMode == planningsync.ProjectionManagedBlock || mapping.ProjectionMode == planningsync.ProjectionProperty) && request.Binding.RemoteObject == nil {
		return source, preview, fmt.Errorf("authored embedded Task preview requires an exact bound parent remote object; no existing parent target is inferred")
	}
	preview, err = planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	return source, preview, err
}
