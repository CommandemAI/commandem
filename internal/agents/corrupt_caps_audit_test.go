package agents

import (
	"os"
	"testing"
)

func TestAuditCorruptQueuePreservesRestorableCaps(t *testing.T) {
	_, path, s := capFixture(t)
	r := cappedRun("r1", 1)
	r.SpentUSD = .4
	r.UnreportedTurns = 1
	if err := s.PutRun(r); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{ damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(&State{Project: "other", Phase: Planned}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.Set(&State{Project: "other", Phase: Planned}); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate the owner recovering the surviving original run bytes without
	// additive budget fields; the independently persisted sidecar must restore them.
	restored := cappedRun("r1", 0)
	if err := s.PutRun(restored); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.GetRun("r1")
	if got == nil || got.MaxBudgetUSD != 1 || got.SpentUSD != .4 || got.UnreportedTurns != 1 {
		t.Fatalf("recovery lost cap or spend guard: %+v", got)
	}
	q, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(q) != "{ damaged" {
		t.Error("queue self-heal no longer preserves corrupt bytes")
	}
}
