package squadron

import (
	"strings"
	"testing"
	"time"
)

func abandonBoard(t *testing.T, coordinator string, ids ...string) *Squadron {
	t.Helper()
	s := New("t", "Proj", t0)
	s.Coordinator = coordinator
	for _, id := range ids {
		if _, err := s.Join(JoinInput{ID: id, Task: "work"}, t0); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// inventory is a fully observed, empty process table.
func inventory(alive bool) Deps {
	return Deps{
		ClaimInventoryKnown: func(Member) bool { return true },
		DirBusy:             func(string) bool { return alive },
	}
}

var pastBound = t0.Add(StaleThreshold(0) + AbandonGrace + time.Minute)

func TestAbandonedBoardClosesWithReason(t *testing.T) {
	s := abandonBoard(t, "coord", "coord", "a", "b")
	s.Members[1].WorkbenchDir, s.Members[2].WorkbenchDir = "/x/a", "/x/b"
	v := Derive(s, pastBound, inventory(false))
	if !v.AutoCloseAbandoned || !strings.Contains(v.AutoCloseReason, "3 member") {
		t.Fatalf("every lane silent past the bound must be closable: %+v", v)
	}
	if v.AutoCloseAttention != "" {
		t.Fatalf("no attention when closing: %q", v.AutoCloseAttention)
	}
}

func TestAbandonedWaitsForTheGrace(t *testing.T) {
	s := abandonBoard(t, "coord", "coord", "a")
	v := Derive(s, t0.Add(StaleThreshold(0)+time.Minute), inventory(false))
	if v.AutoCloseAbandoned {
		t.Fatal("stale but inside the grace must stay open")
	}
}

func TestAbandonedNeverClosesWithALiveLane(t *testing.T) {
	s := abandonBoard(t, "coord", "coord", "a")
	s.Members[1].WorkbenchDir = "/x/a"
	v := Derive(s, pastBound, inventory(true))
	if v.AutoCloseAbandoned {
		t.Fatal("a lane with a busy workbench is live; never auto-close")
	}
	s2 := abandonBoard(t, "", "a")
	s2.Members[0].PID = 4242
	d := inventory(false)
	d.PIDAlive = func(int, string) bool { return true }
	if Derive(s2, pastBound, d).AutoCloseAbandoned {
		t.Fatal("a live pid keeps the board open")
	}
}

func TestAbandonedNeedsAnObservedInventory(t *testing.T) {
	s := abandonBoard(t, "", "a")
	if Derive(s, pastBound, Deps{}).AutoCloseAbandoned {
		t.Fatal("an unobserved ledger is not evidence of no live lane")
	}
	d := Deps{ClaimInventoryKnown: func(Member) bool { return false }}
	if Derive(s, pastBound, d).AutoCloseAbandoned {
		t.Fatal("a failed inventory must keep the board open")
	}
}

func TestAbandonedCountsDoneAndLeftMembers(t *testing.T) {
	s := abandonBoard(t, "", "a", "b", "c")
	if err := s.Leave("a", true, "", t0); err != nil {
		t.Fatal(err)
	}
	s.Members[1].Status = StatusDone
	v := Derive(s, pastBound, inventory(false))
	if !v.AutoCloseAbandoned {
		t.Fatalf("left, done and abandoned members together should close: %+v", v)
	}
}

func TestCoordinatorAloneStaleIsAttentionNotClose(t *testing.T) {
	s := abandonBoard(t, "coord", "coord", "a")
	if err := s.Leave("a", true, "", t0); err != nil {
		t.Fatal(err)
	}
	v := Derive(s, pastBound, inventory(false))
	if v.AutoCloseAbandoned {
		t.Fatal("a silent coordinator alone must not close the board")
	}
	if !strings.Contains(v.AutoCloseAttention, "coord") {
		t.Fatalf("want an attention line naming the coordinator: %q", v.AutoCloseAttention)
	}
}

func TestAbandonedClosedBoardAndCloseRecordsReason(t *testing.T) {
	s := abandonBoard(t, "", "a")
	if err := s.CloseAbandoned(pastBound, "every lane gone"); err != nil {
		t.Fatal(err)
	}
	last := s.Events[len(s.Events)-1]
	if last.Kind != EventClosed || !strings.Contains(last.Detail, "every lane gone") {
		t.Fatalf("close event must carry the reason: %+v", last)
	}
	if Derive(s, pastBound, inventory(false)).AutoCloseAbandoned {
		t.Fatal("a closed board is never ready again")
	}
}
