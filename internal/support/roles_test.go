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
