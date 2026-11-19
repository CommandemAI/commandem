package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
)

func TestPlanningLegacyIssueRevisionMissionCLIRejectsStaleSourceWithoutRetargeting(t *testing.T) {
	for _, remoteID := range []string{"42", "77"} {
		t.Run("explicit-target-"+remoteID, func(t *testing.T) {
			fixture := planningLegacyIssueRevisionFixture(t, remoteID)
			request := fixture.request(false)
			before := collaborationFileModesTree(t, fixture.cli.home)
			original, originalWire := fixture.preview(t, "--preview-mission", request)
			fixture.assertReadOnly(t, before)
			request["expected_source_revision"] = original.MissionSource.Source.Revision
			fixture.changeAuthoredIssue(t)
			afterEdit := collaborationFileModesTree(t, fixture.cli.home)
			if reflect.DeepEqual(before, afterEdit) {
				t.Fatal("filesystem witness missed the intentional authored Issue edit")
			}
			stale, stderr, code := fixture.run(t, "--preview-mission", request)
			if code != 1 || stale != "" || !strings.Contains(stderr, "authored Mission source changed") {
				t.Errorf("Issue 42->43 did not reject stale Mission guard cleanly: exit=%d stdout_empty=%t stderr=%q", code, stale == "", stderr)
			}
			delete(request, "expected_source_revision")
			fresh, freshWire := fixture.preview(t, "--preview-mission", request)
			if fresh.MissionSource.Source.Revision == original.MissionSource.Source.Revision || fresh.Preview.Digest == original.Preview.Digest || freshWire == originalWire {
				t.Error("authored Issue edit did not invalidate Mission source revision and common preview digest")
			}
			if !reflect.DeepEqual(fresh.MissionSource.Source.Fields, original.MissionSource.Source.Fields) || !reflect.DeepEqual(fresh.MissionSource.Tasks, original.MissionSource.Tasks) || !reflect.DeepEqual(fresh.MissionSource.Omissions, original.MissionSource.Omissions) {
				t.Error("authored Issue edit changed projected fields, Tasks or content-free omissions")
			}
			fixture.assertTarget(t, original.Preview)
			fixture.assertTarget(t, fresh.Preview)
			fixture.assertCommonPreview(t, fresh.MissionSource.Source, fresh.Preview)
			request["expected_source_revision"] = fresh.MissionSource.Source.Revision
			_, guardedWire := fixture.preview(t, "--preview-mission", request)
			_, repeatedWire := fixture.preview(t, "--preview-mission", request)
			if guardedWire != freshWire || repeatedWire != freshWire {
				t.Error("fresh Mission guard changed the byte-stable common preview")
			}
			fixture.assertReadOnly(t, afterEdit)
		})
	}
}

func TestPlanningLegacyIssueRevisionTaskCLIParentGuardIsOptionalWithoutRetargeting(t *testing.T) {
	for _, remoteID := range []string{"42", "77"} {
		t.Run("explicit-target-"+remoteID, func(t *testing.T) {
			fixture := planningLegacyIssueRevisionFixture(t, remoteID)
			request := fixture.request(true)
			before := collaborationFileModesTree(t, fixture.cli.home)
			original, _ := fixture.preview(t, "--preview-task", request)
			fixture.assertReadOnly(t, before)
			request["expected_source_revision"] = original.TaskSource.Source.Revision
			request["expected_mission_revision"] = original.TaskSource.ParentRevision
			fixture.changeAuthoredIssue(t)
			afterEdit := collaborationFileModesTree(t, fixture.cli.home)
			stale, stderr, code := fixture.run(t, "--preview-task", request)
			if code != 1 || stale != "" || !strings.Contains(stderr, "authored parent Mission changed") {
				t.Errorf("Issue 42->43 did not reject stale optional parent guard cleanly: exit=%d stdout_empty=%t stderr=%q", code, stale == "", stderr)
			}
			delete(request, "expected_mission_revision")
			fresh, freshWire := fixture.preview(t, "--preview-task", request)
			if fresh.TaskSource.ParentRevision == original.TaskSource.ParentRevision {
				t.Error("authored Issue edit did not invalidate the parent Mission revision")
			}
			if !reflect.DeepEqual(fresh.TaskSource.Source, original.TaskSource.Source) || !reflect.DeepEqual(fresh.TaskSource.Parent, original.TaskSource.Parent) || !reflect.DeepEqual(fresh.TaskSource.ParentOmissions, original.TaskSource.ParentOmissions) || !reflect.DeepEqual(fresh.Preview, original.Preview) {
				t.Error("omitting the parent guard changed the selected Task source or common preview")
			}
			fixture.assertTarget(t, original.Preview)
			fixture.assertTarget(t, fresh.Preview)
			fixture.assertCommonPreview(t, fresh.TaskSource.Source, fresh.Preview)
			request["expected_mission_revision"] = fresh.TaskSource.ParentRevision
			_, guardedWire := fixture.preview(t, "--preview-task", request)
			_, repeatedWire := fixture.preview(t, "--preview-task", request)
			if guardedWire != freshWire || repeatedWire != freshWire {
				t.Error("fresh Task/parent guards changed the byte-stable common preview")
			}
			fixture.assertReadOnly(t, afterEdit)
		})
	}
}

type planningLegacyIssueRevisionResponse struct {
	Preview       planningsync.Preview            `json:"preview"`
	MissionSource roadmapsource.MissionProjection `json:"mission_source"`
	TaskSource    struct {
		Source          planningsync.PlanningObject `json:"source"`
		Parent          planningsync.ObjectRef      `json:"parent"`
		ParentRevision  string                      `json:"parent_revision"`
		ParentOmissions []roadmapsource.Omission    `json:"parent_omissions"`
	} `json:"task_source"`
}

type planningLegacyIssueRevisionCLI struct {
	cli       *cli
	manifest  string
	original  []byte
	binding   planningsync.Binding
	caps      planningsync.Capabilities
	markers   []string
	forbidden []string
}

func planningLegacyIssueRevisionFixture(t *testing.T, remoteID string) planningLegacyIssueRevisionCLI {
	t.Helper()
	c := newCLI(t)
	dir := c.gitRepo("IssueGuardDemo")
	fixture := planningLegacyIssueRevisionCLI{cli: c, manifest: filepath.Join(dir, "commandem.toml")}
	fixture.original = []byte(`name = "IssueGuardDemo"
[[mission]]
id = "m-1234abcd"
title = "Review authored issue identity"
status = "now"
issue = 42
[[mission.task]]
id = "t-11111111"
title = "Selected task"
[[mission.comment]]
text = "private-parent-thread-canary"
at = "2026-10-05T12:00:00Z"
`)
	if err := os.WriteFile(fixture.manifest, fixture.original, 0o600); err != nil {
		t.Fatal(err)
	}
	canaries := map[string]string{
		filepath.Join(c.home, "Library", "Application Support", "commandem", "collaboration-operations.json"): "private operations bytes must not be decoded or quarantined\n",
		filepath.Join(c.home, "home-canary.md"):                       "private-home-note-canary",
		filepath.Join(c.home, "vault", ".obsidian", "workspace.json"): `{"private":"private-vault-settings-canary"}`,
		filepath.Join(c.home, "vault", "unrelated.md"):                "private-vault-note-canary",
	}
	fixture.forbidden = []string{"private-parent-thread-canary"}
	for path, body := range canaries {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		fixture.forbidden = append(fixture.forbidden, body)
	}
	fixture.binding = planningsync.Binding{
		ID: "issue-guard-binding", LocalProject: "IssueGuardDemo", RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: "fixture", Account: "demo", Profile: "work"},
		Direction:  planningsync.DirectionExport, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "IssueGuardDemo", Kind: planningsync.KindMission, ID: "m-1234abcd"}, RemoteKind: "issue", RemoteID: remoteID},
		Mapping: planningsync.MappingProfile{Version: "issue-guard-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject, Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"}},
			planningsync.KindTask:    {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionManagedBlock, ContainerField: "body", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state", planningsync.FieldOrder: "order"}},
		}},
	}
	private := collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "inert fixture; no live delivery or permission evidence"}
	fixture.caps = planningsync.Capabilities{Provider: "fixture", EvidenceRevision: "inert-issue-guard-fixture", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindMission: {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"title", "state"}, PrivateResources: private},
		planningsync.KindTask:    {RemoteKinds: []string{"issue"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionManagedBlock}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"body", "title", "state", "order"}, SupportsParent: true, PrivateResources: private},
	}}
	bin := t.TempDir()
	for _, name := range []string{"gh", "codex", "claude", "gemini"} {
		marker := filepath.Join(bin, name+"-called")
		quotedMarker := "'" + strings.ReplaceAll(marker, "'", "'\\''") + "'"
		script := "#!/bin/sh\nprintf called > " + quotedMarker + "\nexit 99\n"
		provider := filepath.Join(bin, name)
		if err := os.WriteFile(provider, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		err := exec.Command(provider).Run()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 99 {
			t.Fatalf("%s tripwire did not execute its positive control: %v", name, err)
		}
		if body, err := os.ReadFile(marker); err != nil || string(body) != "called" {
			t.Fatalf("%s tripwire did not record its positive control", name)
		}
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		fixture.markers = append(fixture.markers, marker)
	}
	t.Setenv("PATH", bin)
	return fixture
}

func (fixture planningLegacyIssueRevisionCLI) request(task bool) map[string]any {
	request := map[string]any{"schema_version": 1, "local_project": "IssueGuardDemo", "mission_id": "m-1234abcd", "binding": fixture.binding, "capabilities": fixture.caps, "operation": planningsync.OperationUpdate}
	if task {
		request["task_id"] = "t-11111111"
	}
	return request
}

func (fixture planningLegacyIssueRevisionCLI) run(t *testing.T, flag string, request any) (string, string, int) {
	t.Helper()
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return fixture.cli.runStdin(string(input), "sync", "planning", flag, "-", "--json")
}

func (fixture planningLegacyIssueRevisionCLI) preview(t *testing.T, flag string, request any) (planningLegacyIssueRevisionResponse, string) {
	t.Helper()
	out, stderr, code := fixture.run(t, flag, request)
	if code != 0 || stderr != "" {
		t.Fatalf("%s preview failed: exit=%d stderr=%s", flag, code, stderr)
	}
	for _, forbidden := range fixture.forbidden {
		if strings.Contains(out, forbidden) {
			t.Fatal("authored preview disclosed private source/state/vault content")
		}
	}
	var response planningLegacyIssueRevisionResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	return response, out
}

func (fixture planningLegacyIssueRevisionCLI) changeAuthoredIssue(t *testing.T) {
	t.Helper()
	if bytes.Count(fixture.original, []byte("issue = 42\n")) != 1 {
		t.Fatal("fixture does not contain exactly one authored Issue")
	}
	changed := bytes.Replace(fixture.original, []byte("issue = 42\n"), []byte("issue = 43\n"), 1)
	if err := os.WriteFile(fixture.manifest, changed, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (fixture planningLegacyIssueRevisionCLI) assertTarget(t *testing.T, preview planningsync.Preview) {
	t.Helper()
	if preview.RemoteObject == nil || *preview.RemoteObject != *fixture.binding.RemoteObject || preview.Connection != fixture.binding.Connection || preview.PrivateResources.Support != collabsync.SupportUnsupported {
		t.Error("authored Issue edit retargeted the explicit binding or upgraded private-resource evidence")
	}
}

func (fixture planningLegacyIssueRevisionCLI) assertCommonPreview(t *testing.T, source planningsync.PlanningObject, expected planningsync.Preview) {
	t.Helper()
	request := planningsync.PreviewRequest{SchemaVersion: 1, Source: source, Binding: fixture.binding, Capabilities: fixture.caps, Operation: planningsync.OperationUpdate}
	common, _ := fixture.preview(t, "--preview", request)
	if !reflect.DeepEqual(common.Preview, expected) {
		t.Error("authored CLI preview diverged from the existing common projection")
	}
}

func (fixture planningLegacyIssueRevisionCLI) assertReadOnly(t *testing.T, before map[string]collaborationFileModesEntry) {
	t.Helper()
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, fixture.cli.home)) {
		t.Error("preview changed source/state/home/vault bytes, modes, mtimes or entries")
	}
	for _, marker := range fixture.markers {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Error("preview invoked a fixture provider tripwire")
		}
	}
}
