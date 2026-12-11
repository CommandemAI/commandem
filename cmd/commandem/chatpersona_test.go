package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef/compile"
	"github.com/CommandemAI/commandem/internal/agents"
)

func TestResolveChatPersonaBuiltinTemplate(t *testing.T) {
	p, err := resolveChatPersona(t.TempDir(), "reviewer")
	if err != nil || p == nil {
		t.Fatalf("reviewer template: %v %v", p, err)
	}
	if p.Role != "reviewer" || strings.TrimSpace(p.System) == "" {
		t.Fatalf("want role+instructions, got %+v", p)
	}
}

func TestResolveChatPersonaProjectShadowsTemplate(t *testing.T) {
	dir := t.TempDir()
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Mine\"\nslug = \"reviewer\"\nsystem = \"PROJECT-OWNED\"\n[persona]\nrole = \"tester\"\n"
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, "reviewer.toml"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := resolveChatPersona(dir, "reviewer")
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	if p.System != "PROJECT-OWNED" || p.Role != "tester" {
		t.Fatalf("project definition must shadow the template: %+v", p)
	}
}

func TestResolveChatPersonaRefusals(t *testing.T) {
	if p, err := resolveChatPersona(t.TempDir(), ""); p != nil || err != nil {
		t.Fatal("empty = no persona, no error")
	}
	if _, err := resolveChatPersona(t.TempDir(), "../etc/passwd"); err == nil {
		t.Fatal("a path-shaped slug must be refused")
	}
	if _, err := resolveChatPersona(t.TempDir(), "no-such-persona"); err == nil {
		t.Fatal("unknown slug must error")
	}
}

// persona.loadout surfaces additively in the lists the app reads.
func TestAgentsListSurfacesPersonaLoadout(t *testing.T) {
	dir := t.TempDir()
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Mine\"\nslug = \"mine\"\nsystem = \"s\"\n[persona]\nrole = \"tester\"\nloadout = \"deep-research\"\n"
	if err := os.WriteFile(filepath.Join(ad, "mine.toml"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := loadAgentDefinitionRows(dir)
	if len(rows) != 1 || rows[0].PersonaLoadout != "deep-research" {
		t.Fatalf("rows=%+v", rows)
	}
}

// internal/agents mirrors the Gemini capability vocabulary (it cannot import
// compile, which imports it). This keeps the two copies identical.
func TestPersonaGeminiToolsMatchCompile(t *testing.T) {
	all := map[string]bool{}
	for _, n := range compile.GeminiAllToolNames() {
		all[n] = true
	}
	if len(all) != len(agents.PersonaGeminiTools) {
		t.Fatalf("mirror has %d tools, compile has %d", len(agents.PersonaGeminiTools), len(all))
	}
	for capName, tool := range agents.PersonaGeminiTools {
		if got := compile.GeminiToolNames([]string{capName}); len(got) != 1 || got[0] != tool {
			t.Errorf("%s: mirror %q, compile %v", capName, tool, got)
		}
	}
}

// An unresolved slug refuses the chat start with a plain error and no persona
// (the prior behavior silently ran without one).
func TestChatPersonaFromEnvRefusesUnresolvedSlug(t *testing.T) {
	t.Setenv(chatPersonaEnv, "no-such-persona")
	p, err := chatPersonaFromEnv(t.TempDir())
	if err == nil || p != nil || !strings.Contains(err.Error(), "Persona > None") {
		t.Fatalf("p=%v err=%v", p, err)
	}
	// Red control: a resolvable slug and an unset variable both pass.
	t.Setenv(chatPersonaEnv, "reviewer")
	if p, err := chatPersonaFromEnv(t.TempDir()); err != nil || p == nil {
		t.Fatalf("builtin reviewer refused: %v", err)
	}
	t.Setenv(chatPersonaEnv, "")
	if p, err := chatPersonaFromEnv(t.TempDir()); err != nil || p != nil {
		t.Fatalf("unset must be no persona: %v %v", p, err)
	}
}

// Declared tool limit, empty translation: a definition whose allow-list names
// only unknown capabilities is limited to NOTHING, not unlimited.
func TestResolveChatPersonaDeclaredEmptyLimit(t *testing.T) {
	dir := t.TempDir()
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Odd\"\nslug = \"odd-one\"\nsystem = \"x\"\n[persona]\nrole = \"reviewer\"\n[tools]\nallow = [\"read\", \"Bash(git show:*)\"]\n"
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, "odd-one.toml"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := resolveChatPersona(dir, "odd-one")
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	if !p.LimitDeclared || strings.Join(p.Tools, ",") != "Read" || len(p.BashPatterns) != 1 {
		t.Fatalf("limit not carried (pattern must not widen to Bash): %+v", p)
	}
}

// Audit H4: a project definition that exists but cannot be loaded must refuse
// the chat start, not fall back to the built-in template of the same slug.
func TestResolveChatPersonaBrokenProjectDefinitionRefuses(t *testing.T) {
	dir := t.TempDir()
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, "reviewer.toml"), []byte("schema = \"commandem.agent\"\nversion = 1\nslug = \"reviewer\"\nsystem = [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := resolveChatPersona(dir, "reviewer")
	if err == nil || p != nil {
		t.Fatalf("a broken project definition must refuse, got %+v %v", p, err)
	}
}

// Audit M1: a persona that declares MCP servers is limited to those servers
// not handed every ambient server.
func TestPersonaDeclaredMCPNarrowsClaudeToTheDeclaredSet(t *testing.T) {
	dir := t.TempDir()
	ad := filepath.Join(dir, ".commandem", "agents")
	_ = os.MkdirAll(ad, 0o755)
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"M\"\nslug = \"mcp-one\"\nsystem = \"x\"\n[tools]\nallow = [\"read\"]\n[[mcp_servers]]\nname = \"docs\"\nurl = \"https://example.invalid/mcp\"\n"
	if err := os.WriteFile(filepath.Join(ad, "mcp-one.toml"), []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := resolveChatPersona(dir, "mcp-one")
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	args := strings.Join(agents.PersonaArgsForTest(p), "\x00")
	if !strings.Contains(args, "--strict-mcp-config") || !strings.Contains(args, "https://example.invalid/mcp") {
		t.Fatalf("declared servers must run under --strict-mcp-config with only their own config: %q", args)
	}
}

// S6a: once a persona slug has resolved from a PROJECT definition, deleting
// that file must refuse, not fall back to the (wider) built-in template of the
// same name. The project file is agent-writable, so deletion is as easy as
// breakage.
func TestResolveChatPersonaDeletedProjectDefinitionRefuses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	ad := filepath.Join(dir, ".commandem", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Mine\"\nslug = \"reviewer\"\nsystem = \"PROJECT-OWNED\"\n[persona]\nrole = \"tester\"\n"
	path := filepath.Join(ad, "reviewer.toml")
	if err := os.WriteFile(path, []byte(def), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := resolveChatPersona(dir, "reviewer"); err != nil || p == nil || p.System != "PROJECT-OWNED" {
		t.Fatalf("project definition: %+v %v", p, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if p, err := resolveChatPersona(dir, "reviewer"); err == nil || p != nil {
		t.Fatalf("a deleted project definition must refuse, got %+v %v", p, err)
	}
	// Control: a slug that was never project-defined still uses the built-in.
	if p, err := resolveChatPersona(t.TempDir(), "reviewer"); err != nil || p == nil {
		t.Fatalf("the built-in must still resolve for a project that never defined it: %v", err)
	}
}

// Third audit #5: the origin record was keyed by directory, so a fresh
// worktree of the same repo had no record and fell back again; a corrupt
// record was read as empty.
func TestProjectPersonaOriginSurvivesAFreshWorktreeOfTheSameRepo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	for _, a := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "b"}} {
		c := exec.Command("git", append([]string{"-C", repo}, a...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	ad := filepath.Join(repo, ".commandem", "agents")
	_ = os.MkdirAll(ad, 0o755)
	def := "schema = \"commandem.agent\"\nversion = 1\nname = \"Mine\"\nslug = \"reviewer\"\nsystem = \"PROJECT-OWNED\"\n[persona]\nrole = \"tester\"\n"
	path := filepath.Join(ad, "reviewer.toml")
	_ = os.WriteFile(path, []byte(def), 0o600)
	if p, err := resolveChatPersona(repo, "reviewer"); err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
	_ = os.Remove(path)
	lane := filepath.Join(t.TempDir(), "lane")
	if out, err := exec.Command("git", "-C", repo, "worktree", "add", "-q", "-b", "agent/x", lane).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if p, err := resolveChatPersona(lane, "reviewer"); err == nil || p != nil {
		t.Fatalf("a fresh worktree of the repo must still refuse, got %+v %v", p, err)
	}
}

func TestProjectPersonaRecordCorruptIsQuarantinedNotReadAsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rec := projectPersonaRecordPath()
	_ = os.MkdirAll(filepath.Dir(rec), 0o755)
	_ = os.WriteFile(rec, []byte("{not json"), 0o600)
	_ = readProjectPersonaRecord()
	if _, err := os.Stat(rec + ".corrupt"); err != nil {
		t.Fatalf("a corrupt record must be quarantined to .corrupt: %v", err)
	}
}

// Owner 2026-12-11: the Admiral chat runs as the Admiral persona. The app
// exports the built-in slug "commander" (the frozen template key; "admiral"
// resolves to nothing and would refuse the start) with the prompt-only flag.
func TestAdmiralChatPersonaResolvesPromptOnly(t *testing.T) {
	t.Setenv(chatPersonaEnv, "commander")
	t.Setenv(chatPersonaPromptOnlyEnv, "1")
	p, err := chatPersonaFromEnv(t.TempDir())
	if err != nil || p == nil {
		t.Fatalf("the Admiral chat's persona slug must resolve: %v %v", p, err)
	}
	if !strings.Contains(strings.Join(strings.Fields(p.System), " "), "is addressed to you: do the work yourself") {
		t.Errorf("resolved system prompt is not the Admiral persona")
	}
	// The template's tools.allow (read..bash) would become --tools without the
	// sub-agent tool plus an empty strict MCP config: the Admiral could no
	// longer start the Coordinator. Prompt-only keeps every tool.
	if p.LimitDeclared || len(p.Tools) > 0 || len(p.BashPatterns) > 0 || p.DeclaresMCP || p.MCPConfig != "" {
		t.Errorf("prompt-only persona still limits tools or MCP: %+v", p)
	}
}

// Without the flag a persona keeps its declared limit (no silent widening).
func TestChatPersonaKeepsItsLimitWithoutPromptOnly(t *testing.T) {
	t.Setenv(chatPersonaEnv, "commander")
	t.Setenv(chatPersonaPromptOnlyEnv, "")
	p, err := chatPersonaFromEnv(t.TempDir())
	if err != nil || p == nil || !p.LimitDeclared {
		t.Fatalf("want the template's declared limit: %+v %v", p, err)
	}
}
