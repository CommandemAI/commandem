package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A corrupt state.json is QUARANTINED and loadState self-heals with an
// empty state rather than failing every `status`/`ack`/`snooze` until a
// manual repair. The corrupt bytes survive as state.json.corrupt (not a
// silent overwrite).
func TestLoadStateCorruptQuarantines(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := statePath()
	if p == "" {
		t.Skip("state path unavailable in this environment")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{ not json")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := loadState()
	if err != nil {
		t.Fatalf("loadState should self-heal a corrupt state.json, not error: %v", err)
	}
	if s == nil || len(s.Acked) != 0 || len(s.Snoozed) != 0 {
		t.Fatalf("expected empty state after quarantine, got %+v", s)
	}
	got, rerr := os.ReadFile(p + ".corrupt")
	if rerr != nil {
		t.Fatalf("corrupt state.json was not quarantined: %v", rerr)
	}
	if string(got) != string(corrupt) {
		t.Errorf("quarantined bytes differ:\n got: %s", got)
	}
	if _, serr := os.Stat(p); !os.IsNotExist(serr) {
		t.Errorf("corrupt file should have been renamed away from %s", p)
	}
}

// A future-schema state.json (valid JSON, higher version) is NOT
// quarantined -- it parses fine (unknown keys ignored), and the
// mutateState write-back ceiling is what refuses to rewrite it.
func TestLoadStateFutureSchemaNotQuarantined(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := statePath()
	if p == "" {
		t.Skip("state path unavailable in this environment")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema_version":999,"acked":{},"snoozed":{}}`)
	if err := os.WriteFile(p, future, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadState(); err != nil {
		t.Fatalf("loadState should read a future-version file: %v", err)
	}
	if _, serr := os.Stat(p + ".corrupt"); serr == nil {
		t.Error("a future-schema (valid JSON) file must not be quarantined")
	}
}
