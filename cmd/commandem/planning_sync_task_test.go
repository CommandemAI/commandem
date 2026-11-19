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
	"github.com/CommandemAI/commandem/internal/planningsync/githublegacy"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

func taskPreviewFixture(t *testing.T) (string, map[string]any) {
	t.Helper()
	dir, parent := missionPreviewFixture(t)
	parent.Binding.Mapping.Kinds[planningsync.KindTask] = planningsync.KindMapping{
		RemoteKind: "work_item", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body",
		Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state", planningsync.FieldOrder: "order"},
	}
	parent.Capabilities.Kinds[planningsync.KindTask] = planningsync.KindCapability{
		RemoteKinds: []string{"work_item"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock, planningsync.ProjectionProperty, planningsync.ProjectionObject},
		Operations: []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationUpdate}, WritableFields: []string{"body", "title", "state", "order"}, SupportsParent: true,
		PrivateResources: collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "caller fixture is not live permission evidence"},
	}
	return dir, map[string]any{"schema_version": 1, "local_project": parent.LocalProject, "mission_id": parent.MissionID,
		"task_id": "t-11111111", "binding": parent.Binding, "capabilities": parent.Capabilities, "operation": parent.Operation}
}

func TestPlanningTaskPreviewUsesAuthoredTaskAndCommonDigest(t *testing.T) {
	dir, request := taskPreviewFixture(t)
	path := writePlanningSyncFixture(t, "task.json", request)
	code, out := execVerb(t, "sync", "planning", "--preview-task", path, "--json")
	if code != 0 {
		t.Fatalf("exact authored Task preview exit=%d: %s", code, out)
	}
	var response struct {
		Preview    *planningsync.Preview `json:"preview"`
		TaskSource *struct {
			Source         planningsync.PlanningObject `json:"source"`
			Parent         planningsync.ObjectRef      `json:"parent"`
			ParentRevision string                      `json:"parent_revision"`
		} `json:"task_source"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.TaskSource == nil || response.Preview == nil {
		t.Fatalf("missing authored Task evidence: %v / %s", err, out)
	}
	source := response.TaskSource.Source
	if source.Ref.Kind != planningsync.KindTask || source.Ref.ID != "t-11111111" || source.Parent == nil || *source.Parent != response.TaskSource.Parent || response.TaskSource.ParentRevision == "" {
		t.Fatalf("wrong Task/parent identity: %+v", response.TaskSource)
	}
	common, err := planningsync.PreviewProjection(source, request["binding"].(planningsync.Binding), request["capabilities"].(planningsync.Capabilities), request["operation"].(planningsync.Operation))
	if err != nil || common.Digest != response.Preview.Digest {
		t.Fatalf("authored seam differs from common Task planner: %v / %+v", err, response.Preview)
	}
	manifest, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := roadmapsource.ProjectMission(request["local_project"].(string), manifest.Missions[0], manifest.Campaigns)
	wantSource, _ := json.Marshal(parent.Tasks[0])
	actualSource, _ := json.Marshal(source)
	if err != nil || !bytes.Equal(actualSource, wantSource) {
		t.Fatalf("selected source was recomputed or changed: %v / %+v", err, source)
	}
	if strings.Contains(out, "Legacy task") || strings.Contains(out, "Authored description") || strings.Contains(out, `"mission_source"`) || strings.Contains(out, `"campaign_source"`) || !strings.Contains(out, `"parent_omissions"`) {
		t.Fatalf("Task evidence disclosed sibling/parent text or disguised parent omissions: %s", out)
	}
	if code, replay := execVerb(t, "sync", "planning", "--preview-task", path, "--json"); code != 0 || replay != out {
		t.Fatalf("Task replay is not byte stable: %d / %s", code, replay)
	}
	if code, text := execVerb(t, "sync", "planning", "--preview-task", path); code != 0 || !strings.Contains(text, "Parent omitted task_identity") || !strings.Contains(text, "not common Task digest coverage") || !strings.Contains(text, "not saved or live permission") || !strings.Contains(text, "No roadmap change") {
		t.Fatalf("text hides parent/read-only ceiling: %d / %s", code, text)
	}
}

func typedTaskPreviewFixture(t *testing.T) (string, taskPlanningPreviewRequest) {
	t.Helper()
	dir, values := taskPreviewFixture(t)
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	var request taskPlanningPreviewRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	return dir, request
}

func TestPlanningTaskPreviewRefusesWrongIdentitiesAndUnavailableEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*taskPlanningPreviewRequest)
	}{
		{"missing project", func(r *taskPlanningPreviewRequest) { r.LocalProject = "" }},
		{"fuzzy project", func(r *taskPlanningPreviewRequest) { r.LocalProject = "Mission Preview" }},
		{"trimmed project", func(r *taskPlanningPreviewRequest) { r.LocalProject += " " }},
		{"missing Mission", func(r *taskPlanningPreviewRequest) { r.MissionID = "" }},
		{"Mission ordinal", func(r *taskPlanningPreviewRequest) { r.MissionID = "1" }},
		{"Mission title", func(r *taskPlanningPreviewRequest) { r.MissionID = "Review source" }},
		{"missing Task", func(r *taskPlanningPreviewRequest) { r.TaskID = "" }},
		{"Task ordinal", func(r *taskPlanningPreviewRequest) { r.TaskID = "1" }},
		{"Task title", func(r *taskPlanningPreviewRequest) { r.TaskID = "Identified task" }},
		{"unknown Task", func(r *taskPlanningPreviewRequest) { r.TaskID = "t-ffffffff" }},
		{"future schema", func(r *taskPlanningPreviewRequest) { r.SchemaVersion++ }},
		{"wrong project binding", func(r *taskPlanningPreviewRequest) { r.Binding.LocalProject = "Other" }},
		{"wrong parent", func(r *taskPlanningPreviewRequest) { r.Binding.RemoteObject.Source.ID = "m-ffffffff" }},
		{"wrong remote owner kind", func(r *taskPlanningPreviewRequest) { r.Binding.RemoteObject.Source.Kind = planningsync.KindTask }},
		{"wrong remote project", func(r *taskPlanningPreviewRequest) { r.Binding.RemoteObject.Source.Project = "Other" }},
		{"wrong remote kind", func(r *taskPlanningPreviewRequest) { r.Binding.RemoteObject.RemoteKind = "other" }},
		{"missing parent target", func(r *taskPlanningPreviewRequest) { r.Binding.RemoteObject = nil }},
		{"missing Task mapping", func(r *taskPlanningPreviewRequest) { delete(r.Binding.Mapping.Kinds, planningsync.KindTask) }},
		{"missing Task capability", func(r *taskPlanningPreviewRequest) { delete(r.Capabilities.Kinds, planningsync.KindTask) }},
		{"unknown provider evidence", func(r *taskPlanningPreviewRequest) { r.Capabilities.EvidenceRevision = "" }},
		{"wrong provider", func(r *taskPlanningPreviewRequest) { r.Capabilities.Provider = "other" }},
		{"unadvertised operation", func(r *taskPlanningPreviewRequest) { r.Operation = planningsync.OperationDelete }},
		{"import-only binding", func(r *taskPlanningPreviewRequest) { r.Binding.Direction = planningsync.DirectionImport }},
		{"stale Task revision", func(r *taskPlanningPreviewRequest) { r.ExpectedSourceRevision = "sha256:stale" }},
		{"stale parent revision", func(r *taskPlanningPreviewRequest) { r.ExpectedMissionRevision = "sha256:stale" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, request := typedTaskPreviewFixture(t)
			tc.edit(&request)
			path := writePlanningSyncFixture(t, "task.json", request)
			if code, out := execVerb(t, "sync", "planning", "--preview-task", path, "--json"); code == 0 || strings.Contains(out, `"preview"`) {
				t.Fatalf("unsafe authored Task preview accepted: %d / %s", code, out)
			}
		})
	}
}

func TestPlanningTaskPreviewValidatesCompleteManifestBeforeSelection(t *testing.T) {
	for _, tc := range []struct{ name, manifest string }{
		{"missing persisted Task id", strings.Replace(missionPreviewManifest, "id = \"t-11111111\"\n", "", 1)},
		{"removed Task", strings.Replace(missionPreviewManifest, "id = \"t-11111111\"", "id = \"t-22222222\"", 1)},
		{"duplicate selected Task", missionPreviewManifest + "\n[[mission.task]]\nid = \"t-11111111\"\ntitle = \"Duplicate\"\n"},
		{"duplicate sibling Task", missionPreviewManifest + "\n[[mission]]\nid = \"m-22222222\"\ntitle = \"Sibling\"\n[[mission.task]]\nid = \"t-11111111\"\ntitle = \"Sibling duplicate\"\n"},
		{"malformed sibling Task", missionPreviewManifest + "\n[[mission]]\nid = \"m-22222222\"\ntitle = \"Sibling\"\n[[mission.task]]\nid = \"t-invalid\"\ntitle = \"Sibling invalid\"\n"},
		{"duplicate Mission", missionPreviewManifest + "\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Duplicate parent\"\n"},
		{"malformed manifest", missionPreviewManifest + "\nbad = [\n"},
		{"reparented Task", strings.Replace(missionPreviewManifest, "id = \"t-11111111\"\n", "", 1) + "\n[[mission]]\nid = \"m-22222222\"\ntitle = \"New parent\"\n[[mission.task]]\nid = \"t-11111111\"\ntitle = \"Moved task\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, request := typedTaskPreviewFixture(t)
			path := filepath.Join(dir, registry.ManifestName)
			before := []byte(tc.manifest)
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := previewRegisteredTask(request); err == nil {
				t.Fatal("ambiguous, missing or malformed authored identity accepted")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Fatal("Task preview repaired or migrated the authored manifest")
			}
		})
	}
}

func TestPlanningTaskPreviewSeparatesTaskAndParentRevisionGuards(t *testing.T) {
	dir, request := typedTaskPreviewFixture(t)
	source, preview, err := previewRegisteredTask(request)
	if err != nil {
		t.Fatal(err)
	}
	request.ExpectedSourceRevision = source.Source.Revision
	request.ExpectedMissionRevision = source.ParentRevision
	for _, edit := range []struct {
		name, manifest string
		taskChanged    bool
	}{
		{"title", strings.Replace(missionPreviewManifest, "Identified task", "Changed selected task", 1), true},
		{"state", strings.Replace(missionPreviewManifest, "title = \"Identified task\"", "title = \"Identified task\"\ndone = true", 1), true},
		{"order", strings.Replace(missionPreviewManifest, "[[mission.task]]\nid = \"t-11111111\"", "[[mission.task]]\ntitle = \"Inserted sibling\"\n[[mission.task]]\nid = \"t-11111111\"", 1), true},
		{"parent note", strings.Replace(missionPreviewManifest, "Authored description", "Changed parent only", 1), false},
		{"parent comment", missionPreviewManifest + "\n[[mission.comment]]\ntext = \"private comment\"\nat = \"2026-10-03T21:00:00Z\"\n", false},
		{"sibling title", strings.Replace(missionPreviewManifest, "Legacy task", "Changed sibling only", 1), false},
	} {
		t.Run(edit.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(edit.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := previewRegisteredTask(request); err == nil {
				t.Fatal("stale local read guards accepted")
			}
			fresh := request
			fresh.ExpectedSourceRevision, fresh.ExpectedMissionRevision = "", ""
			changedSource, changedPreview, err := previewRegisteredTask(fresh)
			if err != nil || changedSource.ParentRevision == source.ParentRevision || (changedSource.Source.Revision != source.Source.Revision) != edit.taskChanged || (changedPreview.Digest != preview.Digest) != edit.taskChanged {
				t.Fatalf("Task/common versus parent guard coverage is false: %v / %+v", err, changedSource)
			}
			if !edit.taskChanged {
				fresh.ExpectedSourceRevision = source.Source.Revision
				if _, _, err := previewRegisteredTask(fresh); err != nil {
					t.Fatalf("parent-only change falsely invalidated Task guard: %v", err)
				}
			}
		})
	}
	// Isolate the parent-identity component with the same Task id/title/state/order.
	reparented := strings.Replace(missionPreviewManifest, "id = \"t-11111111\"\n", "", 1) + "\n[[mission]]\nid = \"m-22222222\"\ntitle = \"New parent\"\n[[mission.task]]\nid = \"t-11111111\"\ntitle = \"Identified task\"\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(reparented), 0600); err != nil {
		t.Fatal(err)
	}
	request.MissionID = "m-22222222"
	request.Binding.RemoteObject.Source.ID = request.MissionID
	request.ExpectedMissionRevision = ""
	if _, _, err := previewRegisteredTask(request); err == nil || !strings.Contains(err.Error(), "authored Task source changed") {
		t.Fatalf("Task parent identity edit did not invalidate old Task revision: %v", err)
	}
	request.ExpectedSourceRevision = ""
	changedSource, changedPreview, err := previewRegisteredTask(request)
	if err != nil || changedSource.Source.Ref != source.Source.Ref || changedSource.Source.Revision == source.Source.Revision || changedPreview.Digest == preview.Digest || changedSource.Parent.ID != request.MissionID {
		t.Fatalf("same Task id was not bound to newly authored parent: %v / %+v", err, changedSource)
	}
}

func TestPlanningTaskPreviewEmbeddedAndChildOwnershipControls(t *testing.T) {
	_, request := typedTaskPreviewFixture(t)
	source, managed, err := previewRegisteredTask(request)
	if err != nil || managed.RemoteObject == nil || *managed.RemoteObject != *request.Binding.RemoteObject || managed.Container == nil || *managed.Container != source.Parent {
		t.Fatalf("managed block lost exact parent target: %v / %+v", err, managed)
	}
	mapping := request.Binding.Mapping.Kinds[planningsync.KindTask]
	mapping.ProjectionMode = planningsync.ProjectionProperty
	request.Binding.Mapping.Kinds[planningsync.KindTask] = mapping
	_, property, err := previewRegisteredTask(request)
	if err != nil || property.Digest == managed.Digest || property.RemoteObject == nil || *property.RemoteObject != *managed.RemoteObject {
		t.Fatalf("property control lost target or mode distinction: %v / %+v", err, property)
	}
	request.Binding.RemoteObject = nil
	for _, mode := range []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock, planningsync.ProjectionProperty} {
		mapping.ProjectionMode = mode
		request.Binding.Mapping.Kinds[planningsync.KindTask] = mapping
		for _, operation := range []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationUpdate} {
			request.Operation = operation
			if _, err := planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, operation); err != nil {
				t.Fatalf("generic nil-target positive control failed: %v", err)
			}
			if _, _, err := previewRegisteredTask(request); err == nil || !strings.Contains(err.Error(), "exact bound parent") {
				t.Fatalf("authored embedded nil-target control failed: %v", err)
			}
		}
	}
	mapping.ProjectionMode, mapping.ContainerField = planningsync.ProjectionObject, ""
	request.Binding.Mapping.Kinds[planningsync.KindTask] = mapping
	for _, operation := range []planningsync.Operation{planningsync.OperationCreate, planningsync.OperationUpdate} {
		request.Operation = operation
		_, child, err := previewRegisteredTask(request)
		common, commonErr := planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, operation)
		if err != nil || commonErr != nil || child.Digest != common.Digest || child.RemoteObject != nil {
			t.Fatalf("descriptive child nil-target parity was changed: %v / %v", err, commonErr)
		}
	}
	request.Operation = planningsync.OperationUpdate
	request.Binding.RemoteObject = &planningsync.RemoteObjectRef{Source: source.Source.Ref, RemoteKind: "work_item", RemoteID: "child-8"}
	_, child, err := previewRegisteredTask(request)
	if err != nil || child.Digest == managed.Digest || child.RemoteObject == nil || child.RemoteObject.Source != source.Source.Ref || child.RemoteObject.RemoteID != "child-8" {
		t.Fatalf("child target control failed: %v / %+v", err, child)
	}
	request.Operation = planningsync.OperationCreate
	if _, _, err := previewRegisteredTask(request); err == nil || !strings.Contains(err.Error(), "create is refused") {
		t.Fatalf("child object duplicate create bypassed common refusal: %v", err)
	}
	request.Operation = planningsync.OperationUpdate
	request.Binding.RemoteObject.Source = source.Parent
	if _, _, err := previewRegisteredTask(request); err == nil {
		t.Fatal("child mapping reused parent's remote ownership")
	}
}

func TestPlanningTaskPreviewPreservesMigratedIssueBindingAndStore(t *testing.T) {
	dir, request := typedTaskPreviewFixture(t)
	manifest, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(t.TempDir(), "operations.json")
	store := collabsync.NewOperationsStore(storePath, nil)
	plan, err := githublegacy.BuildPlan(request.LocalProject, "fixture/private", manifest.Missions, nil)
	if err != nil {
		t.Fatal(err)
	}
	options := githublegacy.ApplyOptions{Connection: planningsync.ConnectionRef{Provider: "github", Account: "work", Profile: "release"}, Credential: collabsync.CredentialReference{Profile: "release", Reference: "FIXTURE_TOKEN"}}
	if _, err := githublegacy.ApplyPlan(store, plan, options); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("migration fixture failed: %v", err)
	}
	if err := json.Unmarshal(state.CapabilityBindings[0].Contract, &request.Binding); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	// Extend only the in-memory fixture's advertised Task mapping. This is
	// not activation or an upgrade of the persisted legacy capability grant.
	request.Binding.Mapping.Kinds[planningsync.KindTask] = planningsync.KindMapping{RemoteKind: "issue", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title"}}
	request.Capabilities.Provider = "github"
	request.Capabilities.Kinds = map[planningsync.ObjectKind]planningsync.KindCapability{planningsync.KindTask: {
		RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"body", "title"}, PrivateResources: collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "caller fixture is not live permission evidence"},
	}}
	_, preview, err := previewRegisteredTask(request)
	if err != nil || preview.RemoteObject == nil || *preview.RemoteObject != *request.Binding.RemoteObject || preview.RemoteContainer != "fixture/private" || preview.Connection != options.Connection || preview.RemoteObject.Source.Kind != planningsync.KindMission || preview.RemoteObject.RemoteID != "42" {
		t.Fatalf("authored Task erased migrated parent ownership/account/repository: %v / %+v", err, preview)
	}
	if after, err := os.ReadFile(storePath); err != nil || !bytes.Equal(before, after) {
		t.Fatal("Task preview changed migrated store bytes")
	}
}

func TestPlanningTaskPreviewFlagBoundary(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-task", "-", "--json"},
		{"sync", "notion", "--preview-task", "-", "--json"},
		{"sync", "--preview-task", "-", "--json"},
		{"sync", "planning", "--preview-task", "", "--json"},
		{"sync", "planning", "--preview-task", " ", "--json"},
		{"sync", "planning", "--preview-task", "-", "--preview", "-", "--json"},
		{"sync", "planning", "--preview-task", "-", "--preview-mission", "-", "--json"},
		{"sync", "planning", "--preview-task", "-", "--preview-campaign", "-", "--json"},
		{"sync", "planning", "--preview-task", "-", "--save-binding", "-", "--json"},
	} {
		if code, out := execVerb(t, args...); code != 2 || strings.Contains(out, `"preview"`) {
			t.Fatalf("Task flag escaped Planning-only/conflict boundary: %v / %d / %s", args, code, out)
		}
	}
}
