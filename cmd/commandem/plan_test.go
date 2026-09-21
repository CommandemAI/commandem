package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestGatherPlanRunsSourcesConcurrentlyAndSortsStable(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	pause := func() { time.Sleep(40 * time.Millisecond) }
	collectors := planCollectors{
		roadmaps: func() ([]roadmap.Card, []roadmap.MilestoneCard, error) {
			pause()
			return []roadmap.Card{
				{Project: "z", Index: 3, Title: "third"},
				{Project: "a", Index: 2, Title: "second"},
				{Project: "a", Index: 1, Title: "first"},
			}, []roadmap.MilestoneCard{
				{Project: "z", Index: 2}, {Project: "a", Index: 1},
			}, nil
		},
		committed: func() ([]weekCommitment, error) {
			pause()
			return []weekCommitment{
				{Project: "z", Phase: 3}, {Project: "a", Phase: 1},
			}, nil
		},
		inbox: func(context.Context, time.Time) ([]inboxItem, error) {
			pause()
			return []inboxItem{{Project: "a"}}, nil
		},
		usage: func(time.Time) (fleetUsageReport, error) {
			pause()
			return fleetUsageReport{SchemaVersion: 1}, nil
		},
	}
	started := time.Now()
	got := gatherPlan(context.Background(), now, collectors)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.SchemaVersion != 1 || got.Week != "2026-W39" || len(got.SourceMS) != 4 {
		t.Fatalf("identity/timings = schema %d week %q %#v", got.SchemaVersion, got.Week, got.SourceMS)
	}
	if got.Phases[0].Title != "first" || got.Phases[1].Title != "second" || got.Phases[2].Project != "z" {
		t.Fatalf("phase order = %#v", got.Phases)
	}
	if got.Milestones[0].Project != "a" || got.Committed[0].Project != "a" {
		t.Fatalf("joined order = milestones %#v, committed %#v", got.Milestones, got.Committed)
	}
}

func TestGatherPlanKeepsPartialDataAndNamesSourceErrors(t *testing.T) {
	boom := errors.New("corrupt Week state")
	collectors := planCollectors{
		roadmaps: func() ([]roadmap.Card, []roadmap.MilestoneCard, error) {
			return []roadmap.Card{{Project: "kept", Index: 1}}, nil, nil
		},
		committed: func() ([]weekCommitment, error) { return nil, boom },
		inbox:     func(context.Context, time.Time) ([]inboxItem, error) { return nil, nil },
		usage:     func(time.Time) (fleetUsageReport, error) { return fleetUsageReport{}, nil },
	}
	got := gatherPlan(context.Background(), time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC), collectors)
	if len(got.Phases) != 1 || got.SourceErrors["committed"] != boom.Error() {
		t.Fatalf("partial snapshot = %#v", got)
	}
	if got.Committed == nil || got.NeedsYou == nil || got.Milestones == nil {
		t.Fatalf("empty collections must encode as arrays: %#v", got)
	}
}
