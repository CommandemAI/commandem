package health

import (
	"os"
	"path/filepath"
	"testing"
)

func redirectSupport(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "health.json")
}

// A corrupt health.json is quarantined, not silently returned empty --
// the verb's next save would otherwise destroy finding history.
func TestLoadStateQuarantinesCorrupt(t *testing.T) {
	p := redirectSupport(t)
	if err := os.WriteFile(p, []byte("}{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	hs := LoadState()
	if len(hs.Projects) != 0 {
		t.Errorf("corrupt load should be empty, got %d projects", len(hs.Projects))
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf("corrupt file should be quarantined: %v", err)
	}
}

// A valid file loads normally (quarantine doesn't false-trip).
func TestLoadStateValid(t *testing.T) {
	p := redirectSupport(t)
	if err := os.WriteFile(p, []byte(`{"schema_version":1,"projects":{"x":{"findings":[]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadState().Projects["x"]; !ok {
		t.Error("valid file should load project x")
	}
	if _, err := os.Stat(p + ".corrupt"); !os.IsNotExist(err) {
		t.Error("valid file must not be quarantined")
	}
}
