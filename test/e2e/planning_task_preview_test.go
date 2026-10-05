package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
)

func TestPlanningTaskPreviewCLIReadsExactTask(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("TaskDemo")
	manifest := []byte(`name = "TaskDemo"
[[mission]]
id = "m-1234abcd"
title = "Authored parent"
status = "now"
issue = 42
[[mission.task]]
id = "t-11111111"
title = "Selected task"
[[mission.task]]
title = "Private sibling text"
[[mission.comment]]
text = "Private parent comment"
at = "2026-10-03T21:00:00Z"
`)
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	binding := planningsync.Binding{
		ID: "task-binding", LocalProject: "TaskDemo", RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: "fixture", Account: "work", Profile: "release"},
		Direction:  planningsync.DirectionExport, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "TaskDemo", Kind: planningsync.KindMission, ID: "m-1234abcd"}, RemoteKind: "issue", RemoteID: "42"},
		Mapping: planningsync.MappingProfile{Version: "task-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject},
			planningsync.KindTask:    {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state", planningsync.FieldOrder: "order"}},
		}},
	}
	caps := planningsync.Capabilities{Provider: "fixture", EvidenceRevision: "inert-fixture", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindTask: {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"body", "title", "state", "order"}, SupportsParent: true},
	}}
	capability := caps.Kinds[planningsync.KindTask]
	capability.PrivateResources = collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "inert fixture, no live permission"}
	caps.Kinds[planningsync.KindTask] = capability
	bin := t.TempDir()
	marker := filepath.Join(bin, "provider-called")
	for _, name := range []string{"gh", "codex", "claude", "gemini"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fmt.Sprintf("#!/bin/sh\nprintf called > %q\nexit 99\n", marker)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec.Command(filepath.Join(bin, "gh")).Run(); err == nil {
		t.Fatal("provider tripwire did not fail its positive control")
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "called" {
		t.Fatal("provider tripwire did not record its positive control")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	operationsPath := filepath.Join(c.home, "Library", "Application Support", "commandem", "collaboration-operations.json")
	operationsBefore := []byte("existing invalid operations bytes must not be loaded or quarantined\n")
	if err := os.WriteFile(operationsPath, operationsBefore, 0600); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"schema_version": 1, "local_project": "TaskDemo", "mission_id": "m-1234abcd", "task_id": "t-11111111", "binding": binding, "capabilities": caps, "operation": planningsync.OperationUpdate}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runStdin(string(input), "sync", "planning", "--preview-task", "-", "--json")
	if code != 0 {
		t.Fatalf("real CLI exact authored Task preview exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
	var response struct {
		Preview    planningsync.Preview `json:"preview"`
		TaskSource struct {
			Source          planningsync.PlanningObject `json:"source"`
			Parent          planningsync.ObjectRef      `json:"parent"`
			ParentRevision  string                      `json:"parent_revision"`
			ParentOmissions []roadmapsource.Omission    `json:"parent_omissions"`
		} `json:"task_source"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.TaskSource.Source.Ref.ID != "t-11111111" || response.TaskSource.Parent.ID != "m-1234abcd" || response.TaskSource.Source.Parent == nil || *response.TaskSource.Source.Parent != response.TaskSource.Parent || len(response.TaskSource.ParentOmissions) != 3 || response.Preview.RemoteObject == nil || *response.Preview.RemoteObject != *binding.RemoteObject || response.Preview.Connection != binding.Connection || response.Preview.PrivateResources.Support != collabsync.SupportUnsupported {
		t.Fatalf("real CLI lost selected Task, parent ownership, omissions or unsupported private permission: %v / %s", err, out)
	}
	for _, excluded := range []string{"Private sibling text", "Private parent comment", "Authored parent", "2026-10-03T21:00:00Z", `"mission_source"`, `"campaign_source"`} {
		if strings.Contains(out, excluded) {
			t.Fatalf("Task preview disclosed unrelated source text: %s", excluded)
		}
	}
	commonInput, _ := json.Marshal(planningsync.PreviewRequest{SchemaVersion: 1, Source: response.TaskSource.Source, Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate})
	common, stderr, code := c.runStdin(string(commonInput), "sync", "planning", "--preview", "-", "--json")
	var commonResponse struct {
		Preview planningsync.Preview `json:"preview"`
	}
	if code != 0 || json.Unmarshal([]byte(common), &commonResponse) != nil || commonResponse.Preview.Digest != response.Preview.Digest {
		t.Fatalf("actual binary authored/common digests differ: %d / %s", code, stderr)
	}
	request["expected_source_revision"] = response.TaskSource.Source.Revision
	request["expected_mission_revision"] = response.TaskSource.ParentRevision
	input, _ = json.Marshal(request)
	path := filepath.Join(t.TempDir(), "task-request.json")
	if err := os.WriteFile(path, input, 0600); err != nil {
		t.Fatal(err)
	}
	if replay, stderr, code := c.run("sync", "planning", "--preview-task", path, "--json"); code != 0 || replay != out {
		t.Fatalf("file/stdin replay isn't byte stable: %d / %s", code, stderr)
	}
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-task", "-", "--json"},
		{"sync", "notion", "--preview-task", "-", "--json"},
		{"sync", "--preview-task", "-", "--json"},
		{"sync", "planning", "--preview-task", "", "--json"},
		{"sync", "planning", "--preview-task", "-", "--preview-mission", "-", "--json"},
		{"sync", "planning", "--preview-task", "-", "--preview-campaign", "-", "--json"},
		{"sync", "planning", "--preview-task", "-", "--save-review", "-", "--json"},
	} {
		stdout, stderr, code := c.runStdin(string(input), args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Fatalf("Task mode refusal contaminated JSON stdout: %v / %d / %s / %s", args, code, stdout, stderr)
		}
	}
	for _, invalid := range []string{"{}", "null", string(input) + "\n{}", strings.TrimSuffix(string(input), "}") + ",\"source\":{}}"} {
		stdout, stderr, code := c.runStdin(invalid, "sync", "planning", "--preview-task", "-", "--json")
		if code == 0 || stdout != "" || stderr == "" {
			t.Fatalf("invalid Task input didn't fail cleanly: %d / %s / %s", code, stdout, stderr)
		}
	}
	for _, edit := range []struct {
		key   string
		value any
	}{
		{"schema_version", 2}, {"local_project", "Task"}, {"mission_id", "1"}, {"task_id", "Selected task"}, {"task_id", "t-ffffffff"}, {"expected_source_revision", "sha256:stale"}, {"expected_mission_revision", "sha256:stale"},
	} {
		original := request[edit.key]
		request[edit.key] = edit.value
		invalid, _ := json.Marshal(request)
		stdout, stderr, code := c.runStdin(string(invalid), "sync", "planning", "--preview-task", "-", "--json")
		if code == 0 || stdout != "" || stderr == "" {
			t.Fatalf("actual Task identity/revision refusal isn't clean: %s / %d / %s / %s", edit.key, code, stdout, stderr)
		}
		request[edit.key] = original
	}
	if after, err := os.ReadFile(filepath.Join(dir, "commandem.toml")); err != nil || !bytes.Equal(after, manifest) {
		t.Fatal("authored Task preview rewrote original manifest or assigned sibling Task ids")
	}
	changed := bytes.Replace(manifest, []byte("Private parent comment"), []byte("Changed parent comment"), 1)
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), changed, 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := c.runStdin(string(input), "sync", "planning", "--preview-task", "-", "--json")
	if code == 0 || stdout != "" || !strings.Contains(stderr, "authored parent Mission changed") {
		t.Fatalf("stale parent guard accepted: %d / %s / %s", code, stdout, stderr)
	}
	delete(request, "expected_mission_revision")
	input, _ = json.Marshal(request)
	stdout, stderr, code = c.runStdin(string(input), "sync", "planning", "--preview-task", "-", "--json")
	var refreshed struct {
		Preview planningsync.Preview `json:"preview"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &refreshed) != nil || refreshed.Preview.Digest != response.Preview.Digest {
		t.Fatalf("parent comment falsely bound Task/common digest: %d / %s", code, stderr)
	}
	if after, err := os.ReadFile(filepath.Join(dir, "commandem.toml")); err != nil || !bytes.Equal(after, changed) {
		t.Fatal("authored Task preview rewrote manifest bytes")
	}
	if after, err := os.ReadFile(operationsPath); err != nil || !bytes.Equal(after, operationsBefore) {
		t.Fatal("authored Task preview touched existing operations state")
	}
	for _, file := range []string{marker, operationsPath + ".corrupt"} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("read-only Task preview left provider/state side effect: %s", file)
		}
	}
}
