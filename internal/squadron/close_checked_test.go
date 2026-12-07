package squadron

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func checkedBoard(t *testing.T) *Squadron {
	t.Helper()
	s := New("t", "Proj", t0)
	s.Coordinator = "lead"
	for _, in := range []JoinInput{
		{ID: "runner", Task: "work"},
		{ID: "waiter", Task: "work", Status: StatusWaitingOwner},
		{ID: "finished", Task: "work"},
	} {
		if _, err := s.Join(in, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Leave("finished", true, "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	return s
}

// A close without force refuses while a member runs or waits, names each one,
// and changes nothing on the board.
func TestCloseCheckedRefusesLiveMembersAndNamesThem(t *testing.T) {
	s := checkedBoard(t)
	_, _, err := s.CloseChecked(t0.Add(time.Hour), Deps{}, false)
	if !errors.Is(err, ErrLiveMembers) {
		t.Fatalf("want ErrLiveMembers, got %v", err)
	}
	for _, want := range []string{"runner (running)", "waiter (waiting_owner)", "--force"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal must name %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "finished") {
		t.Errorf("a done member must not be named: %v", err)
	}
	if s.Closed() || s.Member("runner").LeftAt != nil || s.Member("runner").Status != StatusRunning {
		t.Fatalf("a refused close must not touch the board: %+v", s.Member("runner"))
	}
}

func TestCloseCheckedForceFinalizesLiveMembersAndReportsThem(t *testing.T) {
	s := checkedBoard(t)
	if _, err := s.Join(JoinInput{ID: "proc", Task: "work", PID: os.Getpid()}, t0); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(time.Hour)
	_, forced, err := s.CloseChecked(now, Deps{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(forced, ","); got != "runner (running),waiter (waiting_owner),proc (running)" {
		t.Fatalf("forced list: %q", got)
	}
	if !s.Closed() {
		t.Fatal("force must close the board")
	}
	for _, id := range []string{"runner", "waiter", "proc"} {
		m := s.Member(id)
		if m.Status != StatusStopped || m.LeftAt == nil || m.PriorStatus == "" {
			t.Errorf("%s must be finalized with its prior status kept: %+v", id, m)
		}
	}
	if f := s.Member("finished"); f.Status != StatusDone || f.StoppedAt != nil {
		t.Errorf("a done member stays done: %+v", f)
	}
}

// Only done, left or observed-dead members let a close through unforced.
func TestCloseCheckedAllowsWhenNothingIsRunning(t *testing.T) {
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "gone", Task: "work", PID: 424242}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "ok", Task: "work"}, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave("ok", true, "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	d := Deps{PIDAlive: func(int, string) bool { return false }}
	if _, forced, err := s.CloseChecked(t0.Add(time.Hour), d, false); err != nil || len(forced) != 0 {
		t.Fatalf("a dead member must not block the close: %v %v", forced, err)
	}
	if m := s.Member("gone"); m.Status != StatusStopped {
		t.Fatalf("the dead member is finalized as before: %+v", m)
	}
}

// The coordinator issues the close, so it never blocks its own board.
func TestCloseCheckedIgnoresTheCoordinator(t *testing.T) {
	s := New("t", "Proj", t0)
	s.Coordinator = "lead"
	if _, err := s.Join(JoinInput{ID: "lead", Task: "coordinate"}, t0); err != nil {
		t.Fatal(err)
	}
	if got := s.ActiveMembers(t0.Add(time.Hour), Deps{}); len(got) != 0 {
		t.Fatalf("coordinator must not count as active: %v", got)
	}
}
