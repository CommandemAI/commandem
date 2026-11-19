package main

import (
	"context"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestBuildActiveNowJoinsRunsToMissionsOneRowEach(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	cards := []roadmap.MissionCard{
		{Project: "A", ID: "m-00000001", Index: 1, Title: "Ship A"},
		{Project: "A", ID: "m-00000002", Index: 2, Title: "Ship B"},
		{Project: "B", ID: "m-00000003", Index: 1, Title: "Ship C"},
		{Project: "B", ID: "m-00000004", Index: 2, Title: "Idle"},
		{Project: "B", ID: "m-00000005", Index: 3, Title: "Old failure"},
	}
	runs := []*agents.AgentRun{
		{RunID: "r1", Project: "A", MissionRef: "A@m-00000001", Phase: agents.Executing, Agent: "codex", StartedAt: now.Add(-5 * time.Minute)},
		{RunID: "r2", Project: "A", MissionRef: "A@m-00000001", Phase: agents.AwaitingApproval, Agent: "claude", StartedAt: now.Add(-9 * time.Minute)},
		{RunID: "r3", Project: "A", MissionRef: "A#2", Phase: agents.Queued, EnqueuedAt: now.Add(-2 * time.Minute)},
		{RunID: "r4", Project: "B", MissionRef: "B@m-00000003", Phase: agents.Failed, VerifyFailed: true, EndedAt: now.Add(-1 * time.Hour)},
		{RunID: "r5", Project: "B", MissionRef: "B@m-00000005", Phase: agents.Failed, VerifyFailed: true, EndedAt: now.Add(-72 * time.Hour)},
		{RunID: "r6", Project: "B", MissionRef: "", Phase: agents.Executing, StartedAt: now},
		{RunID: "r7", Project: "B", MissionRef: "B@m-00000004", Phase: agents.Done, EndedAt: now.Add(-time.Hour)},
	}
	got := buildActiveNow(runs, cards, now)
	if len(got) != 3 {
		t.Fatalf("want 3 rows (one per in-flight Mission), got %#v", got)
	}
	// Order: approval waiting, running, queued, failed. Here: A#1 approval, A#2 queued, B#3 failed.
	if got[0].MissionID != "m-00000001" || got[0].State != "awaiting_approval" || got[0].RunID != "r2" || got[0].Action != "approve" {
		t.Fatalf("row0 = %#v", got[0])
	}
	if got[0].Title != "Ship A" || got[0].Project != "A" || got[0].Agent != "claude" || got[0].SinceSeconds != 540 {
		t.Fatalf("row0 fields = %#v", got[0])
	}
	if got[1].MissionID != "m-00000002" || got[1].State != "queued" || got[1].Action != "watch" {
		t.Fatalf("row1 = %#v", got[1])
	}
	if got[2].MissionID != "m-00000003" || got[2].State != "failed_check" || got[2].Action != "debrief" || got[2].RunID != "r4" {
		t.Fatalf("row2 = %#v", got[2])
	}
}

func TestBuildActiveNowEmptyIsNonNilAndLastRunFromReceipts(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	if got := buildActiveNow(nil, nil, now); got == nil || len(got) != 0 {
		t.Fatalf("empty must be a non-nil empty slice, got %#v", got)
	}
	rs := []agents.Receipt{
		{MissionRef: "A@m-00000001", FinishedAt: now.Add(-time.Hour)},
		{MissionRef: "A@m-00000001", FinishedAt: now.Add(-time.Minute)},
		{MissionRef: "", FinishedAt: now},
	}
	cards := []roadmap.MissionCard{{Project: "A", ID: "m-00000001", Index: 1}}
	last := buildMissionLastRun(nil, rs, cards)
	if last["A@m-00000001"] != now.Add(-time.Minute).UTC().Format(time.RFC3339) || len(last) != 1 {
		t.Fatalf("last run = %#v", last)
	}
}

func TestGatherPlanCarriesActiveNowAndLastRun(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	c := planCollectors{
		roadmaps: func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) {
			return []roadmap.MissionCard{{Project: "A", ID: "m-00000001", Index: 1, Title: "t"}}, nil, nil
		},
		committed: func() ([]weekCommitment, error) { return nil, nil },
		inbox:     func(context.Context, time.Time) ([]inboxItem, error) { return nil, nil },
		usage:     func(time.Time) (fleetUsageReport, error) { return fleetUsageReport{}, nil },
		resources: func(context.Context) ([]planResourceCapacity, error) { return nil, nil },
		activity: func(cards []roadmap.MissionCard, at time.Time) ([]planActiveWork, map[string]string, error) {
			return buildActiveNow([]*agents.AgentRun{{RunID: "r", MissionRef: "A@m-00000001", Phase: agents.Queued, EnqueuedAt: at}}, cards, at),
				map[string]string{"A@m-00000001": "2026-11-10T12:00:00Z"}, nil
		},
	}
	got := gatherPlan(context.Background(), now, c)
	if len(got.ActiveNow) != 1 || got.ActiveNow[0].RunID != "r" || got.MissionLastRun["A@m-00000001"] == "" {
		t.Fatalf("plan lost the activity join: %#v %#v", got.ActiveNow, got.MissionLastRun)
	}
}
