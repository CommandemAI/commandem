package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Receipts with no tokens or cost are unknown, never zero; a run with no
// Mission lands in the "Not tied to a Mission" row (empty ref); sums use only
// the runs that reported.
func TestBuildTokenReceiptsKeepsUnknownUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	add := func(r agents.Receipt) {
		t.Helper()
		if err := agents.AppendReceipt(r); err != nil {
			t.Fatal(err)
		}
	}
	add(agents.Receipt{Project: "P", Task: "old", FinishedAt: now.Add(-40 * 24 * time.Hour), InTokens: 999, OutTokens: 1})
	add(agents.Receipt{Project: "P", Task: "a", RunID: "r1", MissionRef: "P@m-aaaaaaaa", InTokens: 1000, OutTokens: 200, CostUSD: 0.5, Turns: 3, DurationS: 60, FinishedAt: now.Add(-2 * time.Hour)})
	add(agents.Receipt{Project: "P", Task: "b", RunID: "r2", MissionRef: "P@m-aaaaaaaa", FinishedAt: now.Add(-time.Hour)}) // reported nothing
	add(agents.Receipt{Project: "Q", Task: "c", RunID: "r3", Turns: 2, FinishedAt: now.Add(-30 * time.Minute)})            // no Mission, no tokens

	rep := buildTokenReceipts(now.Add(-7*24*time.Hour), "7d", "")
	if rep.InWindow != 3 || rep.Retained != 4 {
		t.Fatalf("in window %d retained %d, want 3 and 4", rep.InWindow, rep.Retained)
	}
	var tied, untied *tokenReceiptMission
	for i := range rep.ByMission {
		if rep.ByMission[i].MissionRef == "" {
			untied = &rep.ByMission[i]
		} else {
			tied = &rep.ByMission[i]
		}
	}
	if tied == nil || untied == nil {
		t.Fatalf("by_mission = %+v, want a Mission row and a Not-tied row", rep.ByMission)
	}
	if tied.Runs != 2 || tied.Tokens == nil || *tied.Tokens != 1200 || tied.RunsWithoutTokens != 1 || tied.RunsWithoutCost != 1 {
		t.Errorf("tied = %+v, want 2 runs, 1200 tokens from the one that reported, 1 unknown each", tied)
	}
	if untied.Tokens != nil || untied.CostUSD != nil || untied.Turns == nil || *untied.Turns != 2 {
		t.Errorf("untied = %+v: tokens and cost must be null (unknown), turns 2", untied)
	}
	for _, r := range rep.ByRun {
		if r.RunID == "r2" && (r.Tokens != nil || r.CostUSD != nil) {
			t.Errorf("run r2 reported nothing; got tokens %v cost %v", r.Tokens, r.CostUSD)
		}
	}
}

func TestReceiptRunsAreBoundedAndLabelsClipped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	long := ""
	for i := 0; i < 400; i++ {
		long += "word "
	}
	now := time.Now().UTC()
	for i := 0; i < receiptRunsListed+30; i++ {
		if err := agents.AppendReceipt(agents.Receipt{Project: "P", Task: long, InTokens: 10, FinishedAt: now.Add(-time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	rep := buildTokenReceipts(time.Time{}, "", "")
	if rep.InWindow != receiptRunsListed+30 || len(rep.ByRun) != receiptRunsListed || rep.RunsListed != receiptRunsListed {
		t.Errorf("in_window %d listed %d, want %d and %d", rep.InWindow, len(rep.ByRun), receiptRunsListed+30, receiptRunsListed)
	}
	if got := len([]rune(rep.ByRun[0].Task)); got > receiptTaskRunes {
		t.Errorf("task label is %d runes, want at most %d", got, receiptTaskRunes)
	}
	if rep.ByMission[0].Runs != receiptRunsListed+30 {
		t.Errorf("by_mission must cover every run in the window, got %d", rep.ByMission[0].Runs)
	}
}

func TestBuildTokenReceiptsScopesToAProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	for _, p := range []string{"P", "Q", "Q"} {
		if err := agents.AppendReceipt(agents.Receipt{Project: p, Task: "t", InTokens: 5, FinishedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	rep := buildTokenReceipts(time.Time{}, "", "Q")
	if rep.InWindow != 2 || len(rep.ByProject) != 1 || rep.ByProject[0].Project != "Q" {
		t.Errorf("scoped receipts = %d in window, projects %+v, want only Q's 2", rep.InWindow, rep.ByProject)
	}
}
