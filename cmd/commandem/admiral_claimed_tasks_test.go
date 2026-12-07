package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// A manual board records a claim only as the member's task_ref; there are no
// planned tasks. That task is held, so an idle wake must not offer it.
func TestClaimedRoadmapTasksReadsLiveMemberTaskRef(t *testing.T) {
	left := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	board := &squadron.Squadron{Members: []squadron.Member{
		{ID: "live", TaskRef: "t-aaaaaaa1", Status: squadron.StatusRunning},
		{ID: "blocked", TaskRef: "t-aaaaaaa2", Status: squadron.StatusBlocked},
		{ID: "done", TaskRef: "t-aaaaaaa3", Status: squadron.StatusDone},
		{ID: "stopped", TaskRef: "t-aaaaaaa4", Status: squadron.StatusStopped},
		{ID: "left", TaskRef: "t-aaaaaaa5", Status: squadron.StatusRunning, LeftAt: &left},
		{ID: "no-task", Status: squadron.StatusRunning},
	}}
	got := claimedRoadmapTasksFrom([]*squadron.Squadron{board})
	for _, id := range []string{"t-aaaaaaa1", "t-aaaaaaa2"} {
		if !got[id] {
			t.Errorf("live member's task %s not counted as claimed: %v", id, got)
		}
	}
	for _, id := range []string{"t-aaaaaaa3", "t-aaaaaaa4", "t-aaaaaaa5"} {
		if got[id] {
			t.Errorf("finished or departed member's task %s still counted as claimed", id)
		}
	}
	if len(got) != 2 {
		t.Errorf("claimed = %v, want exactly the two live members' tasks", got)
	}
}

func TestClaimedRoadmapTasksKeepsBoardClaimsAndSkipsClosedBoards(t *testing.T) {
	closedAt := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	open := &squadron.Squadron{PlannedTasks: []squadron.PlannedTask{
		{Ref: "r1", TaskID: "t-bbbbbbb1", ClaimedBy: "lane", State: squadron.TaskClaimed},
		{Ref: "r2", TaskID: "t-bbbbbbb2", ClaimedBy: "lane", State: squadron.TaskDone},
		{Ref: "r3", TaskID: "t-bbbbbbb3"},
	}}
	closed := &squadron.Squadron{ClosedAt: &closedAt, Members: []squadron.Member{{ID: "m", TaskRef: "t-bbbbbbb4", Status: squadron.StatusRunning}}}
	got := claimedRoadmapTasksFrom([]*squadron.Squadron{open, closed, nil})
	if !got["t-bbbbbbb1"] || got["t-bbbbbbb2"] || got["t-bbbbbbb3"] || got["t-bbbbbbb4"] || len(got) != 1 {
		t.Fatalf("claimed = %v, want only t-bbbbbbb1", got)
	}
}
