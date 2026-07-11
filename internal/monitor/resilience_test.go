package monitor

import (
	"os"
	"path/filepath"
	"testing"
)

// redirectSupport points support.Dir() at a temp HOME so these tests
// touch a throwaway monitor.json, never the real one.
func redirectSupport(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "monitor.json")
}

// A corrupt monitor.json must be quarantined, not silently returned as
// empty -- the next MutateState save would otherwise destroy the
// ConsecutiveDown counters that drive the attention bucket.
func TestLoadStateQuarantinesCorrupt(t *testing.T) {
	p := redirectSupport(t)
	if err := os.WriteFile(p, []byte("{ this is not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	ms := LoadState()
	if len(ms.Projects) != 0 {
		t.Errorf("corrupt load should return empty state, got %d projects", len(ms.Projects))
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf("corrupt file should be quarantined to %s.corrupt: %v", p, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("corrupt original should have been renamed away")
	}
}

// MutateState must refuse to rewrite a file stamped with a newer schema
// version (a downgrade scenario), so an older binary can't strip the
// newer binary's fields.
func TestMutateStateRefusesNewerSchema(t *testing.T) {
	p := redirectSupport(t)
	// Hand-stamp a future version with real data.
	future := `{"schema_version":99,"projects":{"svc":{"current_status":"down","consecutive_down":3,"history":[]}}}`
	if err := os.WriteFile(p, []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}
	err := MutateState(func(s *MonitorState) {
		s.Projects["svc"] = ProjectState{} // would clobber if it proceeded
	})
	if err == nil {
		t.Fatal("MutateState should refuse a newer-version file")
	}
	// The on-disk data must be untouched (still v99, still consecutive_down=3).
	b, rerr := os.ReadFile(p)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(b) != future {
		t.Errorf("file was modified despite refusal:\n got: %s\nwant: %s", b, future)
	}
}

// A current-version file mutates normally (guard doesn't false-trip).
func TestMutateStateAllowsCurrentSchema(t *testing.T) {
	redirectSupport(t)
	if err := MutateState(func(s *MonitorState) {
		s.Projects["svc"] = ProjectState{ConsecutiveDown: 1}
	}); err != nil {
		t.Fatalf("MutateState on current schema: %v", err)
	}
	if got := LoadState().Projects["svc"].ConsecutiveDown; got != 1 {
		t.Errorf("ConsecutiveDown = %d, want 1", got)
	}
}
