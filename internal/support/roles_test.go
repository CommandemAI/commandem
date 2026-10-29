package support

import (
	"os"
	"strings"
	"testing"
)

func TestRolesPreferencesPreserveComments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	original := "schema_version = 1\n# defaults\n[roles] # task bindings\nworker = \"claude/sonnet\" # implementation\nresearch = 'local/model#revision' # research\n[other]\nworker = \"untouched\"\n"
	if err := os.WriteFile(SettingsPath(), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.Roles["worker"] = "codex/gpt-5-codex"
	prefs.Roles["research"] = "local/new#revision"
	if err := SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.Replace(original, "claude/sonnet", "codex/gpt-5-codex", 1)
	expected = strings.Replace(expected, "'local/model#revision'", "\"local/new#revision\"", 1)
	if string(raw) != expected {
		t.Fatalf("unexpected edits: %s", raw)
	}
	delete(prefs.Roles, "worker")
	if err := SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPreferences()
	if err != nil || loaded.Roles["worker"] != "" || loaded.Roles["research"] != "local/new#revision" {
		t.Fatalf("cleared: %+v %v", loaded.Roles, err)
	}
	TestSaveLoadTOMLRoundTrip(t)
}

// TestRolesByTheaterPreservesCommentsAndRoundTrips is theater synergy #5's
// own persistence proof: a [roles.theater.<name>] table per theater is
// written surgically (comments elsewhere in the file untouched), reads
// back byte-identically through UnmarshalTOML's DecodeRoleTables side
// channel, and an edit to one theater never touches another's lines or
// the flat [roles]/[roles.tasks] tables sitting next to it.
func TestRolesByTheaterPreservesCommentsAndRoundTrips(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	original := "schema_version = 1\n" +
		"# defaults\n" +
		"[roles] # task bindings\n" +
		"worker = \"claude/sonnet\" # implementation\n" +
		"[roles.tasks]\n" +
		"docs = \"research\"\n" +
		"# the web-presence theater's own worker override\n" +
		"[roles.theater.web-presence]\n" +
		"worker = \"codex/gpt-5\"\n" +
		"[other]\n" +
		"worker = \"untouched\"\n"
	if err := os.WriteFile(SettingsPath(), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if got := prefs.RolesByTheater["web-presence"]["worker"]; got != "codex/gpt-5" {
		t.Fatalf("load: roles.theater.web-presence.worker = %q", got)
	}
	if prefs.Roles["worker"] != "claude/sonnet" || prefs.RolesTasks["docs"] != "research" {
		t.Fatalf("load: flat roles/tasks maps unexpectedly affected: %+v %+v", prefs.Roles, prefs.RolesTasks)
	}
	// Edit the one theater's binding -- must touch ONLY that table's line.
	prefs.RolesByTheater["web-presence"]["worker"] = "codex/gpt-5.1"
	if err := SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.Replace(original, "codex/gpt-5\"", "codex/gpt-5.1\"", 1)
	if string(raw) != expected {
		t.Fatalf("unexpected edits: %s", raw)
	}
	// Add a SECOND theater: a new table, the first theater's table and
	// every other line untouched.
	prefs.RolesByTheater["data-platform"] = map[string]string{"worker": "local/vendor-model"}
	if err := SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.RolesByTheater["web-presence"]["worker"]; got != "codex/gpt-5.1" {
		t.Fatalf("web-presence survived the second theater's addition: %q", got)
	}
	if got := loaded.RolesByTheater["data-platform"]["worker"]; got != "local/vendor-model" {
		t.Fatalf("data-platform: %q", got)
	}
	if loaded.Roles["worker"] != "claude/sonnet" || loaded.RolesTasks["docs"] != "research" {
		t.Fatalf("flat roles/tasks maps changed by a theater edit: %+v %+v", loaded.Roles, loaded.RolesTasks)
	}
	// Removing a theater entirely drops its table (including the header),
	// leaving the other theater and every other table intact.
	delete(loaded.RolesByTheater, "data-platform")
	if err := SavePreferences(loaded); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "data-platform") {
		t.Fatalf("removed theater table still present: %s", raw)
	}
	final, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if got := final.RolesByTheater["web-presence"]["worker"]; got != "codex/gpt-5.1" {
		t.Fatalf("web-presence after removing data-platform: %q", got)
	}
	if _, ok := final.RolesByTheater["data-platform"]; ok {
		t.Fatalf("data-platform should be gone: %+v", final.RolesByTheater)
	}
}
