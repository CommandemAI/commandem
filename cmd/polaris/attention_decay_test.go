package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

// attentionProject builds a project that rules.Bucket sorts into the
// attention bucket (an explicit error is the simplest such signal).
func attentionProject(name string) project.Project {
	return project.Project{Name: name, WorkingDir: "/tmp/" + name, Error: "boom"}
}

// F1 regression: persistAttentionDecay must NOT overwrite a corrupt
// state.json. It goes through mutateState, whose loadState errors on a
// parse failure and aborts the write -- so the corrupt bytes survive
// (the old direct-saveState path destroyed them).
func TestPersistAttentionDecayDoesNotOverwriteCorrupt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "state.json")
	corrupt := []byte("{ this is not json")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}

	err := persistAttentionDecay([]project.Project{attentionProject("x")}, time.Now())
	if err == nil {
		t.Fatal("persistAttentionDecay should error on a corrupt state.json, not write over it")
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(corrupt) {
		t.Errorf("corrupt state.json was overwritten:\n got: %s\nwant: %s", got, corrupt)
	}
}

// F1 regression (downgrade): a newer-schema state.json must not be
// rewritten (which would strip its fields). The ceiling lives in
// mutateState, which persistAttentionDecay now routes through.
func TestPersistAttentionDecayRefusesNewerSchema(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "state.json")
	future := `{"schema_version":99,"acked":{},"snoozed":{},"attention_timestamps":{}}`
	if err := os.WriteFile(p, []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := persistAttentionDecay([]project.Project{attentionProject("x")}, time.Now()); err == nil {
		t.Fatal("persistAttentionDecay should refuse a newer-schema state.json")
	}
	got, _ := os.ReadFile(p)
	if string(got) != future {
		t.Errorf("newer-schema file was rewritten despite refusal:\n got: %s", got)
	}
}

// The happy path still works: a clean state file records the attention
// timestamp through the guarded path.
func TestPersistAttentionDecayHappyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// No file yet -> loadState returns empty, persist records a timestamp.
	if err := persistAttentionDecay([]project.Project{attentionProject("x")}, time.Now()); err != nil {
		t.Fatalf("persistAttentionDecay on clean state: %v", err)
	}
	s, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.AttentionTimestamps["x"]; !ok {
		t.Error("expected an attention timestamp to be recorded for project x")
	}
}
