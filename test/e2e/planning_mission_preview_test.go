package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPlanningMissionPreviewCLIReadsExactSourceWithoutProviderEffects(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("PlanningDemo")
	manifest := []byte(`name = "PlanningDemo"
[[mission]]
id = "m-1234abcd"
title = "Read the authored source"
status = "now"
due = "2026-10-09"
issue = 42
[[mission.task]]
id = "t-11111111"
title = "Identified task"
[[mission.task]]
title = "Legacy task"
`)
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	// A provider invocation would leave evidence and fail the fixture.
	bin := t.TempDir()
	marker := filepath.Join(bin, "provider-called")
	for _, name := range []string{"gh", "codex", "claude", "gemini"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf called > \"$PROVIDER_MARKER\"\nexit 99\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("PROVIDER_MARKER", marker)
	binding := planningsync.Binding{
		ID: "demo-binding", LocalProject: "PlanningDemo", RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: "fixture", Account: "demo", Profile: "work"},
		Direction:  planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "PlanningDemo", Kind: planningsync.KindMission, ID: "m-1234abcd"}, RemoteKind: "issue", RemoteID: "42"},
		Mapping: planningsync.MappingProfile{Version: "fixture-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject,
				Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"}},
		}},
	}
	caps := planningsync.Capabilities{Provider: "fixture", EvidenceRevision: "fixture-only", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
			Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"title", "state"},
			PrivateResources: collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "inert fixture does not certify private-resource delivery"}},
	}}
	request := map[string]any{"schema_version": 1, "local_project": "PlanningDemo", "mission_id": "m-1234abcd",
		"binding": binding, "capabilities": caps, "operation": planningsync.OperationUpdate}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runStdin(string(input), "sync", "planning", "--preview-mission", "-", "--json")
	if code != 0 {
		t.Fatalf("preview: %s", stderr)
	}
	var response struct {
		Preview       planningsync.Preview            `json:"preview"`
		MissionSource roadmapsource.MissionProjection `json:"mission_source"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.MissionSource.Source.Ref.ID != "m-1234abcd" || len(response.MissionSource.Tasks) != 1 || len(response.MissionSource.Omissions) != 2 || response.Preview.RemoteObject == nil || response.Preview.RemoteObject.RemoteID != "42" || len(response.Preview.Losses) == 0 {
		t.Fatalf("source identity, omissions, target or optional losses missing: %s", out)
	}
	commonInput, err := json.Marshal(planningsync.PreviewRequest{SchemaVersion: 1, Source: response.MissionSource.Source, Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate})
	if err != nil {
		t.Fatal(err)
	}
	common, stderr, code := c.runStdin(string(commonInput), "sync", "planning", "--preview", "-", "--json")
	if code != 0 {
		t.Fatalf("common preview: %s", stderr)
	}
	var commonResponse struct {
		Preview planningsync.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(common), &commonResponse); err != nil || commonResponse.Preview.Digest != response.Preview.Digest {
		t.Fatal("real CLI introduced a second projection implementation")
	}
	request["local_project"] = "Planning"
	input, _ = json.Marshal(request)
	if _, _, code := c.runStdin(string(input), "sync", "planning", "--preview-mission", "-", "--json"); code == 0 {
		t.Fatal("fuzzy project preview accepted")
	}
	after, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil || !bytes.Equal(after, manifest) {
		t.Fatal("preview rewrote the authored roadmap or assigned Task ids")
	}
	for _, file := range []string{marker, filepath.Join(c.home, "Library", "Application Support", "Commandem", "collaboration-operations.json")} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("read-only preview left a provider/operations side effect: %s", file)
		}
	}
}
