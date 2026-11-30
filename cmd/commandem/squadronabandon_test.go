package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// Two boards a day old: one whose lanes are all gone, one whose lane still has
// a live process. The sweep closes only the first, and records why.
func TestSquadronAbandonSweepClosesOnlyBoardsWithNoLiveLane(t *testing.T) {
	swarmTestHome(t)
	old := time.Now().Add(-26 * time.Hour)
	gone := squadron.New("Gone board", "Example", old)
	live := squadron.New("Live board", "Example", old)
	for _, row := range []struct {
		s   *squadron.Squadron
		pid int
	}{{gone, 0}, {live, os.Getpid()}} {
		for _, id := range []string{"coord", "builder"} {
			in := squadron.JoinInput{ID: id, Task: "work", Dir: t.TempDir()}
			if id == "builder" {
				in.PID = row.pid
			}
			if _, err := row.s.Join(in, old); err != nil {
				t.Fatal(err)
			}
		}
		if err := squadron.Open().Create(row.s); err != nil {
			t.Fatal(err)
		}
	}

	squadronAutoCloseSweep()

	g, err := squadron.Open().Load(gone.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Closed() {
		t.Fatal("a board whose every lane is silent with no process must auto-close")
	}
	if last := g.Events[len(g.Events)-1]; !strings.Contains(last.Detail, "auto-closed") {
		t.Fatalf("the close must record its reason: %+v", last)
	}
	for _, m := range g.Members {
		if m.Status != squadron.StatusStopped || m.StoppedAt == nil || m.StoppedReason != squadron.LeaveAbandoned || m.LeaveReason != squadron.LeaveAbandoned {
			t.Fatalf("closing must stop every member with a reason: %+v", m)
		}
	}
	l, err := squadron.Open().Load(live.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Closed() {
		t.Fatal("a board with a live lane must never auto-close")
	}
}
