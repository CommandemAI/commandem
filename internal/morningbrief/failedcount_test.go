package morningbrief

import (
	"testing"
	"time"
)

// The Bridge "Failed, last 24h" tile and the brief once disagreed on the same
// state (tile 0, brief "1 failed"): they counted different sources over
// different windows. The brief's count is now the one source; the tile renders
// FailedCount / FailedByProject / FailedWindowHours from it.
func TestFailedCountIsOneNumberOverOneWindow(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	in := Input{Now: now, Runs: []Run{
		{Project: "Pathem", Task: "ok", Phase: "done", EndedAt: now.Add(-2 * time.Hour)},
		{Project: "Pathem", Task: "broke", Phase: "failed", Reason: "budget", EndedAt: now.Add(-20 * time.Hour)}, // past 18h, inside 24h
		{Project: "Commandem", Task: "stopped", Phase: "killed", EndedAt: now.Add(-3 * time.Hour)},
		{Project: "Commandem", Task: "ancient", Phase: "failed", EndedAt: now.Add(-25 * time.Hour)}, // outside 24h
	}}
	b := Build(in)
	if b.FailedCount != 2 {
		t.Fatalf("FailedCount = %d, want 2 (failed 20h ago + killed 3h ago, not the 25h one)", b.FailedCount)
	}
	if b.FailedWindowHours != 24 {
		t.Fatalf("FailedWindowHours = %d, want 24", b.FailedWindowHours)
	}
	sum := 0
	for _, n := range b.FailedByProject {
		sum += n
	}
	if sum != b.FailedCount || b.FailedByProject["Pathem"] != 1 || b.FailedByProject["Commandem"] != 1 {
		t.Fatalf("FailedByProject = %v, want one each and summing to FailedCount %d", b.FailedByProject, b.FailedCount)
	}
}

// The list under the tile is the same set as the count: with more failures
// than the 5-item display cap, the old capped list disagreed with the count.
func TestFailedRunsListMatchesTheCountAndCarriesRunIDs(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	in := Input{Now: now}
	for i := 0; i < 7; i++ {
		phase := "failed"
		if i == 3 {
			phase = "killed"
		}
		in.Runs = append(in.Runs, Run{RunID: "run-" + string(rune('a'+i)), Project: "P", Task: "task",
			Phase: phase, Reason: "budget", EndedAt: now.Add(-time.Duration(i+1) * time.Hour)})
	}
	in.Runs = append(in.Runs, Run{RunID: "run-old", Project: "P", Task: "old", Phase: "failed", EndedAt: now.Add(-30 * time.Hour)})
	b := Build(in)
	if len(b.Failed) == b.FailedCount {
		t.Fatalf("fixture invalid: the capped display list (%d) should differ from the count (%d)", len(b.Failed), b.FailedCount)
	}
	if len(b.FailedRuns) != b.FailedCount || b.FailedCount != 7 {
		t.Fatalf("failed_runs has %d entries, failed_count %d; want both 7", len(b.FailedRuns), b.FailedCount)
	}
	if b.FailedRuns[0].RunID != "run-a" || b.FailedRuns[3].Kind != "killed" || b.FailedRuns[0].EndedAt == "" || b.FailedRuns[0].Label != "task" {
		t.Fatalf("entries wrong or unordered: %+v", b.FailedRuns)
	}
}

// A failed run carries its branch only when it had one, so the Bridge can
// offer Diff exactly then.
func TestFailedRunsCarryTheirBranchOnlyWhenIsolated(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	b := Build(Input{Now: now, Runs: []Run{
		{RunID: "with", Project: "P", Task: "a", Phase: "failed", Branch: "agent/x", EndedAt: now.Add(-1 * time.Hour)},
		{RunID: "without", Project: "P", Task: "b", Phase: "failed", EndedAt: now.Add(-2 * time.Hour)},
	}})
	if len(b.FailedRuns) != 2 || b.FailedRuns[0].Branch != "agent/x" || b.FailedRuns[1].Branch != "" {
		t.Fatalf("branches wrong: %+v", b.FailedRuns)
	}
}
