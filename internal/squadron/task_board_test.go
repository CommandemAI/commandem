package squadron

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
)

func manualBoard() *Squadron {
	s := New("t", "P", t0)
	s.MissionRef = "P@m-1"
	s.PlannedTasks = []PlannedTask{{Ref: "1", TaskID: "t-a", Title: "one"}, {Ref: "2", TaskID: "t-b", Title: "two"}}
	return s
}

func boardState(v View, ref string) PlannedTask {
	for _, t := range v.PlannedTasks {
		if t.Ref == ref {
			return t
		}
	}
	return PlannedTask{}
}

func TestManualBoardTaskStateFollowsHolder(t *testing.T) {
	s := manualBoard()
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "1", ChatAddress: "chat:a"}, t0)
	v := Derive(s, t0, Deps{})
	one, two := boardState(v, "1"), boardState(v, "2")
	if one.BoardState != BoardClaimed || one.Holder != "a" || one.HolderAddress != "chat:a" || one.Unassigned || one.MissionTaskRef != "t-a" {
		t.Fatalf("held task: %+v", one)
	}
	if two.BoardState != BoardPending || !two.Unassigned || two.Holder != "" {
		t.Fatalf("control, the unassigned task: %+v", two)
	}
	done := StatusDone
	_, _, _ = s.Beat(BeatInput{ID: "a", Status: done}, t0.Add(time.Minute))
	if got := boardState(Derive(s, t0.Add(time.Minute), Deps{}), "1").BoardState; got != BoardReady {
		t.Fatalf("done but not landed must read ready, got %s", got)
	}
	landed := Deps{Workspace: true, WorkbenchState: func(GitState) wblease.State { return wblease.Landed },
		Git: func(string) (GitState, bool) { return GitState{}, true }}
	s.Member("a").WorkbenchDir = "/wb/a"
	if got := boardState(Derive(s, t0.Add(time.Minute), landed), "1").BoardState; got != BoardLanded {
		t.Fatalf("done and landed must read landed, got %s", got)
	}
	// The holder survives the lane moving to another task.
	_, _, _ = s.Beat(BeatInput{ID: "a", TaskRef: ptr("2")}, t0.Add(2*time.Minute))
	if h := boardState(Derive(s, t0.Add(2*time.Minute), Deps{}), "1").Holder; h != "a" {
		t.Fatalf("task 1 lost its holder when the lane moved on: %q", h)
	}
}

func ptr(s string) *string { return &s }

func TestManualBoardLeftWithoutDoneIsFailed(t *testing.T) {
	s := manualBoard()
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "1"}, t0)
	_ = s.Leave("a", false, "gone", t0.Add(time.Minute))
	if got := boardState(Derive(s, t0.Add(time.Minute), Deps{}), "1").BoardState; got != BoardFailed {
		t.Fatalf("got %s", got)
	}
}

func TestManualBoardClosesWithoutQueueOnlyWhenEveryTaskSettled(t *testing.T) {
	s := manualBoard()
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "1"}, t0)
	_, _, _ = s.Beat(BeatInput{ID: "a", Status: StatusDone}, t0.Add(time.Minute))
	if s.MayAutoClose() {
		t.Fatal("task 2 is unassigned: the board must stay open")
	}
	_, _ = s.Join(JoinInput{ID: "b", TaskRef: "2"}, t0)
	if s.MayAutoClose() {
		t.Fatal("b still works on task 2")
	}
	_, _, _ = s.Beat(BeatInput{ID: "b", Status: StatusDone}, t0.Add(2*time.Minute))
	if !s.MayAutoClose() {
		t.Fatal("every task has a finished holder: the queue-less board must be closable")
	}
}

func TestResyncMissionAddsOnlyNewTasksAndKeepsHolders(t *testing.T) {
	s := manualBoard()
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "1"}, t0)
	fresh := []PlannedTask{{Ref: "1", TaskID: "t-a", Title: "one"}, {Ref: "2", TaskID: "t-b", Title: "two"}, {Ref: "3", TaskID: "t-c", Title: "three"}}
	if err := s.LinkMission("P@m-1", fresh); err != nil {
		t.Fatal(err)
	}
	if len(s.PlannedTasks) != 3 || s.PlannedTasks[2].TaskID != "t-c" || s.PlannedTasks[0].ClaimedBy != "a" {
		t.Fatalf("resync: %+v", s.PlannedTasks)
	}
	if n, _ := s.ResyncMission(fresh); n != 0 {
		t.Fatalf("a second resync must add nothing, added %d", n)
	}
}
