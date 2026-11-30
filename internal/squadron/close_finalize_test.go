package squadron

import (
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
	assertFinalized(t, s, now, "closed")
}

func TestCloseAbandonedStopsRunningMembers(t *testing.T) {
	s := closeBoard(t)
	now := t0.Add(time.Hour)
	if err := s.CloseAbandoned(now, "auto-closed: silent"); err != nil {
		t.Fatal(err)
	}
	assertFinalized(t, s, now, "closed")
}
