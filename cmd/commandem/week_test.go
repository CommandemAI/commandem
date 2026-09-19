package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestGatherWeekRunsSourcesConcurrentlyAndSortsStable(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	pause := func() { time.Sleep(40 * time.Millisecond) }
	c := weekCollectors{
		inbox: func(context.Context, time.Time) []inboxItem { pause(); return []inboxItem{{Project: "z"}} },
		roadmap: func() []roadmap.Card {
			pause()
			return []roadmap.Card{
				{Project: "z", Index: 3, Status: "next"},
				{Project: "b", Index: 2, Status: "now"},
				{Project: "a", Index: 4, Status: "now"},
			}
		},
		reminders: func(time.Time) []Reminder { pause(); return nil },
		usage:     func(time.Time) fleetUsageReport { pause(); return fleetUsageReport{SchemaVersion: 1} },
		digest:    func() json.RawMessage { pause(); return json.RawMessage(`{"period":"7d"}`) },
		receipts: func() []weekReceipt {
			pause()
			return []weekReceipt{
				{Project: "old", FinishedAt: now.Add(-time.Hour)},
				{Project: "new", FinishedAt: now},
			}
		},
		committed: func() ([]weekCommitment, error) { pause(); return nil, nil },
	}
	started := time.Now()
	got := gatherWeek(context.Background(), now, c)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.Week != "2026-W38" || got.SchemaVersion != 1 {
		t.Fatalf("identity = %s schema %d", got.Week, got.SchemaVersion)
	}
	if len(got.SourceMS) != 7 {
		t.Fatalf("source timings = %#v", got.SourceMS)
	}
	if got.Candidates[0].Project != "a" || got.Candidates[1].Project != "b" || got.Candidates[2].Status != "next" {
		t.Fatalf("candidate order = %#v", got.Candidates)
	}
	if got.Finished[0].Project != "new" {
		t.Fatalf("finished order = %#v", got.Finished)
	}
	if got.Reminders == nil {
		t.Fatal("empty reminders must encode as []")
	}
}

func TestGatherWeekSurfacesCommitmentLoadError(t *testing.T) {
	c := weekCollectors{
		inbox:     func(context.Context, time.Time) []inboxItem { return nil },
		roadmap:   func() []roadmap.Card { return nil },
		reminders: func(time.Time) []Reminder { return nil },
		usage:     func(time.Time) fleetUsageReport { return fleetUsageReport{} },
		digest:    func() json.RawMessage { return nil },
		receipts:  func() []weekReceipt { return nil },
		committed: func() ([]weekCommitment, error) { return nil, errors.New("corrupt Week state") },
	}
	got := gatherWeek(context.Background(), time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC), c)
	if got.SourceErrors["committed"] != "corrupt Week state" || got.Committed == nil {
		t.Fatalf("snapshot did not expose source failure: %#v", got)
	}
}

func TestWeekCommitmentStateRoundTripAndRemove(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	week := "2026-W38"
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	item := weekCommitment{Ref: "Commandem#505", Project: "Commandem", Phase: 505, Title: "Power worker", CommittedAt: now}
	if err := mutateWeekCommitment(week, item, false); err != nil {
		t.Fatal(err)
	}
	// Re-committing is an idempotent replacement rather than a duplicate.
	if err := mutateWeekCommitment(week, item, false); err != nil {
		t.Fatal(err)
	}
	state, err := loadWeekState(week)
	if err != nil || len(state.Committed) != 1 || state.Committed[0].Ref != item.Ref {
		t.Fatalf("state = %#v, err = %v", state, err)
	}
	if info, err := os.Stat(weekStatePath(week)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode = %v, err = %v", info, err)
	}
	if err := mutateWeekCommitment(week, item, true); err != nil {
		t.Fatal(err)
	}
	state, _ = loadWeekState(week)
	if len(state.Committed) != 0 {
		t.Fatalf("commitments after remove = %#v", state.Committed)
	}
	if err := mutateWeekCommitment(week, item, true); err == nil {
		t.Fatal("removing an absent commitment should explain the stale action")
	}
}

func TestWeekReceiptCompletedRequiresCompletionAndNoFailedGrade(t *testing.T) {
	for _, tc := range []struct {
		receipt agents.Receipt
		want    bool
	}{
		{agents.Receipt{Reason: "completed"}, true},
		{agents.Receipt{Reason: "verified", Graded: "pass"}, true},
		{agents.Receipt{Reason: "sentinel", Graded: "fail"}, false},
		{agents.Receipt{Reason: "blocked"}, false},
		{agents.Receipt{Reason: "error"}, false},
	} {
		if got := weekReceiptCompleted(tc.receipt); got != tc.want {
			t.Fatalf("weekReceiptCompleted(%#v) = %v, want %v", tc.receipt, got, tc.want)
		}
	}
}
