// `agents --export <name> --to managed-agents --deploy` (M3b, design-agent-
// builder.md section 5.2's roadmap follow-up, t-8198669e): the
// create-from-local publish path. Reuses fakeManagedAPI/managedFixture from
// managed_agents_test.go -- same package, same fake-server doctrine (no live
// API ever reached, nothing spent).
package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeDeployableAgentDef writes a from-scratch commandem.agent v1
// definition directly (never `--import`ed, so OriginateManaged's path
// applies, not ExportManaged's overlay) with an explicit model.id -- the
// one field the shipped Blank template deliberately omits (it resolves via
// routing.role instead, see TestAgentDeployRequiresModelID below) and the
// shipped Deep researcher template also declares local commandem stdio MCP,
// which Managed export omits with an explicit warning. This helper omits that
// local-only declaration so unrelated deploy tests focus on request shape.
func writeDeployableAgentDef(t *testing.T, projectDir, slug string, allow []string, mode string) {
	t.Helper()
	dir := filepath.Join(projectDir, ".commandem", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, len(allow))
	for i, a := range allow {
		quoted[i] = `"` + a + `"`
	}
	toml := "schema  = \"commandem.agent\"\n" +
		"version = 1\n" +
		"name        = \"Valid Bot\"\n" +
		"slug        = \"" + slug + "\"\n" +
		"description = \"A valid bot for deploy testing.\"\n" +
		"system      = \"You are a valid bot.\"\n" +
		"\n[model]\nid     = \"claude-opus-5-5\"\neffort = \"low\"\n" +
		"\n[tools]\nallow = [" + strings.Join(quoted, ", ") + "]\n" +
		"\n[permissions]\nmode   = \"" + mode + "\"\npolicy = \"fleet\"\n"
	if err := os.WriteFile(filepath.Join(dir, slug+".toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAgentDeployDryRunPreviewNoHTTP is the default-dry-run half: without
// --execute, --deploy prints the exact request it would send and makes NO
// HTTP call at all, even though a Managed surface is registered and
// reachable. Seen RED before this unit: --deploy did not exist as a flag
// ("unknown flag: --deploy").
func TestAgentDeployDryRunPreviewNoHTTP(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("deploy-proj")
	writeDeployableAgentDef(t, dir, "valid-bot", []string{"read", "grep", "glob"}, "plan")
	mf := newManagedFixture(t, c, "anthropic")

	out, stderr, code := mf.run(c, "agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy")
	if code != 0 {
		t.Fatalf("deploy (dry run) exited %d: out=%s err=%s", code, out, stderr)
	}
	idx := strings.Index(out, "{")
	if idx < 0 {
		t.Fatalf("expected a JSON preview in stdout, got: %s", out)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(out[idx:]), &object); err != nil {
		t.Fatalf("decode deploy preview JSON: %v\n%s", err, out)
	}
	if object["name"] != "Valid Bot" {
		t.Fatalf("expected name \"Valid Bot\" in preview, got %v", object["name"])
	}
	model, _ := object["model"].(map[string]any)
	if model["id"] != "claude-opus-5-5" {
		t.Fatalf("expected model.id in preview, got %#v", object["model"])
	}
	if postCount, _ := mf.fake.agentSnapshot(); postCount != 0 {
		t.Fatalf("dry-run preview must make NO POST /v1/agents, got %d", postCount)
	}
}

// TestAgentDeployExecuteCreatesAgent is the --execute half: exactly one
// POST /v1/agents, carrying the originated request body (name, model,
// tools with the D7-derived permission policy). Seen RED before this unit:
// no --execute flag, and OriginateManaged did not exist to build the body
// from a local (never-imported) definition at all.
func TestAgentDeployExecuteCreatesAgent(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("deploy-proj")
	writeDeployableAgentDef(t, dir, "valid-bot", []string{"read", "grep", "glob"}, "plan")
	mf := newManagedFixture(t, c, "anthropic")

	out, stderr, code := mf.run(c, "agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy", "--execute", "--yes")
	if code != 0 {
		t.Fatalf("deploy --execute --yes exited %d: out=%s err=%s", code, out, stderr)
	}
	postCount, body := mf.fake.agentSnapshot()
	if postCount != 1 {
		t.Fatalf("expected exactly 1 POST /v1/agents, got %d", postCount)
	}
	if body["name"] != "Valid Bot" {
		t.Fatalf("expected name \"Valid Bot\", got %v", body["name"])
	}
	model, _ := body["model"].(map[string]any)
	if model["id"] != "claude-opus-5-5" {
		t.Fatalf("expected model.id claude-opus-5-5, got %#v", body["model"])
	}
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("expected exactly one tools entry, got %#v", body["tools"])
	}
	toolset, _ := tools[0].(map[string]any)
	defaultConfig, _ := toolset["default_config"].(map[string]any)
	policy, _ := defaultConfig["permission_policy"].(map[string]any)
	if policy["type"] != "always_allow" {
		t.Fatalf("expected always_allow (plan mode, read-only capability set), got %#v", policy)
	}
}

// TestAgentDeployExecuteGatedForUnattendedAndPlugin proves --deploy
// --execute is refused inside an unattended run or a plugin, "like
// --apply" (the task's own acceptance line), while the PREVIEW (no
// --execute) is NOT gated -- a read-only preview spends/writes nothing, so
// gating it would be inconsistent with every other dry-run-first verb in
// this codebase.
func TestAgentDeployExecuteGatedForUnattendedAndPlugin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("deploy-proj")
	writeDeployableAgentDef(t, dir, "valid-bot", []string{"read"}, "plan")
	mf := newManagedFixture(t, c, "anthropic")

	for _, extra := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		env := append(append([]string{}, mf.env...), extra...)
		if _, _, code := c.runEnv(env, "agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy", "--execute", "--yes"); code == 0 {
			t.Errorf("deploy --execute from unattended/plugin (%v) unexpectedly succeeded", extra)
		}
		// The dry-run preview must still work under the same env.
		if _, stderr, code := c.runEnv(env, "agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy"); code != 0 {
			t.Errorf("deploy preview (no --execute) from unattended/plugin (%v) unexpectedly refused: %s", extra, stderr)
		}
	}
	if postCount, _ := mf.fake.agentSnapshot(); postCount != 0 {
		t.Fatalf("gated/preview calls must never POST, got %d", postCount)
	}
}

// TestAgentDeployExecuteRequiresConfirmation proves --execute without --yes
// prompts and aborts on a non-affirmative (here: no stdin at all, which
// confirmYes reads as EOF -> not affirmative) rather than silently
// proceeding.
func TestAgentDeployExecuteRequiresConfirmation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("deploy-proj")
	writeDeployableAgentDef(t, dir, "valid-bot", []string{"read"}, "plan")
	mf := newManagedFixture(t, c, "anthropic")

	out, _, code := mf.run(c, "agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy", "--execute")
	if code == 0 {
		t.Fatalf("expected --execute with no --yes and no confirmation to abort, got exit 0: %s", out)
	}
	if postCount, _ := mf.fake.agentSnapshot(); postCount != 0 {
		t.Fatalf("an aborted confirmation must never POST, got %d", postCount)
	}
}

// TestAgentDeployRequiresModelID pins the honest refusal (OriginateManaged's
// own doc comment) for a definition that resolves its model through
// routing.role instead of an explicit model.id -- the shipped Blank
// template, deliberately, "resolves through the `worker` role so the
// owner's roles bindings decide the engine". Managed Agents has no concept
// of a commandem role and requires a concrete model, so this must be a
// clear, actionable refusal in BOTH the preview and --execute forms, never
// a request sent with a missing/guessed model.
func TestAgentDeployRequiresModelID(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("deploy-proj")
	mf := newManagedFixture(t, c, "anthropic")
	if _, stderr, code := mf.run(c, "agents", "deploy-proj", "--create", "Blank Bot", "--template", "blank"); code != 0 {
		t.Fatalf("create from blank template: %d %s", code, stderr)
	}

	out, stderr, code := mf.run(c, "agents", "deploy-proj", "--export", "blank-bot", "--to", "managed-agents", "--deploy")
	if code == 0 {
		t.Fatalf("expected a refusal for a definition with no model.id, got exit 0: %s", out)
	}
	if !strings.Contains(stderr, "doesn't name a specific model") || strings.Contains(stderr, "model.id") {
		t.Fatalf("expected a plain refusal about the missing model, got: %s", stderr)
	}
	if postCount, _ := mf.fake.agentSnapshot(); postCount != 0 {
		t.Fatalf("refused preview must never POST, got %d", postCount)
	}
}

// TestAgentDeployRefusedWithNoManagedSurfaceRegistered proves --execute
// refuses cleanly (never panics, never silently no-ops as success) when no
// Managed Agents fleet surface is registered at all.
func TestAgentDeployRefusedWithNoManagedSurfaceRegistered(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("deploy-proj")
	writeDeployableAgentDef(t, dir, "valid-bot", []string{"read"}, "plan")

	out, stderr, code := c.run("agents", "deploy-proj", "--export", "valid-bot", "--to", "managed-agents", "--deploy", "--execute", "--yes")
	if code == 0 {
		t.Fatalf("expected a refusal with no registered Managed Agents surface, got exit 0: %s", out)
	}
	if !strings.Contains(stderr, "fleet add") {
		t.Fatalf("expected guidance naming `fleet add`, got: %s", stderr)
	}
}

// TestAgentDeployRefusedForImportedDefinition proves --deploy is strictly
// the FROM-SCRATCH path: a definition that WAS imported (carries
// Managed.Raw) must be refused by --deploy and pointed at plain --export
// instead, so the two paths can never silently produce two different
// answers for what Export already treats as an edit.
func TestAgentDeployRefusedForImportedDefinition(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("deploy-proj")
	mf := newManagedFixture(t, c, "anthropic")
	fixture, err := filepath.Abs(filepath.Join("..", "..", "internal", "agentdef", "testdata", "managed", "blank-agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := mf.run(c, "agents", "deploy-proj", "--import", fixture, "--apply"); code != 0 {
		t.Fatalf("import: %d %s", code, stderr)
	}

	out, stderr, code := mf.run(c, "agents", "deploy-proj", "--export", "untitled-agent", "--to", "managed-agents", "--deploy")
	if code == 0 {
		t.Fatalf("expected --deploy to refuse an IMPORTED definition, got exit 0: %s", out)
	}
	if !strings.Contains(stderr, "imported from Managed Agents") || strings.Contains(stderr, "ExportManaged") {
		t.Fatalf("expected a plain refusal pointing at plain export, got: %s", stderr)
	}
	if postCount, _ := mf.fake.agentSnapshot(); postCount != 0 {
		t.Fatalf("refused deploy must never POST, got %d", postCount)
	}
}
