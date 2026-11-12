package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindPlugin_Executable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	pluginsDir := filepath.Join(dir, ".config", "polaris", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create an executable plugin.
	pluginPath := filepath.Join(pluginsDir, "polaris-deploy")
	if err := os.WriteFile(pluginPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := findPlugin("deploy")
	if got != pluginPath {
		t.Errorf("findPlugin(\"deploy\") = %q, want %q", got, pluginPath)
	}
}

func TestFindPlugin_Missing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	// No plugins dir exists at all.
	got := findPlugin("nonexistent")
	if got != "" {
		t.Errorf("findPlugin(\"nonexistent\") = %q, want \"\"", got)
	}
}

func TestFindPlugin_NotExecutable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	pluginsDir := filepath.Join(dir, ".config", "polaris", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create a non-executable file.
	pluginPath := filepath.Join(pluginsDir, "polaris-broken")
	if err := os.WriteFile(pluginPath, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := findPlugin("broken")
	if got != "" {
		t.Errorf("findPlugin(\"broken\") = %q, want \"\" (not executable)", got)
	}
}

func TestFindPlugin_Directory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	pluginsDir := filepath.Join(dir, ".config", "polaris", "plugins")
	if err := os.MkdirAll(filepath.Join(pluginsDir, "polaris-isdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := findPlugin("isdir")
	if got != "" {
		t.Errorf("findPlugin(\"isdir\") = %q, want \"\" (is a directory)", got)
	}
}

func TestListPlugins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	pluginsDir := filepath.Join(dir, ".config", "polaris", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create several plugins + one non-matching file.
	for _, name := range []string{"polaris-beta", "polaris-alpha", "unrelated-script"} {
		mode := os.FileMode(0o755)
		if name == "unrelated-script" {
			mode = 0o755 // executable but wrong prefix
		}
		if err := os.WriteFile(filepath.Join(pluginsDir, name), []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	// Create a non-executable plugin (should be excluded).
	if err := os.WriteFile(filepath.Join(pluginsDir, "polaris-noexec"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := listPlugins()
	want := []string{"alpha", "beta"}
	if len(got) != len(want) {
		t.Fatalf("listPlugins() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("listPlugins()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestExecPlugin_EnvVars(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	pluginsDir := filepath.Join(dir, ".config", "polaris", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create a plugin that writes env vars to a file.
	outFile := filepath.Join(dir, "env-out.txt")
	script := "#!/bin/sh\nenv | grep COMMANDEM_ > " + outFile + "\n"
	pluginPath := filepath.Join(pluginsDir, "polaris-envcheck")
	if err := os.WriteFile(pluginPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	code := execPlugin(pluginPath, nil)
	if code != 0 {
		t.Fatalf("execPlugin returned %d, want 0", code)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("reading env output: %v", err)
	}
	output := string(data)

	for _, want := range []string{"COMMANDEM_PLUGIN=1", "COMMANDEM_SUPPORT_DIR=", "COMMANDEM_REGISTRY_DIR=", "COMMANDEM_BIN="} {
		if !strings.Contains(output, want) {
			t.Errorf("plugin env missing %q in:\n%s", want, output)
		}
	}
}

func TestExecPlugin_ExitCode(t *testing.T) {
	dir := t.TempDir()

	// Create a plugin that exits with code 42.
	pluginPath := filepath.Join(dir, "polaris-fail")
	if err := os.WriteFile(pluginPath, []byte("#!/bin/sh\nexit 42\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	code := execPlugin(pluginPath, nil)
	if code != 42 {
		t.Errorf("execPlugin exit code = %d, want 42", code)
	}
}

func TestExecPlugin_ArgsPassThrough(t *testing.T) {
	dir := t.TempDir()

	// Create a plugin that writes its args to a file.
	outFile := filepath.Join(dir, "args-out.txt")
	script := "#!/bin/sh\necho \"$@\" > " + outFile + "\n"
	pluginPath := filepath.Join(dir, "polaris-echo")
	if err := os.WriteFile(pluginPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	code := execPlugin(pluginPath, []string{"hello", "world", "--flag"})
	if code != 0 {
		t.Fatalf("execPlugin returned %d, want 0", code)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(string(data))
	if got != "hello world --flag" {
		t.Errorf("plugin args = %q, want %q", got, "hello world --flag")
	}
}

func TestPluginFleetGate(t *testing.T) {
	// Non-plugin invocation: the gate is always a no-op, whatever the verb.
	t.Setenv("COMMANDEM_PLUGIN", "")
	for _, verb := range []string{"autopilot", "conduct", "status"} {
		if refused, _ := pluginFleetGate([]string{verb, "--execute"}); refused {
			t.Errorf("gate refused %q for a NON-plugin invocation", verb)
		}
	}

	// Plugin-invoked: the contract is enforced.
	t.Setenv("COMMANDEM_PLUGIN", "1")

	// Refused outright (unattended execution / server / outward).
	for _, verb := range []string{"autopilot", "nudge", "runner", "web", "control", "node", "deploy"} {
		refused, code := pluginFleetGate([]string{verb, "someproj"})
		if !refused || code != 1 {
			t.Errorf("plugin gate should refuse %q outright (refused=%v code=%d)", verb, refused, code)
		}
	}

	// Refused only WITH --execute; the dry-run preview is allowed.
	for _, verb := range []string{"conduct", "orchestrate", "recipe"} {
		if refused, _ := pluginFleetGate([]string{verb, "run", "x", "--all"}); refused {
			t.Errorf("plugin gate should ALLOW %q dry-run (no --execute)", verb)
		}
		if refused, code := pluginFleetGate([]string{verb, "run", "x", "--all", "--execute"}); !refused || code != 1 {
			t.Errorf("plugin gate should refuse %q --execute (refused=%v code=%d)", verb, refused, code)
		}
		// --execute=true form is caught too.
		if refused, _ := pluginFleetGate([]string{verb, "--all", "--execute=true"}); !refused {
			t.Errorf("plugin gate missed %q --execute=true", verb)
		}
	}
	if refused, _ := pluginFleetGate([]string{"automations", "--json"}); refused {
		t.Error("plugin should be able to inspect Automations")
	}
	if refused, code := pluginFleetGate([]string{"automations", "--run", "brief", "--apply"}); !refused || code != 1 {
		t.Error("plugin should not perform an Automation effect")
	}
	if refused, code := pluginFleetGate([]string{"triggers", "--install"}); !refused || code != 1 {
		t.Error("plugin should not arm Automations")
	}

	// Observe + stage-dispatch stay allowed -- the whole point of COMMANDEM_BIN.
	for _, verb := range []string{"status", "queue", "recall", "search", "enqueue", "open", "ack", "snooze", "health"} {
		if refused, _ := pluginFleetGate([]string{verb, "someproj"}); refused {
			t.Errorf("plugin gate should ALLOW the observe/stage verb %q", verb)
		}
	}

	// M3 (Managed Agents): `fleet add --kind managed-agents` mints a new
	// spend-capable credential reference, so it is refused outright for a
	// plugin -- unlike an ordinary Outpost `fleet add`/`fleet ls`, which
	// stay allowed (no credential of their own to mint).
	if refused, code := pluginFleetGate([]string{"fleet", "add", "anthropic", "--kind", "managed-agents", "--credential-ref", "X", "--environment", "e"}); !refused || code != 1 {
		t.Errorf("plugin gate should refuse fleet add --kind managed-agents (refused=%v code=%d)", refused, code)
	}
	if refused, code := pluginFleetGate([]string{"fleet", "add", "anthropic", "--kind=managed-agents"}); !refused || code != 1 {
		t.Errorf("plugin gate should refuse --kind=managed-agents form too (refused=%v code=%d)", refused, code)
	}
	if refused, _ := pluginFleetGate([]string{"fleet", "add", "mynode", "https://box:7375", "--token-file", "f"}); refused {
		t.Error("plugin gate should ALLOW an ordinary Outpost fleet add")
	}
	if refused, _ := pluginFleetGate([]string{"fleet", "ls"}); refused {
		t.Error("plugin gate should ALLOW fleet ls")
	}
	if refused, _ := pluginFleetGate([]string{"fleet", "rm", "anthropic"}); refused {
		t.Error("plugin gate should ALLOW fleet rm (reduces capability, mints nothing)")
	}

	// release: the bare preview spends/writes nothing and stays allowed for a
	// plugin; --apply/--push create a commit + tag (or push one) and are
	// refused, mirroring conduct/orchestrate/recipe's preview-vs-dispatch split.
	if refused, _ := pluginFleetGate([]string{"release", "Commandem"}); refused {
		t.Error("plugin gate should ALLOW release's bare preview")
	}
	if refused, _ := pluginFleetGate([]string{"release", "Commandem", "--json"}); refused {
		t.Error("plugin gate should ALLOW release --json preview")
	}
	if refused, code := pluginFleetGate([]string{"release", "Commandem", "--apply"}); !refused || code != 1 {
		t.Errorf("plugin gate should refuse release --apply (refused=%v code=%d)", refused, code)
	}
	if refused, code := pluginFleetGate([]string{"release", "Commandem", "--push"}); !refused || code != 1 {
		t.Errorf("plugin gate should refuse release --push (refused=%v code=%d)", refused, code)
	}
	if refused, code := pluginFleetGate([]string{"release", "Commandem", "--apply", "--yes"}); !refused || code != 1 {
		t.Errorf("plugin gate should refuse release --apply even with --yes (refused=%v code=%d)", refused, code)
	}
}

func TestTryPluginDispatch_NoPlugin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	found, _ := tryPluginDispatch([]string{"nonexistent-verb"})
	if found {
		t.Error("tryPluginDispatch found a plugin that doesn't exist")
	}
}

func TestTryPluginDispatch_SkipsFlags(t *testing.T) {
	// Args starting with "-" should not be treated as plugin names.
	found, _ := tryPluginDispatch([]string{"--version"})
	if found {
		t.Error("tryPluginDispatch should skip flag-like args")
	}
}

func TestCmdPlugins_Path(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	// Drive through the real cobra tree so the --path flag parse is exercised.
	// The exit code confirms no panic.
	if code := execute([]string{"plugins", "--path"}); code != 0 {
		t.Errorf("plugins --path = %d, want 0", code)
	}
}

func TestCmdPlugins_Empty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	if code := execute([]string{"plugins"}); code != 0 {
		t.Errorf("plugins = %d, want 0", code)
	}
}

// Committee audit C1/C2: an agent that shells `commandem <verb>` must not
// bypass its own guardrails (exec = sh -c, no policy) or rewrite the policy
// it runs under (claudeArgs re-reads policy EVERY turn, so a mid-run write
// is live next turn).
func TestAgentSelfGate(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	for _, verb := range []string{"exec", "policy", "prefs", "persona", "guardrails", "env", "hooks",
		"autopilot", "runner", "web", "deploy"} {
		refused, code := agentSelfGate([]string{verb, "whatever"})
		if !refused || code != 1 {
			t.Errorf("%s: not refused inside an agent run (refused=%v code=%d)", verb, refused, code)
		}
	}
	for _, verb := range []string{"status", "search", "recall", "queue", "open"} {
		if refused, _ := agentSelfGate([]string{verb}); refused {
			t.Errorf("%s: observation verb must stay allowed", verb)
		}
	}
	if refused, code := agentSelfGate([]string{"gate", "preflight", "Commandem"}); !refused || code != 1 {
		t.Errorf("gate preflight: not refused inside an agent run (refused=%v code=%d)", refused, code)
	}
	if refused, code := agentSelfGate([]string{"gate", "--id", "release", "preflight", "Commandem"}); !refused || code != 1 {
		t.Errorf("gate preflight with leading flags: not refused (refused=%v code=%d)", refused, code)
	}
	for _, operation := range []string{"show", "validate", "resolve"} {
		if refused, _ := agentSelfGate([]string{"gate", operation, "Commandem"}); refused {
			t.Errorf("gate %s must stay available as a non-executing operation", operation)
		}
	}
	if refused, _ := agentSelfGate([]string{"automations", "--json"}); refused {
		t.Error("an agent may inspect Automations")
	}
	for _, args := range [][]string{{"automations", "--run", "brief", "--apply"}, {"triggers", "--watch"}, {"triggers", "--install"}} {
		if refused, code := agentSelfGate(args); !refused || code != 1 {
			t.Errorf("%v: agent must not perform or arm Automations", args)
		}
	}
	// M3 (Managed Agents): an unattended run must not register a NEW
	// spend-capable Managed surface for itself -- the same self-escalation
	// class as policy/prefs/persona/env above. An ordinary Outpost fleet add
	// (no credential of its own to mint) stays allowed, like `queue`/`open`.
	if refused, code := agentSelfGate([]string{"fleet", "add", "anthropic", "--kind", "managed-agents", "--credential-ref", "X", "--environment", "e"}); !refused || code != 1 {
		t.Errorf("fleet add --kind managed-agents: not refused inside an agent run (refused=%v code=%d)", refused, code)
	}
	if refused, _ := agentSelfGate([]string{"fleet", "add", "mynode", "https://box:7375", "--token-file", "f"}); refused {
		t.Error("an ordinary Outpost fleet add must stay allowed inside an agent run")
	}
	if refused, _ := agentSelfGate([]string{"fleet", "ls"}); refused {
		t.Error("fleet ls must stay allowed inside an agent run")
	}
	// release: the bare preview stays allowed (same as queue/open above);
	// --apply/--push commit + tag (and push) and must be refused -- an
	// unattended run must not cut its own release.
	if refused, _ := agentSelfGate([]string{"release", "Commandem"}); refused {
		t.Error("release's bare preview must stay allowed inside an agent run")
	}
	if refused, code := agentSelfGate([]string{"release", "Commandem", "--apply"}); !refused || code != 1 {
		t.Errorf("release --apply: not refused inside an agent run (refused=%v code=%d)", refused, code)
	}
	if refused, code := agentSelfGate([]string{"release", "Commandem", "--push"}); !refused || code != 1 {
		t.Errorf("release --push: not refused inside an agent run (refused=%v code=%d)", refused, code)
	}
	// quick: the bare listing and --render/--save (read/author a template,
	// never execute anything) stay allowed; --run EXECUTES a declared
	// script and must be refused, same class as exec.
	if refused, _ := agentSelfGate([]string{"quick", "Commandem"}); refused {
		t.Error("quick's bare listing must stay allowed inside an agent run")
	}
	if refused, _ := agentSelfGate([]string{"quick", "Commandem", "--render", "review-diff"}); refused {
		t.Error("quick --render must stay allowed inside an agent run")
	}
	if refused, code := agentSelfGate([]string{"quick", "Commandem", "--run", "check"}); !refused || code != 1 {
		t.Errorf("quick --run: not refused inside an agent run (refused=%v code=%d)", refused, code)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if refused, _ := agentSelfGate([]string{"exec", "x"}); refused {
		t.Error("gate fired outside an agent run")
	}
}

// exec must also be refused for plugin-invoked commandem (it was the one
// execution verb missing from the plugin list).
func TestPluginRefusesExec(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if refused, code := pluginFleetGate([]string{"exec", "--all", "rm -rf /"}); !refused || code != 1 {
		t.Errorf("plugin exec not refused (refused=%v code=%d)", refused, code)
	}
}

// quick --run executes a declared script; a plugin may list/render/save a
// template but must not dispatch execution.
func TestPluginRefusesQuickRun(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if refused, _ := pluginFleetGate([]string{"quick", "Commandem"}); refused {
		t.Error("plugin should be able to list quick-actions sections")
	}
	if refused, _ := pluginFleetGate([]string{"quick", "Commandem", "--render", "review-diff"}); refused {
		t.Error("plugin should be able to render a saved template")
	}
	if refused, code := pluginFleetGate([]string{"quick", "Commandem", "--run", "deploy", "--yes"}); !refused || code != 1 {
		t.Errorf("plugin quick --run not refused (refused=%v code=%d)", refused, code)
	}
}

func TestPluginRefusesGatePreflightButAllowsInspection(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if refused, code := pluginFleetGate([]string{"gate", "preflight", "Commandem"}); !refused || code != 1 {
		t.Fatalf("plugin gate preflight not refused (refused=%v code=%d)", refused, code)
	}
	if refused, _ := pluginFleetGate([]string{"gate", "validate", "Commandem"}); refused {
		t.Fatal("plugin gate validate should remain observable")
	}
}
