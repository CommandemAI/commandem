package squadron

import (
	"os"
	"strings"
	"testing"
	"time"
)

func closeBoard(t *testing.T) *Squadron {
	t.Helper()
	s := New("t", "Proj", t0)
	for _, id := range []string{"runner", "finished", "stopper"} {
		if _, err := s.Join(JoinInput{ID: id, Task: "work"}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Leave("finished", true, "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return s
}

func assertFinalized(t *testing.T, s *Squadron, now time.Time, wantReason string) {
	t.Helper()
	r := s.Member("runner")
	if r.Status != StatusStopped || r.LeftAt == nil {
		t.Fatalf("a running member must be stopped when the board closes: %+v", r)
	}
	if r.StoppedAt == nil || !r.StoppedAt.Equal(now.UTC()) || !strings.Contains(r.StoppedReason, wantReason) {
		t.Fatalf("stop must record time and reason: at=%v reason=%q", r.StoppedAt, r.StoppedReason)
	}
	if f := s.Member("finished"); f.Status != StatusDone || f.StoppedAt != nil {
		t.Fatalf("a done member must stay done and unmarked: %+v", f)
	}
}

func TestCloseStopsRunningMembers(t *testing.T) {
	s := closeBoard(t)
	now := t0.Add(time.Hour)
	if err := s.Close(now); err != nil {
		t.Fatal(err)
	}
	assertFinalized(t, s, now, LeaveClosedByCoordinator)
}

func TestCloseAbandonedStopsRunningMembers(t *testing.T) {
	s := closeBoard(t)
	now := t0.Add(time.Hour)
	if err := s.CloseAbandoned(now, "auto-closed: silent"); err != nil {
		t.Fatal(err)
	}
	assertFinalized(t, s, now, LeaveAbandoned)
}

// A member with a live process is left as it is; only the dead one is stopped.
func TestCloseFinalizesOnlyMembersWithNoLiveProcess(t *testing.T) {
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "alive", Task: "work", PID: os.Getpid()}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "dead", Task: "work"}, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a := s.Member("alive"); a.Status != StatusRunning || a.LeftAt != nil || a.StoppedAt != nil {
		t.Fatalf("a member with a live process must be left untouched: %+v", a)
	}
	if d := s.Member("dead"); d.Status != StatusStopped || d.LeftAt == nil {
		t.Fatalf("a member with no live process must be stopped: %+v", d)
	}
}

// A member stopped by the close is not a failed task.
func TestManualBoardClosedMemberIsNotFailed(t *testing.T) {
	s := manualBoard()
	_, _ = s.Join(JoinInput{ID: "a", TaskRef: "1"}, t0)
	if err := s.Close(t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got := boardState(Derive(s, t0.Add(time.Minute), Deps{}), "1")
	if got.BoardState == BoardFailed {
		t.Fatalf("a close must not derive failed: %+v", got)
	}
	if got.Holder != "a" {
		t.Fatalf("the holder stays recorded: %+v", got)
	}
}

// The close names the members it left running, and keeps the prior status of
// the ones it stopped.
func TestCloseWithWarnsAndKeepsPriorStatus(t *testing.T) {
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "alive", Task: "work", PID: os.Getpid()}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "dead", Task: "work"}, t0); err != nil {
		t.Fatal(err)
	}
	reason := "waiting"
	if _, _, err := s.Beat(BeatInput{ID: "dead", Status: StatusBlocked, Blocked: &reason}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	live, err := s.CloseWith(t0.Add(time.Hour), Deps{})
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 || live[0] != "alive" {
		t.Fatalf("warning must name exactly the live member: %v", live)
	}
	d := s.Member("dead")
	if d.PriorStatus != StatusBlocked || d.LeaveReason != LeaveClosedByCoordinator || !d.ClosedByBoard() {
		t.Fatalf("prior status and the distinct reason must be kept: %+v", d)
	}
	if a := s.Member("alive"); a.PriorStatus != "" {
		t.Fatalf("a live member records no prior status: %+v", a)
	}
}
