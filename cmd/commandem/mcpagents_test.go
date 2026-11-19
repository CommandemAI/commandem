package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission 834 follow-up: `mcp add` wrote only .mcp.json, which only Claude
// Code reads. `--agent claude|codex|gemini|all` (default claude, back-compat)
// writes the SAME resolved server spec into the config file each CLI
// actually reads: Gemini CLI's project-scoped .gemini/settings.json
// (verified against the installed gemini CLI 0.59.0 -- `gemini mcp add`
// defaults to --scope project and writes a byte-identical entry shape to
// what mcpSpecFor already builds), and Codex CLI's GLOBAL ~/.codex/config.toml
// (verified against the installed codex CLI 0.160.0 -- `codex mcp add` prints
// "Added global MCP server" and its own `mcp add --help` has no project/scope
// flag at all, so there is no project-scoped equivalent to target).

// mcpAgentTestHome isolates both the user home and Codex's higher-priority
// config override. A chat-launched test process can inherit CODEX_HOME even
// after HOME is replaced, including in tests that expect a refusal.
func mcpAgentTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	return home
}

// --- Gemini writer ---

func TestMCPAddAgentGeminiWritesProjectSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "geminiproj")

	code, out := execVerb(t, "mcp", "add", "geminiproj", "playwright", "--agent", "gemini")
	if code != 0 {
		t.Fatalf("mcp add --agent gemini exit %d: %s", code, out)
	}
	// Claude's .mcp.json must NOT be touched.
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
		t.Error(".mcp.json was written even though --agent gemini was requested")
	}
	b, err := os.ReadFile(filepath.Join(dir, ".gemini", "settings.json"))
	if err != nil {
		t.Fatalf("no .gemini/settings.json written: %v", err)
	}
	if !strings.Contains(string(b), `"playwright"`) || !strings.Contains(string(b), `"@playwright/mcp@0.0.86"`) {
		t.Errorf(".gemini/settings.json missing the playwright server: %s", b)
	}
}

func TestMCPAddAgentGeminiPreservesOtherTopLevelKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "geminiproj2")
	if err := os.MkdirAll(filepath.Join(dir, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{"mcpServers":{"mine":{"command":"keepme"}},"ide":{"enabled":true}}`
	if err := os.WriteFile(filepath.Join(dir, ".gemini", "settings.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "geminiproj2", "fetch", "--agent", "gemini")
	if code != 0 {
		t.Fatalf("mcp add --agent gemini exit %d: %s", code, out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".gemini", "settings.json"))
	if !strings.Contains(string(b), `"mine"`) || !strings.Contains(string(b), `"keepme"`) {
		t.Errorf("clobbered the user's existing gemini server: %s", b)
	}
	if !strings.Contains(string(b), `"ide"`) {
		t.Errorf("dropped an unrelated top-level key: %s", b)
	}
	if !strings.Contains(string(b), `"fetch"`) {
		t.Errorf("new server not added: %s", b)
	}
}

func TestMCPAddAgentGeminiRefusesCorrupt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "geminibad")
	if err := os.MkdirAll(filepath.Join(dir, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte(`{"mcpServers": {NOT JSON`)
	p := filepath.Join(dir, ".gemini", "settings.json")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "geminibad", "fetch", "--agent", "gemini")
	if code == 0 {
		t.Fatalf("expected refusal on corrupt .gemini/settings.json, got exit 0: %s", out)
	}
	after, _ := os.ReadFile(p)
	if string(after) != string(corrupt) {
		t.Error("corrupt .gemini/settings.json was modified; it must be left untouched")
	}
}

// --- Codex writer ---

func TestMCPAddAgentCodexWritesGlobalConfigToml(t *testing.T) {
	home := mcpAgentTestHome(t)
	mcpTestProject(t, "codexproj")

	code, out := execVerb(t, "mcp", "add", "codexproj", "fetch", "--agent", "codex")
	if code != 0 {
		t.Fatalf("mcp add --agent codex exit %d: %s", code, out)
	}
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("no ~/.codex/config.toml written: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, `[mcp_servers.fetch]`) {
		t.Errorf("missing [mcp_servers.fetch] table: %s", s)
	}
	if !strings.Contains(s, `command = "uvx"`) {
		t.Errorf("missing command: %s", s)
	}
	// A disclosure note about codex's GLOBAL (not per-project) scope must
	// appear -- it's not obvious from a single-project `mcp add` invocation
	// that the write reaches every other project's codex sessions too.
	if !strings.Contains(strings.ToLower(out), "global") {
		t.Errorf("no disclosure that codex's MCP config is global: %s", out)
	}
}

func TestMCPAddAgentCodexAdditivePreservesOtherContent(t *testing.T) {
	home := mcpAgentTestHome(t)
	mcpTestProject(t, "codexproj2")

	cfgDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := "notify = [\"/path/to/notifier\"]\n\n[projects.\"/private/tmp/x\"]\ntrust_level = \"trusted\"\n"
	cfgPath := filepath.Join(cfgDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "codexproj2", "fetch", "--agent", "codex")
	if code != 0 {
		t.Fatalf("mcp add --agent codex exit %d: %s", code, out)
	}
	b, _ := os.ReadFile(cfgPath)
	s := string(b)
	if !strings.Contains(s, `notify = ["/path/to/notifier"]`) {
		t.Errorf("dropped the unrelated notify key: %s", s)
	}
	if !strings.Contains(s, `[projects."/private/tmp/x"]`) {
		t.Errorf("dropped an unrelated project trust section: %s", s)
	}
	if !strings.Contains(s, `[mcp_servers.fetch]`) {
		t.Errorf("new server not added: %s", s)
	}
}

func TestMCPAddAgentCodexRefusesCorruptToml(t *testing.T) {
	home := mcpAgentTestHome(t)
	mcpTestProject(t, "codexbad")

	cfgDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.toml")
	corrupt := []byte("this = [is not valid toml\n")
	if err := os.WriteFile(cfgPath, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "mcp", "add", "codexbad", "fetch", "--agent", "codex")
	if code == 0 {
		t.Fatalf("expected refusal on corrupt config.toml, got exit 0: %s", out)
	}
	after, _ := os.ReadFile(cfgPath)
	if string(after) != string(corrupt) {
		t.Error("corrupt config.toml was modified; it must be left untouched")
	}
}

// Codex's own config.toml stores LITERAL env values (confirmed empirically:
// `codex mcp add --env KEY=VALUE` writes the literal value with no ${VAR}
// reference mechanism for the stdio env table); commandem's `--env NAME`
// flow deliberately never collects a literal secret value
// (mcpEnvRefsFromFlags). So a stdio preset needing declared env vars is
// refused for codex specifically, rather than writing a broken literal
// "${NAME}" string that would pass that text to the spawned server as-is.
func TestMCPAddAgentCodexRefusesStdioEnvVars(t *testing.T) {
	home := mcpAgentTestHome(t)
	mcpTestProject(t, "codexslack")

	code, out := execVerb(t, "mcp", "add", "codexslack", "slack", "--agent", "codex",
		"--env", "SLACK_BOT_TOKEN", "--env", "SLACK_TEAM_ID")
	if code == 0 {
		t.Fatalf("expected refusal for codex + stdio env vars, got exit 0: %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); err == nil {
		b, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
		if strings.Contains(string(b), "slack") {
			t.Fatalf("a broken codex entry was still written: %s", b)
		}
	}
}

// Codex DOES support literal HTTP header values via `http_headers` (verified
// directly: a hand-written `[mcp_servers.x.http_headers]` table round-trips
// through `codex mcp list --json`), so a remote server needing a bearer
// token (github-readonly) IS fully supported for codex -- consistent with
// the existing literal-value precedent Claude's own --bearer already uses.
func TestMCPAddAgentCodexRemoteWritesLiteralHeader(t *testing.T) {
	home := mcpAgentTestHome(t)
	mcpTestProject(t, "codexgh")

	code, out := execVerb(t, "mcp", "add", "codexgh", "github-readonly", "--agent", "codex", "--bearer", "ghp_test")
	if code != 0 {
		t.Fatalf("mcp add --agent codex exit %d: %s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("no config.toml written: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, `[mcp_servers.github-readonly.http_headers]`) {
		t.Errorf("missing http_headers subtable: %s", s)
	}
	if !strings.Contains(s, `Authorization = "Bearer ghp_test"`) {
		t.Errorf("missing literal bearer header: %s", s)
	}
}

// --- --agent all ---

func TestMCPAddAgentAllWritesClaudeAndGeminiReportsCodexSkip(t *testing.T) {
	home := mcpAgentTestHome(t)
	dir := mcpTestProject(t, "allproj")

	code, out := execVerb(t, "mcp", "add", "allproj", "slack", "--agent", "all",
		"--env", "SLACK_BOT_TOKEN", "--env", "SLACK_TEAM_ID")
	if code != 0 {
		t.Fatalf("mcp add --agent all exit %d: %s", code, out)
	}
	claudeB, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatalf("claude .mcp.json not written: %v", err)
	}
	if !strings.Contains(string(claudeB), `${SLACK_BOT_TOKEN}`) {
		t.Errorf("claude .mcp.json missing env ref: %s", claudeB)
	}
	geminiB, err := os.ReadFile(filepath.Join(dir, ".gemini", "settings.json"))
	if err != nil {
		t.Fatalf("gemini settings.json not written: %v", err)
	}
	if !strings.Contains(string(geminiB), `${SLACK_BOT_TOKEN}`) {
		t.Errorf("gemini settings.json missing env ref: %s", geminiB)
	}
	// codex is reported as skipped, not silently dropped, and the whole
	// multi-agent add still exits 0 because the other two agents succeeded.
	if !strings.Contains(strings.ToLower(out), "codex") {
		t.Errorf("no mention of codex's skip in output: %s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); err == nil {
		b, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
		if strings.Contains(string(b), "slack") {
			t.Fatalf("codex should not have a broken slack entry: %s", b)
		}
	}
}

func TestMCPAddAgentAllJSONReportsPerAgent(t *testing.T) {
	mcpAgentTestHome(t)
	mcpTestProject(t, "alljsonproj")

	code, out := execVerb(t, "mcp", "add", "alljsonproj", "fetch", "--agent", "all", "--json")
	if code != 0 {
		t.Fatalf("mcp add --agent all --json exit %d: %s", code, out)
	}
	for _, want := range []string{`"claude"`, `"codex"`, `"gemini"`} {
		if !strings.Contains(out, want) {
			t.Errorf("--json output missing %s: %s", want, out)
		}
	}
}

// --- validation + back-compat ---

func TestMCPAddAgentInvalidValueRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "badagentproj")

	code, out := execVerb(t, "mcp", "add", "badagentproj", "fetch", "--agent", "bogus")
	if code == 0 {
		t.Fatalf("expected refusal for an unrecognized --agent, got exit 0: %s", out)
	}
	if !strings.Contains(out, "bogus") {
		t.Errorf("refusal doesn't name the bad value: %s", out)
	}
}

// Default (no --agent) must be byte-for-byte the pre-existing claude-only
// behavior -- a regression guard for every caller that never passed --agent.
func TestMCPAddNoAgentFlagIsClaudeOnlyBackCompat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "backcompatproj")

	code, out := execVerb(t, "mcp", "add", "backcompatproj", "fetch")
	if code != 0 {
		t.Fatalf("mcp add exit %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err != nil {
		t.Fatalf("claude .mcp.json not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gemini", "settings.json")); err == nil {
		t.Error("gemini settings.json written even though --agent was not passed")
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); err == nil {
		t.Error("codex config.toml written even though --agent was not passed")
	}
}
