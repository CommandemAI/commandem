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

// sq-e1b1de3b (2026-11-29): the app quit at 18:41:55Z, every lane went quiet
// with it, and the abandon sweep at 18:51:30Z closed the board over lanes that
// were only waiting for the relaunch. The sweep must wait out its bound from
// the quit (or the restart) before it counts silence as abandonment.
func TestAbandonedWaitsOutAnAppQuit(t *testing.T) {
	quit := time.Date(2026, 11, 29, 18, 41, 55, 0, time.UTC)
	tick := time.Date(2026, 11, 29, 18, 51, 30, 0, time.UTC)
	start := tick.Add(-(StaleThreshold(0) + AbandonGrace + time.Hour)) // lanes joined long before
	s := New("t", "Proj", start)
	s.Coordinator = "coord"
	for _, id := range []string{"coord", "a"} {
		if _, err := s.Join(JoinInput{ID: id, Task: "work"}, start); err != nil {
			t.Fatal(err)
		}
	}
	d := inventory(false)
	if !Derive(s, tick, d).AutoCloseAbandoned {
		t.Fatal("control: without an app disruption the silent board closes")
	}
	d.AppDisruption = func() time.Time { return quit }
	if Derive(s, tick, d).AutoCloseAbandoned {
		t.Fatal("the app quit 10 minutes ago; the board must stay open")
	}
	later := quit.Add(StaleThreshold(0) + AbandonGrace + time.Minute)
	if !Derive(s, later, d).AutoCloseAbandoned {
		t.Fatal("after the bound has passed since the quit, abandonment counts again")
	}
}
