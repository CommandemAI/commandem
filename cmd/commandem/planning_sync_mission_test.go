package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

const missionPreviewManifest = `name = "Mission Preview Fixture"
[[campaign]]
id = "c-87654321"
title = "Release"
[[mission]]
id = "m-1234abcd"
title = "Review source"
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
`

func missionPreviewFixture(t *testing.T) (string, missionPlanningPreviewRequest) {
	t.Helper()
	supportDir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", supportDir)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(missionPreviewManifest), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Mission Preview Fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	_, binding, capabilities := planningSyncFixture()
	binding.LocalProject = "Mission Preview Fixture"
	binding.RemoteObject = &planningsync.RemoteObjectRef{
		Source:     planningsync.ObjectRef{Project: binding.LocalProject, Kind: planningsync.KindMission, ID: "m-1234abcd"},
		RemoteKind: "work_item", RemoteID: "42",
	}
	return dir, missionPlanningPreviewRequest{SchemaVersion: 1, LocalProject: binding.LocalProject,
		MissionID: "m-1234abcd", Binding: binding, Capabilities: capabilities, Operation: planningsync.OperationUpdate}
}

func TestPlanningMissionPreviewUsesAuthoredSourceAndCommonDigest(t *testing.T) {
	dir, request := missionPreviewFixture(t)
	before, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	path := writePlanningSyncFixture(t, "mission.json", request)
	code, out := execVerb(t, "sync", "planning", "--preview-mission", path, "--json")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response planningSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.SchemaVersion != 1 || response.Action != planningsync.SurfacePreview || response.Preview == nil || response.MissionSource == nil {
		t.Fatalf("incomplete source preview: %s", out)
	}
	source := response.MissionSource
	if source.Source.Fields[planningsync.FieldDescription] != "Authored description" || source.Source.Fields[planningsync.FieldPriority] != "0" || source.Source.Fields[planningsync.FieldDesign] != "docs/design-fixture.md" || source.Source.Parent == nil || source.Source.Parent.ID != "c-87654321" || len(source.Source.Relations) != 1 {
		t.Fatalf("authored fields lost: %+v", source.Source)
	}
	if len(source.Tasks) != 1 || source.Tasks[0].Ref.ID != "t-11111111" || len(source.Omissions) != 2 || source.Omissions[0].Kind != roadmapsource.OmissionTaskIdentity || source.Omissions[1].Kind != roadmapsource.OmissionRemoteBinding {
		t.Fatalf("task/remote omissions lost: %+v", source)
	}
	expected, err := planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	if err != nil || expected.Digest != response.Preview.Digest || response.Preview.RemoteObject.RemoteID != "42" || len(expected.Losses) == 0 {
		t.Fatalf("not the common exact target/loss preview: %+v / %v", response.Preview, err)
	}
	_, replay := execVerb(t, "sync", "planning", "--preview-mission", path, "--json")
	if replay != out {
		t.Fatal("unchanged source preview is not byte-stable")
	}
	code, text := execVerb(t, "sync", "planning", "--preview-mission", path)
	if code != 0 || !strings.Contains(text, "Omitted task_identity") || !strings.Contains(text, "Omitted remote_binding") || !strings.Contains(text, "No roadmap change") {
		t.Fatalf("text hides omissions/no-write boundary: %s", text)
	}
	after, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("preview changed the authored roadmap")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json")); !os.IsNotExist(err) {
		t.Fatal("source preview created shared operations state")
	}
	changed := strings.Replace(missionPreviewManifest, "Legacy task", "Changed legacy task", 1)
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	_, changedOut := execVerb(t, "sync", "planning", "--preview-mission", path, "--json")
	var changedResponse planningSyncResponse
	if err := json.Unmarshal([]byte(changedOut), &changedResponse); err != nil || changedResponse.Preview == nil || changedResponse.Preview.Digest == expected.Digest {
		t.Fatal("deferred authored Task edit did not invalidate the common preview")
	}
}

func TestPlanningMissionPreviewRefusesAmbiguityAndWrongTarget(t *testing.T) {
	dir, request := missionPreviewFixture(t)
	for _, tc := range []struct {
		name string
		edit func(*missionPlanningPreviewRequest)
	}{
		{"fuzzy project", func(r *missionPlanningPreviewRequest) { r.LocalProject = "Mission Preview" }},
		{"Mission position", func(r *missionPlanningPreviewRequest) { r.MissionID = "1" }},
		{"missing Mission", func(r *missionPlanningPreviewRequest) { r.MissionID = "m-ffffffff" }},
		{"future schema", func(r *missionPlanningPreviewRequest) { r.SchemaVersion = 2 }},
		{"wrong project binding", func(r *missionPlanningPreviewRequest) { r.Binding.LocalProject = "Other" }},
		{"wrong remote owner", func(r *missionPlanningPreviewRequest) { r.Binding.RemoteObject.Source.ID = "m-ffffffff" }},
		{"unknown writes", func(r *missionPlanningPreviewRequest) {
			kind := r.Capabilities.Kinds[planningsync.KindMission]
			kind.Operations = []planningsync.Operation{}
			r.Capabilities.Kinds[planningsync.KindMission] = kind
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Deep clone so map/pointer mutations cannot contaminate later cases.
			raw, _ := json.Marshal(request)
			var edited missionPlanningPreviewRequest
			if err := json.Unmarshal(raw, &edited); err != nil {
				t.Fatal(err)
			}
			tc.edit(&edited)
			if _, _, err := previewRegisteredMission(edited); err == nil {
				t.Fatal("unsafe source preview accepted")
			}
		})
	}
	for _, raw := range []string{
		missionPreviewManifest + "\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Duplicate\"\n",
		"broken = [",
		strings.Replace(missionPreviewManifest, "Other@m-11111111", "Other#1", 1),
	} {
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := previewRegisteredMission(request); err == nil {
			t.Fatal("ambiguous/corrupt/ordinal authored roadmap accepted")
		}
	}
}

func TestPlanningMissionPreviewRefusesStaleExpectedSourceRevision(t *testing.T) {
	dir, request := missionPreviewFixture(t)
	source, preview, err := previewRegisteredMission(request)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the optional wire field through the same decoder as stdin.
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var guarded map[string]any
	if err := json.Unmarshal(raw, &guarded); err != nil {
		t.Fatal(err)
	}
	guarded["expected_source_revision"] = source.Source.Revision
	path := writePlanningSyncFixture(t, "guarded-mission.json", guarded)
	code, out := execVerb(t, "sync", "planning", "--preview-mission", path, "--json")
	var response planningSyncResponse
	if code != 0 || json.Unmarshal([]byte(out), &response) != nil || response.Preview == nil || response.Preview.Digest != preview.Digest {
		t.Fatalf("matching source revision failed or changed the common preview: exit=%d stdout=%s", code, out)
	}
	changed := missionPreviewManifest + "\n[[mission.comment]]\ntext = \"thread-only-content\"\nat = \"2026-10-03T21:00:00Z\"\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "sync", "planning", "--preview-mission", path, "--json"); code == 0 || !strings.Contains(out, "authored Mission source changed") || strings.Contains(out, `"preview"`) {
		t.Fatalf("stale authored source accepted: exit=%d output=%s", code, out)
	}
	guarded["expected_source_revision"] = "invalid"
	path = writePlanningSyncFixture(t, "invalid-revision.json", guarded)
	if code, out := execVerb(t, "sync", "planning", "--preview-mission", path, "--json"); code == 0 || !strings.Contains(out, "expected revision is invalid") || strings.Contains(out, `"preview"`) {
		t.Fatalf("invalid expected revision accepted: exit=%d output=%s", code, out)
	}
	delete(guarded, "expected_source_revision")
	path = writePlanningSyncFixture(t, "unguarded-mission.json", guarded)
	if code, out := execVerb(t, "sync", "planning", "--preview-mission", path); code != 0 || !strings.Contains(out, "Omitted mission_comments (1)") || !strings.Contains(out, "collaboration thread contract") || strings.Contains(out, "thread-only-content") || strings.Contains(out, "2026-10-03T21:00:00Z") {
		t.Fatalf("text preview hid or leaked comment omission: exit=%d output=%s", code, out)
	}
}

func TestPlanningMissionPreviewFlagScopeAndModes(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-mission", "-"},
		{"sync", "notion", "--preview-mission", "-"},
		{"sync", "planning", "--preview-mission", "-", "--preview", "-"},
		{"sync", "planning", "--preview-mission", ""},
	} {
		if code, _ := execVerb(t, args...); code != 2 {
			t.Fatalf("expected scoped/conflicting flag refusal: %v exit=%d", args, code)
		}
	}
}
