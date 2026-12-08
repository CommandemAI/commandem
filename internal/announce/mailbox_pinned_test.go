package announce

import (
	"path/filepath"
	"testing"
	"time"
)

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
