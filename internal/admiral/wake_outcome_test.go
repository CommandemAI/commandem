package admiral

import (
	"testing"
	"time"
)

// Raise the grade, roadmap 1305.12: each Lookout wake can be marked acted on
// or dismissed (by whom, when), so the false-positive rate is computed, not
// proxied.
func TestWakeOutcomeRecordsAndComputesFalsePositiveRate(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, o := range []WakeOutcome{
		{Seq: 1, Outcome: OutcomeActed, By: "lane-a"},
		{Seq: 2, Outcome: OutcomeDismissed, By: "lane-a"},
		{Seq: 3, Outcome: OutcomeDismissed, By: "owner"},
		{Seq: 3, Outcome: OutcomeActed, By: "owner"}, // latest per wake wins
	} {
		if err := RecordWakeOutcome(dir, o, 5, now); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ReadWakeOutcomes(dir)
	if err != nil || len(got) != 4 {
		t.Fatalf("read %d outcomes, err %v", len(got), err)
	}
	if got[0].At.IsZero() || got[0].V != 1 {
		t.Fatalf("outcome not stamped: %+v", got[0])
	}
	dismissed, resolved := FalsePositiveRate(got)
	if dismissed != 1 || resolved != 3 {
		t.Fatalf("false positives %d of %d, want 1 of 3", dismissed, resolved)
	}
	// Controls: an unknown outcome and a wake that does not exist yet refuse.
	if err := RecordWakeOutcome(dir, WakeOutcome{Seq: 1, Outcome: "maybe"}, 5, now); err == nil {
		t.Fatal("unknown outcome accepted")
	}
	if err := RecordWakeOutcome(dir, WakeOutcome{Seq: 6, Outcome: OutcomeActed}, 5, now); err == nil {
		t.Fatal("future wake accepted")
	}
	if err := RecordWakeOutcome(dir, WakeOutcome{Seq: 0, Outcome: OutcomeActed}, 5, now); err == nil {
		t.Fatal("seq 0 accepted")
	}
}
