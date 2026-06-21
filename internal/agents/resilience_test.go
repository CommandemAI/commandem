package agents

import (
	"os"
	"path/filepath"
	"testing"
)

// B1: agents.json is the agent-runtime store -- the worst place for a
// downgrade to silently strip fields. The ceiling lives in
// reloadFromDisk (called by every mutate), but every SIBLING store had a
// ceiling test and this one didn't. These pin the two protections the
// other stores' resilience_test.go files pin.

// A newer-schema agents.json must not be rewritten (the mutate's reload
// refuses, so save never runs).
func TestStoreRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	future := `{"schema_version":999,"agents":{},"runs":[]}`
	if err := os.WriteFile(path, []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt should read a future-version file: %v", err)
	}
	// Set routes through mutate -> reloadFromDisk, where the ceiling lives.
	if err := s.Set(&State{Project: "x", Phase: Planned}); err == nil {
		t.Fatal("Set should refuse to rewrite a newer-schema agents.json")
	}
	got, _ := os.ReadFile(path)
	if string(got) != future {
		t.Errorf("newer-schema file was rewritten despite refusal:\n got: %s", got)
	}
}

// A corrupt agents.json must block the write-back (mutate reloads, the
// parse fails, save is skipped) so the corrupt bytes survive for recovery
// instead of being overwritten with the in-memory state.
func TestStoreCorruptBlocksWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	// Start from a missing file (empty store, no error), then corrupt the
	// file behind it -- the scenario a crash mid-write produces.
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{ not json")
	if err := os.WriteFile(path, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(&State{Project: "x", Phase: Planned}); err == nil {
		t.Fatal("Set should fail when the on-disk agents.json is corrupt, not overwrite it")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(corrupt) {
		t.Errorf("corrupt agents.json was overwritten:\n got: %s", got)
	}
}

// The READ path (LoadStoreAt) QUARANTINES a corrupt agents.json and
// self-heals with an empty store rather than returning an error, so a
// `polaris kill`/queue/runner doesn't fail outright on a damaged store.
// The corrupt bytes survive as agents.json.corrupt for recovery.
func TestStoreCorruptReadQuarantines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	corrupt := []byte("{ not json")
	if err := os.WriteFile(path, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt should self-heal a corrupt store, not error: %v", err)
	}
	if s == nil || len(s.ListRuns()) != 0 {
		t.Fatalf("expected an empty store after quarantine, got %+v", s)
	}
	got, rerr := os.ReadFile(path + ".corrupt")
	if rerr != nil {
		t.Fatalf("corrupt agents.json was not quarantined: %v", rerr)
	}
	if string(got) != string(corrupt) {
		t.Errorf("quarantined bytes differ:\n got: %s", got)
	}
}
