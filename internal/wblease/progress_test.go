package wblease

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateProgressPreservesRetakenLease(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	original := fixture("codex-1", "same-member")
	current := original
	current.TakenAt, current.UpdatedAt = "2026-11-26T18:30:00Z", "2026-11-26T18:30:00Z"
	current.Blocked = "new acquisition"
	if err := store.Write("fixture", current); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "fixture", "codex-1.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clear := ""
	patch := Progress{Blocked: &clear, Touch: true}
	at := time.Date(2026, 11, 26, 19, 0, 0, 0, time.UTC)
	if err := store.UpdateProgress("fixture", original, patch, at); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatalf("old acquisition modified retaken lease: %s %v", after, err)
	}
	if err := store.UpdateProgress("fixture", current, patch, at); err != nil {
		t.Fatal(err)
	}
	got, err := store.Read("fixture", current.BaseProject, current.Slot)
	if err != nil || got == nil || got.Blocked != "" || got.Owner != current.Owner || got.TakenAt != current.TakenAt ||
		got.UpdatedAt != at.Format(time.RFC3339Nano) {
		t.Fatalf("exact acquisition update = %+v, %v", got, err)
	}
	late := "late old progress"
	if err := store.UpdateProgress("fixture", current, Progress{Task: &late}, at.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if after, err := store.Read("fixture", current.BaseProject, current.Slot); err != nil || after == nil || *after != *got {
		t.Fatalf("late progress overrode a newer update: %+v, %v", after, err)
	}

}
