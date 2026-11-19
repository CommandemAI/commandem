package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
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
	if _, err := agentaccount.Add("codex", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("codex", "personal"); err != nil {
		t.Fatal(err)
	}
	run("roles", "set", "worker", "codex/gpt-5-codex@high", "--account", "work", "--fallback-account", "personal")
	if got := rows("roles")[1]; got.Account != "work" || got.FallbackAccount != "personal" || got.Effort != "high" {
		t.Fatal(got)
	}
	if err := json.Unmarshal([]byte(run("prefs", "--json")), &prefs); err != nil {
		t.Fatal(err)
	}
	if got := prefs.Settings.Roles["worker"]; got != "codex/gpt-5-codex@high;account=work;fallback=personal" {
		t.Fatalf("stored role = %q", got)
	}
	if code, out := execVerb(t, "roles", "set", "worker", "codex", "--account", "missing"); code != 2 || !strings.Contains(out, "not found") {
		t.Fatalf("unknown profile: exit %d %s", code, out)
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

func TestRolesVerbTasksJSON(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := roleFixture(t, "# task choices\n# >>> commandem roadmap (managed: edit phases in the Commandem app or `commandem roadmap`) >>>\n[[phase]]\ntitle = \"Next\"\nstatus = \"next\"\n# <<< commandem roadmap <<<\n")
	path := filepath.Join(dir, registry.ManifestName)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		return out
	}
	rows := func(project ...string) map[string]taskRoleRow {
		t.Helper()
		out := run(append([]string{"roles", "--json"}, project...)...)
		var payload struct {
			Tasks []taskRoleRow `json:"tasks"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatal(err, out)
		}
		if len(payload.Tasks) != 5 {
			t.Fatalf("tasks: %+v", payload.Tasks)
		}
		result := map[string]taskRoleRow{}
		for _, row := range payload.Tasks {
			result[row.Kind] = row
		}
		if len(result) != 5 {
			t.Fatal("duplicate task kinds", payload.Tasks)
		}
		return result
	}
	defaults := map[string]roles.Role{"plan": roles.Super, "review": roles.Super, "implement": roles.Worker, "research": roles.Research, "trivial": roles.Trivial}
	for kind, want := range defaults {
		if got := rows()[kind]; got.Role != want || got.Source != "default" {
			t.Fatal(kind, got)
		}
	}
	run("roles", "set-task", "review", "worker")
	if got := rows()["review"]; got.Role != roles.Worker || got.Source != "global" {
		t.Fatal(got)
	}
	if code, out := execVerb(t, "roles", "set-task", "plan", "nonesuch"); code != 2 {
		t.Fatalf("exit %d: %s", code, out)
	}
	run("roles", "set-task", "implement", "super", "role-fixture")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	table := strings.Index(string(raw), "[roles.tasks]")
	marker := strings.Index(string(raw), "# >>> commandem roadmap")
	if table < 0 || marker < 0 || table >= marker {
		t.Fatalf("task table must precede roadmap: %s", raw)
	}
	// Removing only the inserted table must recover all authored bytes.
	if strings.TrimSuffix(string(raw[:table]), "\n")+string(raw[marker:]) != string(original) {
		t.Fatalf("authored content changed: %s", raw)
	}
	cfg, err := registry.LoadManifest(dir)
	if err != nil || cfg.RolesTasks["implement"] != "super" {
		t.Fatalf("manifest tasks: %+v, %v", cfg.RolesTasks, err)
	}
	if got := rows("role-fixture")["implement"]; got.Role != roles.Super || got.Source != "manifest" {
		t.Fatal(got)
	}
	if got := rows()["implement"]; got.Role != roles.Worker || got.Source != "default" {
		t.Fatal("project write changed global", got)
	}
}

func TestRolesTaskPrefsCompleteness(t *testing.T) {
	roleFixture(t, "")
	TestKnownPrefsCoversEveryScalarField(t)
	for _, kind := range []string{"plan", "review", "implement", "research", "trivial"} {
		key := "roles.tasks." + kind
		if !isKnownPref(key) {
			t.Fatalf("missing known preference %s", key)
		}
		for _, args := range [][]string{{"prefs", key, "research"}, {"prefs", key}, {"prefs", key, "--clear"}, {"prefs", key}} {
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("%v: %d %s", args, code, out)
			}
			prefs, err := support.LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			want := prefs.RolesTasks[kind]
			if len(args) == 2 && want == "" && !strings.Contains(out, key+" is not set (built-in default applies)") {
				t.Fatalf("cleared read %s: %q", key, out)
			}
			if len(args) == 2 && want != "" && strings.TrimSpace(out) != want {
				t.Fatalf("read %s = %q, stored %q", key, out, want)
			}
			if len(args) == 3 && args[2] == "research" && want != "research" {
				t.Fatalf("set %s = %q", key, want)
			}
			if len(args) == 3 && args[2] == "--clear" && want != "" {
				t.Fatalf("clear %s = %q", key, want)
			}
		}
	}
}

// TestRolesTheaterFlagPrecedenceAndWrite is theater synergy #5's CLI-level
// proof: `roles set <role> <binding> --theater <name>` writes the GLOBAL
// [roles.theater.<name>] table, `roles <pattern>` auto-derives the theater
// layer when the project belongs to exactly one, an explicit `--theater`
// always wins, and every disclosed row names its source "theater:<name>"
// when that layer actually won (roles.ResolveForTheater's own contract).
func TestRolesTheaterFlagPrecedenceAndWrite(t *testing.T) {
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
	rolesJSON := func(args ...string) (map[string]roleRow, string) {
		t.Helper()
		out := run(append(args, "--json")...)
		var payload struct {
			Theater string    `json:"theater"`
			Roles   []roleRow `json:"roles"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("decode %s: %v", out, err)
		}
		byRole := map[string]roleRow{}
		for _, row := range payload.Roles {
			byRole[string(row.Role)] = row
		}
		return byRole, payload.Theater
	}

	// Writing the global theater table (no project pattern).
	run("roles", "set", "worker", "codex/gpt-5", "--theater", "web-presence")
	var prefs struct {
		Settings support.Preferences `json:"settings"`
	}
	if err := json.Unmarshal([]byte(run("prefs", "--json")), &prefs); err != nil {
		t.Fatal(err)
	}
	if got := prefs.Settings.RolesByTheater["web-presence"]["worker"]; got != "codex/gpt-5" {
		t.Fatalf("stored theater binding = %q", got)
	}
	run("roles", "set", "super", "claude/opus", "--theater", "data-platform")

	// Explicit --theater preview (no project pattern): source discloses
	// "theater:<name>" exactly when that layer wins, and must not leak
	// across theater names.
	rows, theater := rolesJSON("roles", "--theater", "web-presence")
	if theater != "web-presence" || rows["worker"].Agent != "codex" || rows["worker"].Model != "gpt-5" || rows["worker"].Source != "theater:web-presence" {
		t.Fatalf("explicit web-presence preview: %+v theater=%q", rows["worker"], theater)
	}
	if rows["super"].Source != "default" {
		t.Fatalf("web-presence must not see data-platform's super binding: %+v", rows["super"])
	}
	rows, theater = rolesJSON("roles", "--theater", "data-platform")
	if theater != "data-platform" || rows["super"].Agent != "claude" || rows["super"].Model != "opus" || rows["super"].Source != "theater:data-platform" {
		t.Fatalf("explicit data-platform preview: %+v theater=%q", rows["super"], theater)
	}

	// No --theater, no pattern: unchanged, the theater layer never applies.
	rows, theater = rolesJSON("roles")
	if theater != "" || rows["worker"].Source != "default" {
		t.Fatalf("bare roles must skip the theater layer: %+v theater=%q", rows["worker"], theater)
	}

	// A project in exactly ONE theater auto-applies it.
	opWriteProject(t, "single-theater", nil, nil,
		"[[campaign]]\ntitle = \"Marketing site\"\ntheater = \"web-presence\"\n")
	rows, theater = rolesJSON("roles", "single-theater")
	if theater != "web-presence" || rows["worker"].Agent != "codex" || rows["worker"].Source != "theater:web-presence" {
		t.Fatalf("single-theater auto-apply: %+v theater=%q", rows["worker"], theater)
	}

	// The project's own manifest override still wins over the auto-applied
	// theater.
	run("roles", "set", "worker", "gemini/flash", "single-theater")
	rows, theater = rolesJSON("roles", "single-theater")
	if theater != "web-presence" || rows["worker"].Agent != "gemini" || rows["worker"].Source != "manifest" {
		t.Fatalf("manifest over auto-applied theater: %+v theater=%q", rows["worker"], theater)
	}

	// A project in TWO theaters refuses ambiguity rather than guessing.
	opWriteProject(t, "dual-theater", nil, nil,
		"[[campaign]]\ntitle = \"Marketing site\"\ntheater = \"web-presence\"\n\n"+
			"[[campaign]]\ntitle = \"Internal data\"\ntheater = \"data-platform\"\n")
	code, out := execVerb(t, "roles", "dual-theater", "--json")
	if code == 0 {
		t.Fatalf("dual-theater project resolved without --theater: %s", out)
	}
	if !strings.Contains(out, "web-presence") || !strings.Contains(out, "data-platform") || !strings.Contains(out, "dual-theater") {
		t.Fatalf("ambiguous-theater refusal did not name the project and both theaters: %s", out)
	}
	// An explicit --theater disambiguates even a multi-theater project.
	rows, theater = rolesJSON("roles", "dual-theater", "--theater", "data-platform")
	if theater != "data-platform" || rows["super"].Source != "theater:data-platform" {
		t.Fatalf("explicit --theater on a dual-theater project: %+v theater=%q", rows["super"], theater)
	}

	// --theater is refused combined with a project pattern on `set` (the
	// binding is a global table, never per-project) and with `set-task`
	// (no task-kind-routing counterpart exists for a theater).
	for _, args := range [][]string{
		{"roles", "set", "worker", "claude/sonnet", "single-theater", "--theater", "web-presence"},
		{"roles", "set-task", "plan", "super", "--theater", "web-presence"},
	} {
		if code, out := execVerb(t, args...); code == 0 {
			t.Fatalf("accepted %v: %s", args, out)
		}
	}
}
