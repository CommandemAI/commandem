package announce

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStageNamedPinnedWithReadOnlyNameRegistry(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := namedFixture(t)
	expected := bindFixture(t, "planner")
	if err := os.MkdirAll(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "announce_names.json.lck")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	other := expected
	other.Name = "other"
	if _, err := SetName(other); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("register must still require a writable lock: %v", err)
	}
	other = expected
	other.PreferenceKey = "Fixture\x01tab:other"
	other.LaneKey = other.PreferenceKey
	if _, err := RebindName(other); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("rebind must still require a writable lock: %v", err)
	}
	r := Record{ID: "pinned-read-only", Message: "fixture"}
	if _, err := StageNamedPinned(other, r, namedNow()); err == nil {
		t.Fatal("read-only fallback accepted a stale binding")
	}
	got, err := StageNamedPinned(expected, r, namedNow())
	if err != nil || got.PreferenceKey != expected.PreferenceKey {
		t.Fatalf("read-only registry must still allow exact staging: %+v, %v", got, err)
	}
}

func TestStageNamedPinnedRejectsReboundRawKey(t *testing.T) {
	namedFixture(t)
	expected := bindFixture(t, "planner")
	current := expected
	current.PreferenceKey = "Fixture\x01secondary\x01tab:work"
	current.LaneKey = current.PreferenceKey
	if _, err := RebindName(current); err != nil {
		t.Fatal(err)
	}
	r := Record{ID: "pinned-fixture", Project: "Fixture", To: "@planner", Message: "fixture"}
	if _, err := StageNamedPinned(expected, r, namedNow()); err == nil {
		t.Error("stale binding was allowed to stage to a different tab")
	}
	rows, err := ListNamed()
	if err != nil || len(rows) != 0 {
		t.Fatalf("pinned refusal changed mailbox: count=%d err=%v", len(rows), err)
	}

	r.IdempotencyKey = "pin-fixture"
	first, err := StageNamedPinned(current, r, namedNow())
	if err != nil || first.PreferenceKey != current.PreferenceKey {
		t.Fatalf("exact raw binding was refused: %v", err)
	}
	r.ID = "pinned-retry"
	second, err := StageNamedPinned(current, r, namedNow())
	if err != nil || second.ID != first.ID {
		t.Fatalf("pinned retry was not deduplicated: %v", err)
	}
	legacy, err := StageNamed("planner", Record{ID: "legacy-fixture", Message: "fixture"}, namedNow())
	if err != nil || legacy.PreferenceKey != current.PreferenceKey {
		t.Fatalf("legacy name staging changed: %v", err)
	}
}

func TestStageNamedPinnedRequiresNameLock(t *testing.T) {
	dir := namedFixture(t)
	expected := bindFixture(t, "planner")
	oldBudget := namedLockRetryBudget
	namedLockRetryBudget = time.Nanosecond
	t.Cleanup(func() { namedLockRetryBudget = oldBudget })

	release, err := namedLock(filepath.Join(dir, "announce_names.json.lck"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	r := Record{ID: "pinned-busy", Message: "fixture"}
	if _, err := StageNamedPinned(expected, r, namedNow()); err == nil {
		t.Error("pinned staging succeeded without the registry lock")
	}
	rows, err := ListNamed()
	if err != nil || len(rows) != 0 {
		t.Fatalf("busy registry changed mailbox: count=%d err=%v", len(rows), err)
	}
}
