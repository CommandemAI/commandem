package checks

import (
	"os"
	"path/filepath"
	"testing"
)

// Save must refuse to rewrite a check_state.json stamped with a newer
// schema version (downgrade data-loss guard).
func TestCheckStoreSaveRefusesNewerSchema(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "check_state.json")
	if err := os.WriteFile(p, []byte(`{"schema_version":99,"reports":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("proj", &Report{}); err == nil {
		t.Error("Set/Save should refuse a newer-version check store")
	}
	// File untouched.
	b, _ := os.ReadFile(p)
	if string(b) != `{"schema_version":99,"reports":{}}` {
		t.Errorf("file was rewritten despite refusal: %s", b)
	}
}
