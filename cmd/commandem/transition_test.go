package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func transitionFixture(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	project := filepath.Join(home, "repo")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	registryDir := filepath.Join(supportDir, "projects")
	if err := os.MkdirAll(registryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", project)
	if err := os.WriteFile(filepath.Join(registryDir, "P.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{Name: "P", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	now := time.Now().UTC()
	entry := matrixIndexEntry{Provider: "codex", Account: "default", Root: filepath.Join(home, ".codex"),
		Path: filepath.Join(home, ".codex", "sessions", "s1.jsonl"), SourceKey: "source-1", CWD: project,
		Parser: "codex-v1", Size: 100, Digest: "sha256:session", Valid: true, Activity: now,
		Data: sessiongraph.SessionData{ID: "s1", Source: "codex", Account: "default", Project: "P"}}
	index := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: now,
		Entries: map[string]matrixIndexEntry{matrixEntryKey(entry): entry}, Tombstones: map[string]matrixTombstone{}}
	if err := saveMatrixIndex(matrixIndexPath(), index); err != nil {
		t.Fatal(err)
	}
	return project, sessiongraph.MatrixNodeID("codex", "default", "s1")
}

func TestTransitionCLIUsesNativeSessionNotMatrixNode(t *testing.T) {
	_, node := transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node,
		"--to-project", "P", "--to-provider", "codex", "--to-session", "s1", "--to-node", node,
		"--reason", "model_change", "--to-model", "gpt-6-sol")
	if code != 0 {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var plan transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &plan); err != nil {
		t.Fatalf("decode %q: %v", output, err)
	}
	if plan.Status != "ready" || !plan.NativeResume.Eligible ||
		plan.NativeResume.TargetNativeSessionID != "s1" || plan.NativeResume.TargetMatrixNodeID != node {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.NativeResume.TargetNativeSessionID == node {
		t.Fatal("Matrix node id escaped as provider resume id")
	}
}

func TestTransitionCLIBlockedPlanIsValidExitZero(t *testing.T) {
	transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--from-project", "P", "--from-provider", "codex", "--from-session", "s1",
		"--to-project", "P", "--to-provider", "codex", "--policy", "matrix_bridge",
		"--reason", "agent_change", "--intent", "browse")
	if code != 0 {
		t.Fatalf("blocked plan code=%d output=%s", code, output)
	}
	var plan transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &plan); err != nil || plan.Status != "blocked" ||
		len(plan.Errors) != 1 || plan.Errors[0].Code != "cross_project_context_requires_continue" {
		t.Fatalf("blocked plan = %+v err=%v", plan, err)
	}
}

func TestTransitionCLIRejectsMalformedRequestAtExitTwo(t *testing.T) {
	transitionFixture(t)
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || output == "" {
		t.Fatalf("code=%d output=%q", code, output)
	}
	var envelope struct {
		Error transitionplan.ValidationError `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || envelope.Error.Code != "unsupported_schema" {
		t.Fatalf("error envelope = %+v err=%v", envelope, err)
	}
}

func TestTransitionCLIGeneratesFreshTransitionIdentityPerInvocation(t *testing.T) {
	transitionFixture(t)
	var ids []string
	for i := 0; i < 2; i++ {
		code, output := execVerb(t, "transition", "plan", "--json",
			"--to-project", "P", "--to-provider", "codex", "--reason", "fresh_chat")
		if code != 0 {
			t.Fatalf("invocation %d code=%d output=%s", i, code, output)
		}
		var plan transitionplan.Plan
		if err := json.Unmarshal([]byte(output), &plan); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, plan.TransitionID)
	}
	if ids[0] == ids[1] || !strings.HasPrefix(ids[0], "transition:") || !strings.HasPrefix(ids[1], "transition:") {
		t.Fatalf("transition ids = %v", ids)
	}
}

func TestTransitionCLIUsesOnlyConfiguredAPIProfiles(t *testing.T) {
	transitionFixture(t)
	code, output := execVerb(t, "transition", "plan", "--json",
		"--to-project", "P", "--to-provider", "api:Missing", "--reason", "fresh_chat")
	if code != 0 {
		t.Fatalf("missing API profile code=%d output=%s", code, output)
	}
	var blocked transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &blocked); err != nil || blocked.Status != "blocked" ||
		len(blocked.Errors) != 1 || blocked.Errors[0].Code != "provider_unsupported" {
		t.Fatalf("missing API profile plan=%+v err=%v", blocked, err)
	}

	providers := `[[profiles]]
name = "TeamCase"
family = "openai-compatible"
base_url = "https://example.invalid/v1"
models = ["demo-model"]
default_model = "demo-model"
`
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "providers.toml"), []byte(providers), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output = execVerb(t, "transition", "plan", "--json",
		"--to-project", "P", "--to-provider", "API:TeamCase", "--to-model", "demo-model", "--reason", "fresh_chat")
	if code != 0 {
		t.Fatalf("configured API profile code=%d output=%s", code, output)
	}
	var ready transitionplan.Plan
	if err := json.Unmarshal([]byte(output), &ready); err != nil || ready.Status != "ready" || ready.Destination.Provider != "api:TeamCase" {
		t.Fatalf("configured API profile plan=%+v err=%v", ready, err)
	}
}

func TestTransitionCLIRejectsPathShapedOpaqueIDsWithoutEcho(t *testing.T) {
	transitionFixture(t)
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, TransitionID: "transition:test",
		Reason: transitionplan.ReasonAgentChange, Intent: transitionplan.IntentBrowse, RequestedPolicy: transitionplan.PolicyAuto,
		Source: &transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"},
			Session:   transitionplan.SessionIdentity{Kind: "native", NativeSessionID: "/Users/example/private"}},
		Destination: transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"}, Session: transitionplan.SessionIdentity{Kind: "fresh"}},
		Privacy: transitionplan.Privacy{Mode: transitionplan.PrivacyStandard}}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || strings.Contains(output, "/Users/example/private") {
		t.Fatalf("code=%d output=%s", code, output)
	}
	var envelope struct {
		Error transitionplan.ValidationError `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || envelope.Error.Code != "invalid_identity" {
		t.Fatalf("error envelope=%+v err=%v", envelope, err)
	}
}

func TestTransitionCLIPrivacyAcknowledgementIsAuthoritative(t *testing.T) {
	project, _ := transitionFixture(t)
	manifest := "name = \"P\"\nworking_dir = \"" + project + "\"\n[privacy]\nclassification = \"internal\"\ncategories = [\"health\"]\n"
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"transition", "plan", "--json", "--to-project", "P", "--to-provider", "codex", "--reason", "fresh_chat"}
	code, output := execVerb(t, args...)
	var blocked transitionplan.Plan
	if code != 0 || json.Unmarshal([]byte(output), &blocked) != nil || blocked.Status != "blocked" || blocked.Errors[0].Code != "privacy_ack_required" {
		t.Fatalf("unacknowledged code=%d plan=%+v output=%s", code, blocked, output)
	}
	code, output = execVerb(t, append(args, "--acknowledge-privacy")...)
	var ready transitionplan.Plan
	if code != 0 || json.Unmarshal([]byte(output), &ready) != nil || ready.Status != "ready" || !ready.Privacy.Acknowledged {
		t.Fatalf("acknowledged code=%d plan=%+v output=%s", code, ready, output)
	}
}

func TestTransitionCLIInputErrorsDoNotEchoCallerData(t *testing.T) {
	transitionFixture(t)
	marker := "synthetic-sensitive-marker"
	request := transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion, TransitionID: "transition:test",
		Reason: marker, Intent: transitionplan.IntentBrowse, RequestedPolicy: transitionplan.PolicyAuto,
		Destination: transitionplan.Identity{ProjectID: "P", Provider: "codex", Account: "default",
			Workspace: transitionplan.Workspace{Kind: "main", ID: "P"}}, Privacy: transitionplan.Privacy{Mode: transitionplan.PrivacyStandard}}
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "plan", "--json", "--request", path)
	if code != 2 || strings.Contains(output, marker) {
		t.Fatalf("enum error echoed caller data: code=%d output=%s", code, output)
	}
	code, output = execVerb(t, "transition", "plan", "--json", "--request", "/Users/"+marker+"/request.json")
	if code != 2 || strings.Contains(output, marker) || strings.Contains(output, "/Users/") {
		t.Fatalf("open error echoed path: code=%d output=%s", code, output)
	}
}
