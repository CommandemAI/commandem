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
