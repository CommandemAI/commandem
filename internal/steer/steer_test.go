package steer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func isolate(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_HOME", d)
}

func TestWriteDrainOrderAndScope(t *testing.T) {
	isolate(t)
	now := time.Now().UTC()
	for i, m := range []string{"first", "second"} {
		if err := Write(Record{ID: "a" + string(rune('0'+i)), Project: "projA",
			Message: m, CreatedAt: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(Record{ID: "b1", Project: "projB", Message: "other"}); err != nil {
		t.Fatal(err)
	}
	got := Drain("projA", "", now.Add(2*time.Second))
	if len(got) != 2 || got[0].Message != "first" || got[1].Message != "second" {
		t.Fatalf("Drain = %+v, want [first second] oldest-first", got)
	}
	// Drained notes are gone; projB's note is untouched.
	if again := Drain("projA", "", now); len(again) != 0 {
		t.Errorf("second drain returned %d notes, want 0 (first consumer wins)", len(again))
	}
	if left := Drain("projB", "", now); len(left) != 1 || left[0].Message != "other" {
		t.Errorf("projB note lost or wrong: %+v", left)
	}
}

func TestDrainExpiresPastTTLWithoutDelivering(t *testing.T) {
	isolate(t)
	old := time.Now().UTC().Add(-TTL - time.Minute)
	if err := Write(Record{ID: "stale", Project: "p", Message: "late", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if got := Drain("p", "", time.Now().UTC()); len(got) != 0 {
		t.Fatalf("expired note delivered: %+v", got)
	}
	// And it was removed, not left to rot.
	if l, _ := List(); len(l) != 0 {
		t.Errorf("expired note still on disk: %+v", l)
	}
}

func TestListQuarantinesCorrupt(t *testing.T) {
	isolate(t)
	if err := Write(Record{ID: "ok", Project: "p", Message: "fine"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Dir(), "bad.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := List()
	if err != nil || len(l) != 1 || l[0].ID != "ok" {
		t.Fatalf("List = %+v, %v; want just the good record", l, err)
	}
	if _, err := os.Stat(filepath.Join(Dir(), "bad.json")); !os.IsNotExist(err) {
		t.Error("corrupt file not quarantined aside")
	}
}

// Phase 381.5: a note scoped to a RUN is delivered only to that run's drain;
// other runs of the SAME project leave it untouched. Project-wide notes stay
// first-consumer-wins (the v1 contract).
func TestDrainRunScoped(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	mustWrite := func(r Record) {
		t.Helper()
		if err := Write(r); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(Record{ID: "wide", Project: "p", Message: "for anyone", CreatedAt: now})
	mustWrite(Record{ID: "mine", Project: "p", Message: "for run-1 only", RunID: "run-1", CreatedAt: now})
	mustWrite(Record{ID: "theirs", Project: "p", Message: "for run-2 only", RunID: "run-2", CreatedAt: now})

	// run-1 drains the project-wide note + its own scoped note, NOT run-2's.
	got := Drain("p", "run-1", now)
	if len(got) != 2 {
		t.Fatalf("run-1 drained %d, want 2: %+v", len(got), got)
	}
	for _, r := range got {
		if r.RunID == "run-2" {
			t.Fatalf("run-1 drained run-2's note: %+v", r)
		}
	}
	// run-2's note is still there for run-2.
	got2 := Drain("p", "run-2", now)
	if len(got2) != 1 || got2[0].ID != "theirs" {
		t.Fatalf("run-2 drained %+v, want exactly its own note", got2)
	}
	// A drain with NO run id (bare/legacy) never receives run-scoped notes.
	mustWrite(Record{ID: "scoped2", Project: "p", Message: "scoped", RunID: "run-9", CreatedAt: now})
	if got := Drain("p", "", now); len(got) != 0 {
		t.Fatalf("unscoped drain received a run-scoped note: %+v", got)
	}
}
