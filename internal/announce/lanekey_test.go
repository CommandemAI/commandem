package announce

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCanonicalLaneKey(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Commandem", "Commandem\x01tab:0"},
		{"Commandem\x01tab:0", "Commandem\x01tab:0"},
		{"Commandem\x01tab:23", "Commandem\x01tab:23"},
		{"Commandem\x01secondary", "Commandem\x01secondary\x01tab:0"},
		{"Commandem\x01secondary\x01tab:2", "Commandem\x01secondary\x01tab:2"},
		{"Commandem|secondary", "Commandem|secondary|tab:0"},
		{"Commandem|tab:0", "Commandem|tab:0"},
		{"Commandem\x01admiral", "Commandem\x01admiral"}, // a panel key, not a chat pane
		{"sha256:abc", "sha256:abc"},
		{"", ""},
	} {
		if got := CanonicalLaneKey(tc.in); got != tc.want {
			t.Errorf("CanonicalLaneKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if !SameLaneKey("Commandem", "Commandem\x01tab:0") || !SameLaneKey("Commandem", "Commandem|tab:0") {
		t.Error("bare pane key must equal tab 0 in either separator")
	}
	if SameLaneKey("Commandem", "Commandem\x01tab:1") {
		t.Error("tab 1 is not the primary tab")
	}
}

func TestNamedRegistryMigratesBareKeyOnReadAndWrite(t *testing.T) {
	dir := namedFixture(t)
	path := filepath.Join(dir, "announce_names.json")
	old := `{"schema_version":2,"bindings":[{"name":"commandem-coord","project":"Commandem","preference_key":"Commandem","lane_key":"Commandem","created_at":"2026-10-24T12:00:00Z"}]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LookupName("commandem-coord")
	if err != nil || got.PreferenceKey != "Commandem\x01tab:0" || got.LaneKey != "Commandem\x01tab:0" {
		t.Fatalf("old bare binding must read as tab 0: %+v err=%v", got, err)
	}
	// A read never rewrites the file.
	if raw, _ := os.ReadFile(path); string(raw) != old {
		t.Fatal("read changed the registry bytes")
	}
	// Both ledger spellings find the same name.
	for _, key := range []string{"Commandem", "Commandem\x01tab:0"} {
		if name := NameForPreferenceKey(key); name != "commandem-coord" {
			t.Errorf("NameForPreferenceKey(%q) = %q", key, name)
		}
	}
	// A new name for another tab rewrites the file in the new form, keeps the schema.
	if _, err := SetName(NameBinding{Name: "other", Project: "Commandem", PreferenceKey: "Commandem\x01tab:5", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"preference_key": "Commandem\u0001tab:0"`) || strings.Contains(string(raw), `"preference_key": "Commandem"`) {
		t.Fatalf("write did not persist the tab:0 form: %s", raw)
	}
	// Re-setting the same name with the old bare key is the unchanged binding, not a conflict.
	if _, err := SetName(NameBinding{Name: "commandem-coord", Project: "Commandem", PreferenceKey: "Commandem"}); err != nil {
		t.Fatalf("bare key must match the migrated binding: %v", err)
	}
	// A newer schema is still refused, never rewritten.
	newer := `{"schema_version":9,"bindings":[]}`
	_ = os.WriteFile(path, []byte(newer), 0o600)
	if _, err := SetName(NameBinding{Name: "x", Project: "Commandem", PreferenceKey: "Commandem"}); err == nil {
		t.Fatal("newer schema must refuse the write")
	}
	if raw, _ := os.ReadFile(path); string(raw) != newer {
		t.Fatal("newer schema file was changed")
	}
}
