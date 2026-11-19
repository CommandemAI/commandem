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
		roadmaps: func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) {
			pause()
			return []roadmap.MissionCard{
				{Project: "z", Index: 3, Title: "third"},
				{Project: "a", Index: 2, Title: "second"},
				{Project: "a", Index: 1, Title: "first"},
			}, []roadmap.CampaignCard{
				{Project: "z", Index: 2}, {Project: "a", Index: 1},
			}, nil
		},
		committed: func() ([]weekCommitment, error) {
			pause()
			return []weekCommitment{
				{Project: "z", Mission: 3}, {Project: "a", Mission: 1},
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
		resources: func(context.Context) ([]planResourceCapacity, error) {
			pause()
			return []planResourceCapacity{{ID: "local:host", State: "available"}}, nil
		},
	}
	started := time.Now()
	got := gatherPlan(context.Background(), now, collectors)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.SchemaVersion != 1 || got.Week != "2026-W39" || len(got.SourceMS) != 5 {
		t.Fatalf("identity/timings = schema %d week %q %#v", got.SchemaVersion, got.Week, got.SourceMS)
	}
	if got.Missions[0].Title != "first" || got.Missions[1].Title != "second" || got.Missions[2].Project != "z" {
		t.Fatalf("mission order = %#v", got.Missions)
	}
	if got.Campaigns[0].Project != "a" || got.Committed[0].Project != "a" {
		t.Fatalf("joined order = milestones %#v, committed %#v", got.Campaigns, got.Committed)
	}
}

func TestGatherPlanKeepsPartialDataAndNamesSourceErrors(t *testing.T) {
	boom := errors.New("corrupt Week state")
	collectors := planCollectors{
		roadmaps: func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) {
			return []roadmap.MissionCard{{Project: "kept", Index: 1}}, nil, nil
		},
		committed: func() ([]weekCommitment, error) { return nil, boom },
		inbox:     func(context.Context, time.Time) ([]inboxItem, error) { return nil, nil },
		usage:     func(time.Time) (fleetUsageReport, error) { return fleetUsageReport{}, nil },
		resources: func(context.Context) ([]planResourceCapacity, error) {
			return []planResourceCapacity{{ID: "human:availability", State: "unknown"}}, nil
		},
	}
	got := gatherPlan(context.Background(), time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC), collectors)
	if len(got.Missions) != 1 || got.SourceErrors["committed"] != boom.Error() {
		t.Fatalf("partial snapshot = %#v", got)
	}
	if got.Committed == nil || got.NeedsYou == nil || got.Campaigns == nil || got.Resources == nil {
		t.Fatalf("empty collections must encode as arrays: %#v", got)
	}
}
