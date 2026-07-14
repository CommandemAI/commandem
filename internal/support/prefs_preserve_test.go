package support

import (
	"os"
	"strings"
	"testing"
)

// seedSettings points the support dir at a temp HOME and writes a settings.toml.
func seedSettings(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	path := SettingsPath()
	if path == "" {
		t.Fatal("no settings path")
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The bug that started this: a struct re-encode STRIPPED every key the writing
// binary's struct didn't know, so an older binary silently ate a newer one's
// fields. Here `future_setting` stands in for a key this binary has never heard
// of -- it must survive a save.
func TestSavePreservesUnknownKeys(t *testing.T) {
	path := seedSettings(t, `default_mode = "default"
future_setting = "written by a newer commandem"
local_llm_model = "qwen3:30b-a3b"
`)
	p, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	p.NtfyTopic = "alerts" // an ordinary, unrelated change
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), `future_setting = "written by a newer commandem"`) {
		t.Fatalf("an unknown key was STRIPPED by a save -- the exact data loss we're fixing:\n%s", got)
	}
	if !strings.Contains(string(got), `local_llm_model = "qwen3:30b-a3b"`) {
		t.Errorf("a known key was lost:\n%s", got)
	}
	if !strings.Contains(string(got), `ntfy_topic = "alerts"`) {
		t.Errorf("the intended change did not land:\n%s", got)
	}
}

// settings.toml is TOML precisely so it can carry comments (we advertise it as
// hand-editable and ship `prefs --edit`). A save that eats the user's notes
// makes that promise a lie.
func TestSavePreservesComments(t *testing.T) {
	path := seedSettings(t, `# my careful notes
default_mode = "default"

# 30b is the good one, do not switch to 8b
local_llm_model = "qwen3:30b-a3b"
`)
	p, _ := LoadPreferences()
	p.Lang = "es"
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	got := string(mustRead(t, path))
	for _, want := range []string{
		"# my careful notes",
		"# 30b is the good one, do not switch to 8b",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("comment %q was destroyed by a save:\n%s", want, got)
		}
	}
	if !strings.Contains(got, `lang = "es"`) {
		t.Errorf("the intended change did not land:\n%s", got)
	}
}

// Only the changed key may be touched. An unchanged key keeps its position, so a
// save produces a minimal diff rather than a reordered file.
func TestSaveTouchesOnlyChangedKeys(t *testing.T) {
	path := seedSettings(t, `default_mode = "default"
ntfy_topic = "alerts"
lang = "es"
`)
	p, _ := LoadPreferences()
	p.NtfyTopic = "urgent"
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(mustRead(t, path))), "\n")
	// Order preserved; only line 2's value differs.
	if lines[0] != `default_mode = "default"` || lines[1] != `ntfy_topic = "urgent"` || lines[2] != `lang = "es"` {
		t.Fatalf("key order/values not preserved surgically:\n%v", lines)
	}
}

// The ceiling: an older binary must REFUSE to rewrite (and thereby downgrade) a
// file a newer binary wrote, rather than silently clobbering it.
func TestSaveRefusesNewerSchema(t *testing.T) {
	seedSettings(t, `schema_version = 99
default_mode = "default"
`)
	p, err := LoadPreferences()
	if err != nil {
		t.Fatal(err) // a future schema must still READ fine
	}
	if p.SchemaVersion != 99 {
		t.Fatalf("read the schema stamp wrong: %d", p.SchemaVersion)
	}
	p.NtfyTopic = "x"
	if err := SavePreferences(p); err == nil {
		t.Fatal("saving over a NEWER-schema settings.toml should be refused, but it succeeded")
	}
}

// A save stamps the current schema so the ceiling has something to compare.
func TestSaveStampsSchemaVersion(t *testing.T) {
	path := seedSettings(t, "default_mode = \"default\"\n")
	p, _ := LoadPreferences()
	p.Lang = "de"
	if err := SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mustRead(t, path)), "schema_version = 1") {
		t.Errorf("save did not stamp the schema version:\n%s", mustRead(t, path))
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
