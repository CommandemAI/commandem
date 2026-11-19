package main

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
)

// missionPlanningPlanRequest reuses the Mission preview read seam but routes the
// WHOLE authored Mission -- its own fields, dates, design and dependencies PLUS
// every identified Task -- through the common projection preview in one
// reviewable bundle. Binding/capabilities stay caller-supplied preview evidence,
// never a saved grant, a send approval or a live permission probe. It is a read
// seam only; the legacy roadmap --promote/--sync Issue path is untouched.
type missionPlanningPlanRequest = missionPlanningPreviewRequest

// missionTaskPlanPreview is one identified Task routed through the common
// projection preview, keyed by its durable identity and immutable revision. No
// sibling Task text is duplicated here; the preview itself carries the reviewed
// writes, coercions and losses.
type missionTaskPlanPreview struct {
	Source   planningsync.ObjectRef `json:"source"`
	Revision string                 `json:"revision"`
	Preview  planningsync.Preview   `json:"preview"`
}

// missionPlanningPlan is the whole-Mission projection bundle. Mission is the
// Mission object preview; Tasks are the per-Task previews; Omissions (inside
// MissionSource) keep every deferred authored part visible -- unidentified
// tasks, the legacy remote Issue link, and comments owned by the collaboration
// thread. TasksRouted plus TasksDeferred DECLARE when the checklist cannot
// project under the supplied binding rather than silently dropping it. Blocked
// is true when the Mission OR any routed Task carries a blocking loss, so the
// whole bundle cannot be approved while it is set.
type missionPlanningPlan struct {
	MissionSource roadmapsource.MissionProjection `json:"mission_source"`
	Mission       planningsync.Preview            `json:"mission"`
	Tasks         []missionTaskPlanPreview        `json:"tasks"`
	TasksRouted   bool                            `json:"tasks_routed"`
	TasksDeferred string                          `json:"tasks_deferred,omitempty"`
	Blocked       bool                            `json:"blocked"`
}

// previewRegisteredMissionPlan projects one exact registered Mission and routes
// its own fields and every identified Task through the common PreviewProjection
// contract. A Task that cannot project under the binding is a hard reopen error
// (never a silent drop); a binding that simply does not map the Task kind, or an
// embedded Task mapping with no bound parent remote object, is a DECLARED
// deferral so the reviewer sees the checklist is not covered. Unsupported
// individual fields remain visible as Losses inside each preview.
func previewRegisteredMissionPlan(request missionPlanningPlanRequest) (missionPlanningPlan, error) {
	var plan missionPlanningPlan
	if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return plan, err
	}
	manifest, mission, err := readRegisteredPlanningMission(request.LocalProject, request.MissionID)
	if err != nil {
		return plan, err
	}
	source, err := roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
	if err != nil {
		return plan, err
	}
	if request.ExpectedSourceRevision != "" && request.ExpectedSourceRevision != source.Source.Revision {
		return plan, fmt.Errorf("authored Mission source changed or expected revision is invalid; reopen the preview before review")
	}
	missionPreview, err := planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	if err != nil {
		return plan, err
	}
	plan.MissionSource = source
	plan.Mission = missionPreview
	plan.Tasks = []missionTaskPlanPreview{}
	plan.TasksRouted = true
	plan.Blocked = missionPreview.Blocked

	if len(source.Tasks) == 0 {
		return plan, nil
	}
	taskMapping, mapped := request.Binding.Mapping.Kinds[planningsync.KindTask]
	if !mapped {
		plan.TasksRouted = false
		plan.TasksDeferred = "binding does not map the Task kind; the Mission's checklist cannot project under this binding"
		return plan, nil
	}
	// Mirror the single-Task preview guard: an embedded (managed-block or
	// property) Task mutates its parent's remote object, so without an exact
	// bound parent remote no concrete target exists. Declare the deferral rather
	// than infer a parent or fail the whole Mission preview.
	if (taskMapping.ProjectionMode == planningsync.ProjectionManagedBlock || taskMapping.ProjectionMode == planningsync.ProjectionProperty) && request.Binding.RemoteObject == nil {
		plan.TasksRouted = false
		plan.TasksDeferred = "embedded Task projection requires an exact bound parent remote object; no existing parent target is inferred"
		return plan, nil
	}
	for _, task := range source.Tasks {
		preview, err := planningsync.PreviewProjection(task, request.Binding, request.Capabilities, request.Operation)
		if err != nil {
			return missionPlanningPlan{}, fmt.Errorf("Task %s cannot project under this binding: %w", task.Ref.ID, err)
		}
		plan.Tasks = append(plan.Tasks, missionTaskPlanPreview{Source: task.Ref, Revision: task.Revision, Preview: preview})
		if preview.Blocked {
			plan.Blocked = true
		}
	}
	return plan, nil
}
