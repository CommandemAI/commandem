package checks

import (
	"path/filepath"
	"testing"
)

// These cover the thin canonical-location wrappers (StorePath/LoadStore,
// HistoryPath/OpenHistory) that delegate to the support package for the
// base directory and to the *At variants for the actual work. Isolated via
// COMMANDEM_HOME so they never touch the real support dir.

func TestStorePath_UsesSupportDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	got := StorePath()
	want := filepath.Join(home, "check_state.json")
	if got != want {
		t.Errorf("StorePath() = %q, want %q", got, want)
	}
}

func TestLoadStore_CanonicalLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	s, err := LoadStore()
	if err != nil {
		t.Fatalf("LoadStore: %v", err)
	}
	if s.path != StorePath() {
		t.Errorf("store path = %q, want %q", s.path, StorePath())
	}
	// A fresh store with no on-disk file yet is empty, not an error.
	if s.Get("anything") != nil {
		t.Error("expected an empty store on first load")
	}

	// Round-trip through the canonical location.
	if err := s.Set("P", &Report{ProjectName: "P", Results: []Result{{OK: true}}}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	s2, err := LoadStore()
	if err != nil {
		t.Fatalf("LoadStore (reload): %v", err)
	}
	if s2.Get("P") == nil {
		t.Error("expected project to survive a reload through LoadStore")
	}
}

func TestHistoryPath_UsesSupportDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	got := HistoryPath()
	want := filepath.Join(home, "history.jsonl")
	if got != want {
		t.Errorf("HistoryPath() = %q, want %q", got, want)
	}
}

func TestOpenHistory_CanonicalLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	h, err := OpenHistory()
	if err != nil {
		t.Fatalf("OpenHistory: %v", err)
	}
	if h.path != HistoryPath() {
		t.Errorf("history path = %q, want %q", h.path, HistoryPath())
	}

	if err := h.Append(HistoryEntry{Project: "P", Event: "started"}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	h2, err := OpenHistory()
	if err != nil {
		t.Fatalf("OpenHistory (reopen): %v", err)
	}
	entries, err := h2.Tail(0)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	if len(entries) != 1 || entries[0].Project != "P" {
		t.Errorf("expected the appended entry to survive through the canonical location, got %+v", entries)
	}
}
