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
	got := Drain("projA", now.Add(2*time.Second))
	if len(got) != 2 || got[0].Message != "first" || got[1].Message != "second" {
		t.Fatalf("Drain = %+v, want [first second] oldest-first", got)
	}
	// Drained notes are gone; projB's note is untouched.
	if again := Drain("projA", now); len(again) != 0 {
		t.Errorf("second drain returned %d notes, want 0 (first consumer wins)", len(again))
	}
	if left := Drain("projB", now); len(left) != 1 || left[0].Message != "other" {
		t.Errorf("projB note lost or wrong: %+v", left)
	}
}

func TestDrainExpiresPastTTLWithoutDelivering(t *testing.T) {
	isolate(t)
	old := time.Now().UTC().Add(-TTL - time.Minute)
	if err := Write(Record{ID: "stale", Project: "p", Message: "late", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if got := Drain("p", time.Now().UTC()); len(got) != 0 {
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
