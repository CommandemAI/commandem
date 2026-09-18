package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestRolesVerbJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_WORKSPACE", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	run := func(args ...string) string {
		t.Helper()
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		return out
	}
	rows := func(args ...string) []roleRow {
		t.Helper()
		out := run(append(args, "--json")...)
		var payload struct {
			Roles []roleRow `json:"roles"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("decode %s: %v", out, err)
		}
		if len(payload.Roles) != 4 {
			t.Fatalf("roles: %+v", payload)
		}
		return payload.Roles
	}
	got := rows("roles")
	for i, role := range roles.All() {
		if got[i].Role != role || got[i].Source != "default" {
			t.Fatal(got)
		}
	}
	run("roles", "set", "worker", "codex/gpt-5-codex")
	if got := rows("roles")[1]; got.Agent != "codex" || got.Model != "gpt-5-codex" || got.Source != "global" {
		t.Fatal(got)
	}
	var prefs struct {
		Settings support.Preferences `json:"settings"`
	}
	if err := json.Unmarshal([]byte(run("prefs", "--json")), &prefs); err != nil {
		t.Fatal(err)
	}
	if prefs.Settings.Roles["worker"] != "codex/gpt-5-codex" {
		t.Fatal(prefs)
	}
	wd := t.TempDir()
	path := filepath.Join(wd, registry.ManifestName)
	original := "name = \"RolesFixture\"\n# owner conventions\n[roles]\n# worker choice\nworker = \"claude/sonnet\"\nresearch = \"local/vendor/model\"\n[custom]\nworker = \"untouched\"\n# roadmap guidance\n[[phase]]\ntitle = \"Next\"\nstatus = \"next\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "RolesFixture", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	if got := rows("roles", "RolesFixture")[1]; got.Agent != "claude" || got.Source != "manifest" {
		t.Fatal(got)
	}
	run("roles", "set", "worker", "gemini/flash", "RolesFixture")
	if got := rows("roles", "RolesFixture")[1]; got.Agent != "gemini" || got.Model != "flash" || got.Source != "manifest" {
		t.Fatal(got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != strings.Replace(original, "worker = \"claude/sonnet\"", "worker = \"gemini/flash\"", 1) {
		t.Fatalf("unexpected manifest edits: %s", raw)
	}
	if got := rows("roles")[1]; got.Agent != "codex" {
		t.Fatalf("project write changed global: %+v", got)
	}
	for _, args := range [][]string{
		{"roles", "set", "worker", "invalid/model"},
		{"roles", "set", "worker", "invalid/model", "RolesFixture"},
		{"roles", "set", "unknown", "claude"},
		{"roles", "set", "worker"},
		{"roles", "extra", "args"},
		{"prefs", "roles.worker", "invalid/model"},
	} {
		if code, out := execVerb(t, args...); code == 0 {
			t.Fatalf("accepted %v: %s", args, out)
		}
	}
	run("prefs", "roles.worker", "--clear")
	if got := rows("roles")[1]; got.Agent != "claude" || got.Source != "default" {
		t.Fatal(got)
	}
	for _, role := range roles.All() {
		key := "roles." + string(role)
		run("prefs", key, "local/vendor/model")
		if out := run("prefs", key); strings.TrimSpace(out) != "local/vendor/model" {
			t.Fatal(out)
		}
		run("prefs", key, "--clear")
	}
	if out := run("roles"); !strings.Contains(out, "AGENT/MODEL") || !strings.Contains(out, "claude/opus") {
		t.Fatal(out)
	}
	golden, err := os.ReadFile("testdata/golden/help_root.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := run("--help"); got != string(golden) {
		t.Fatal("root help differs from its golden")
	}
	// Keep the completeness/documentation guards in this focused suite too.
	TestKnownPrefsCoversEveryScalarField(t)
	TestEveryVerbDocumented(t)
}

func TestRolesRefusedUnattended(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	for _, args := range [][]string{{"roles", "--json"}, {"roles", "set", "worker", "codex/gpt-5-codex"}} {
		if refused, code := agentSelfGate(args); !refused || code == 0 {
			t.Fatalf("gate accepted %v", args)
		}
	}
	if _, err := os.Stat(support.SettingsPath()); !os.IsNotExist(err) {
		t.Fatalf("refusal wrote preferences: %v", err)
	}
}
