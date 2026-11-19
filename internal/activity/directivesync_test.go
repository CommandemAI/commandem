package activity

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// TestDirectiveSyncEventsReadsAppliedLog pins the "auto" mode's informational
// activity event: when the directive_sync preference is "auto", an applied
// directive change is logged to directive_sync.jsonl (never a notification)
// and must show up in the activity feed, folded in by Gather like every
// other append-only source (commits/runs/checks/deploys).
func TestDirectiveSyncEventsReadsAppliedLog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := support.Path("directive_sync.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"ts":"2026-10-13T12:00:00Z","outcome":"auto_applied","projects":["Commandem","Pathem"],"content_hash":"abc123"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	events := directiveSyncEvents()
	if len(events) != 1 {
		t.Fatalf("directiveSyncEvents() = %d events, want 1", len(events))
	}
	e := events[0]
	if e.Kind != KindDirectiveSync {
		t.Errorf("Kind = %q, want %q", e.Kind, KindDirectiveSync)
	}
	if e.OK == nil || !*e.OK {
		t.Error("OK should be true for an applied sync")
	}
}

// TestDirectiveSyncEventsAbsentFileIsEmpty: no file yet (directive_sync
// pref never fired, or is "ask"/"off") must be a clean empty result, not an
// error -- the same best-effort contract deployEvents already follows.
func TestDirectiveSyncEventsAbsentFileIsEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if events := directiveSyncEvents(); len(events) != 0 {
		t.Fatalf("directiveSyncEvents() = %d events, want 0", len(events))
	}
}
