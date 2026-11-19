package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

const missionPlanManifest = `name = "Mission Plan Fixture"
[[campaign]]
id = "c-87654321"
title = "Release"
[[mission]]
id = "m-1234abcd"
title = "Route the whole mission"
status = "now"
note = "Authored description"
campaign = "Release"
due = "2026-10-09"
planned_start = "2026-10-03"
planned_end = "2026-10-08"
priority = 0
estimate = "M"
design = "docs/design-fixture.md"
depends_on = ["Other@m-11111111"]
issue = 42
[[mission.task]]
id = "t-11111111"
title = "Identified task"
[[mission.task]]
title = "Legacy task"
[[mission.comment]]
text = "thread-only-content"
at = "2026-10-03T21:00:00Z"
`

// missionPlanBinding maps BOTH the Mission (object) and the Task (managed block
// inside the Mission's remote object body) in one profile, with the Mission's
// remote object bound. estimate/order are deliberately left unmapped/unwritable
// so the bundle must DECLARE them as losses rather than silently drop them.
func missionPlanBinding() (planningsync.Binding, planningsync.Capabilities) {
	binding := planningsync.Binding{
		ID:              "mission-plan-binding",
		Connection:      planningsync.ConnectionRef{Provider: "fake", Account: "account", Profile: "Profile"},
		LocalProject:    "Mission Plan Fixture",
		RemoteContainer: "owner/repo",
		Direction:       planningsync.DirectionBidirectional,
		Authority:       planningsync.AuthorityLocalPrimary,
		Mapping: planningsync.MappingProfile{Version: "mission-plan-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {
				RemoteKind: "work_item", ProjectionMode: planningsync.ProjectionObject,
				Fields: map[planningsync.Field]string{
					planningsync.FieldTitle:  "title",
					planningsync.FieldStatus: "state",
					planningsync.FieldParent: "parent",
					planningsync.FieldDue:    "due",
					planningsync.FieldDesign: "design",
				},
				Relations: map[planningsync.RelationKind]string{planningsync.RelationDependsOn: "depends_on"},
			},
			planningsync.KindTask: {
				RemoteKind: "work_item", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body",
				Fields: map[planningsync.Field]string{
					planningsync.FieldTitle:  "checklist_label",
					planningsync.FieldStatus: "checked",
					planningsync.FieldOrder:  "checklist_order",
				},
			},
		}},
		RemoteObject: &planningsync.RemoteObjectRef{
			Source:     planningsync.ObjectRef{Project: "Mission Plan Fixture", Kind: planningsync.KindMission, ID: "m-1234abcd"},
			RemoteKind: "work_item", RemoteID: "42",
		},
	}
	caps := planningsync.Capabilities{Provider: "fake", EvidenceRevision: "mission-plan-fixture", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {
			RemoteKinds: []string{"work_item"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
			Operations: []planningsync.Operation{planningsync.OperationUpdate},
			// estimate intentionally absent so a populated-but-unmapped field is a loss.
			WritableFields: []string{"title", "state", "parent", "due", "design"}, WritableRelations: []string{"depends_on"},
			SupportsParent: true, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
		},
		planningsync.KindTask: {
			RemoteKinds: []string{"work_item"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock},
			Operations: []planningsync.Operation{planningsync.OperationUpdate},
			// checklist_order intentionally not writable so the Task's order is a loss.
			WritableFields: []string{"body", "checklist_label", "checked"},
			SupportsParent: false, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported},
		},
	}}
	return binding, caps
}

func missionPlanFixture(t *testing.T) (string, missionPlanningPlanRequest) {
	t.Helper()
	supportDir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", supportDir)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(missionPlanManifest), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Mission Plan Fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	binding, caps := missionPlanBinding()
	return dir, missionPlanningPlanRequest{
		SchemaVersion: 1, LocalProject: "Mission Plan Fixture", MissionID: "m-1234abcd",
		Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate,
	}
}

// TestPlanningMissionPlanRoutesFieldsTasksAndDeclaresLosses is the whole-Mission
// projection gate: the Mission's own fields/dates/design/dependencies AND every
// identified Task flow through the common PreviewProjection, remote links and
// comments are declared omissions, and populated-but-unsupported fields become
// visible losses rather than silent drops.
func TestPlanningMissionPlanRoutesFieldsTasksAndDeclaresLosses(t *testing.T) {
	dir, request := missionPlanFixture(t)
	before, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	path := writePlanningSyncFixture(t, "mission-plan.json", request)
	code, out := execVerb(t, "sync", "planning", "--preview-mission-plan", path, "--json")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response planningSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.Action != planningsync.SurfacePreview || response.MissionPlan == nil {
		t.Fatalf("missing whole-Mission plan bundle: %s", out)
	}
	plan := response.MissionPlan

	// Mission's own fields, date and design route through the common preview.
	missionWrites := map[planningsync.Field]string{}
	for _, write := range plan.Mission.Writes {
		missionWrites[write.LocalField] = write.Value
	}
	if missionWrites[planningsync.FieldTitle] != "Route the whole mission" || missionWrites[planningsync.FieldDue] != "2026-10-09" || missionWrites[planningsync.FieldDesign] != "docs/design-fixture.md" || missionWrites[planningsync.FieldParent] != "c-87654321" {
		t.Fatalf("Mission fields/date/design/parent not routed: %+v", plan.Mission.Writes)
	}
	if len(plan.Mission.Relations) != 1 || plan.Mission.Relations[0].Target.ID != "m-11111111" {
		t.Fatalf("dependency relation not routed: %+v", plan.Mission.Relations)
	}
	// A populated-but-unmapped field (estimate) must be a DECLARED loss.
	foundEstimateLoss := false
	for _, loss := range plan.Mission.Losses {
		if loss.Field == planningsync.FieldEstimate {
			foundEstimateLoss = true
		}
	}
	if !foundEstimateLoss {
		t.Fatalf("unsupported Mission field was silently dropped, not declared: %+v", plan.Mission.Losses)
	}

	// Every identified Task is routed through the SAME common preview contract.
	if !plan.TasksRouted || plan.TasksDeferred != "" {
		t.Fatalf("tasks not routed: routed=%v deferred=%q", plan.TasksRouted, plan.TasksDeferred)
	}
	if len(plan.Tasks) != 1 || plan.Tasks[0].Source.ID != "t-11111111" {
		t.Fatalf("identified Task not routed through the preview: %+v", plan.Tasks)
	}
	task := plan.Tasks[0].Preview
	if task.ProjectionMode != planningsync.ProjectionManagedBlock || task.Container == nil || task.Container.ID != "m-1234abcd" || task.ContainerField != "body" {
		t.Fatalf("Task did not project as a managed block in the Mission: %+v", task)
	}
	taskWrites := 0
	foundOrderLoss := false
	for _, write := range task.Writes {
		if write.LocalField == planningsync.FieldTitle && write.RemoteField == "checklist_label" {
			taskWrites++
		}
		if write.LocalField == planningsync.FieldStatus && write.RemoteField == "checked" {
			taskWrites++
		}
	}
	for _, loss := range task.Losses {
		if loss.Field == planningsync.FieldOrder {
			foundOrderLoss = true
		}
	}
	if taskWrites != 2 || !foundOrderLoss {
		t.Fatalf("Task writes/losses not routed+declared: writes=%+v losses=%+v", task.Writes, task.Losses)
	}
	if plan.Blocked {
		t.Fatalf("advisory losses must not block the bundle: %+v", plan)
	}

	// Remote links (legacy Issue), the unidentified Task and comments stay visible
	// as omissions, never merged or dropped.
	omissions := map[roadmapsource.OmissionKind]bool{}
	for _, omission := range plan.MissionSource.Omissions {
		omissions[omission.Kind] = true
	}
	if !omissions[roadmapsource.OmissionRemoteBinding] || !omissions[roadmapsource.OmissionTaskIdentity] || !omissions[roadmapsource.OmissionMissionComments] {
		t.Fatalf("remote-link/identity/comment omissions lost: %+v", plan.MissionSource.Omissions)
	}

	// Deterministic + no leakage of thread content, and no state was written.
	_, replay := execVerb(t, "sync", "planning", "--preview-mission-plan", path, "--json")
	if replay != out {
		t.Fatal("unchanged whole-Mission plan preview is not byte-stable")
	}
	if strings.Contains(out, "thread-only-content") || strings.Contains(out, "2026-10-03T21:00:00Z") {
		t.Fatal("comment thread content leaked into the planning projection")
	}
	after, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("preview changed the authored roadmap")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json")); !os.IsNotExist(err) {
		t.Fatal("source preview created shared operations state")
	}

	code, text := execVerb(t, "sync", "planning", "--preview-mission-plan", path)
	if code != 0 || !strings.Contains(text, "Routed 1 identified Task") || !strings.Contains(text, "Omitted remote_binding") || !strings.Contains(text, "No roadmap change") {
		t.Fatalf("text bundle hides routing/omissions/no-write boundary: %s", text)
	}
}

// TestPlanningMissionPlanDeclaresUnroutableTasks proves the checklist is never
// silently dropped: a binding that cannot express the Task kind still previews
// the Mission and DECLARES the deferral with a reason.
func TestPlanningMissionPlanDeclaresUnroutableTasks(t *testing.T) {
	_, request := missionPlanFixture(t)

	t.Run("no task mapping", func(t *testing.T) {
		edited := cloneMissionPlanRequest(t, request)
		delete(edited.Binding.Mapping.Kinds, planningsync.KindTask)
		plan, err := previewRegisteredMissionPlan(edited)
		if err != nil {
			t.Fatal(err)
		}
		if plan.TasksRouted || !strings.Contains(plan.TasksDeferred, "does not map the Task kind") || len(plan.Tasks) != 0 {
			t.Fatalf("unmapped Task kind not declared as a deferral: %+v", plan)
		}
		if len(plan.Mission.Writes) == 0 {
			t.Fatalf("Mission must still project when tasks defer: %+v", plan.Mission)
		}
	})

	t.Run("embedded task without bound parent remote", func(t *testing.T) {
		edited := cloneMissionPlanRequest(t, request)
		edited.Binding.RemoteObject = nil
		plan, err := previewRegisteredMissionPlan(edited)
		if err != nil {
			t.Fatal(err)
		}
		if plan.TasksRouted || !strings.Contains(plan.TasksDeferred, "bound parent remote object") || len(plan.Tasks) != 0 {
			t.Fatalf("embedded Task without a bound parent not declared as a deferral: %+v", plan)
		}
	})
}

// TestPlanningMissionPlanRefusesStaleAndAmbiguous keeps the whole-Mission bundle
// bound to the same identity/revision guards as the single previews.
func TestPlanningMissionPlanRefusesStaleAndAmbiguous(t *testing.T) {
	_, request := missionPlanFixture(t)

	for _, tc := range []struct {
		name string
		edit func(*missionPlanningPlanRequest)
	}{
		{"fuzzy project", func(r *missionPlanningPlanRequest) { r.LocalProject = "Mission Plan" }},
		{"Mission position", func(r *missionPlanningPlanRequest) { r.MissionID = "1" }},
		{"future schema", func(r *missionPlanningPlanRequest) { r.SchemaVersion = 2 }},
		{"wrong remote owner", func(r *missionPlanningPlanRequest) { r.Binding.RemoteObject.Source.ID = "m-ffffffff" }},
		{"stale expected revision", func(r *missionPlanningPlanRequest) { r.ExpectedSourceRevision = "sha256:deadbeef" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edited := cloneMissionPlanRequest(t, request)
			tc.edit(&edited)
			if _, err := previewRegisteredMissionPlan(edited); err == nil {
				t.Fatal("unsafe whole-Mission plan preview accepted")
			}
		})
	}
}

func cloneMissionPlanRequest(t *testing.T, request missionPlanningPlanRequest) missionPlanningPlanRequest {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var edited missionPlanningPlanRequest
	if err := json.Unmarshal(raw, &edited); err != nil {
		t.Fatal(err)
	}
	return edited
}
