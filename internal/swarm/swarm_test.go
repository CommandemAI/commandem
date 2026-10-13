package swarm

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)

func TestNewIDShape(t *testing.T) {
	re := regexp.MustCompile(`^sw-\d{10}-[0-9a-f]{12}$`)
	a, b := NewID(), NewID()
	if !re.MatchString(a) || !re.MatchString(b) {
		t.Fatalf("ids %q %q do not match %s", a, b, re)
	}
	if a == b {
		t.Fatalf("two NewID calls collided: %q", a)
	}
	if !IsID(a) {
		t.Fatalf("IsID(%q) = false", a)
	}
	// A run id, a path traversal, and a bare prefix are never swarm ids:
	// Store.path relies on IsID to keep reads/writes inside the swarms dir.
	for _, bad := range []string{"1760000000-abcdef012345", "sw-../../etc", "sw-", "", "sw-1760000000-ABCDEF012345"} {
		if IsID(bad) {
			t.Errorf("IsID(%q) = true, want false", bad)
		}
	}
}

func TestAddRemoveWorkerRules(t *testing.T) {
	s := New(OriginConduct, "goal", t0)
	w1, err := s.AddWorker(Worker{Project: "alpha", Task: "do a"}, "owner", t0)
	if err != nil {
		t.Fatal(err)
	}
	w2, err := s.AddWorker(Worker{Project: "beta", Task: "do b", Surface: "node1"}, "owner", t0)
	if err != nil {
		t.Fatal(err)
	}
	if w1.ID != "w1" || w2.ID != "w2" {
		t.Fatalf("worker ids = %q,%q want w1,w2", w1.ID, w2.ID)
	}
	if w1.State != WorkerPending || w1.Surface != "local" || w2.Surface != "node1" {
		t.Fatalf("defaults wrong: %+v %+v", w1, w2)
	}

	if err := s.MarkLaunched("w1", "1760000000-aaaaaaaaaaaa", "conduct/alpha", t0); err != nil {
		t.Fatal(err)
	}
	// A launched worker cannot be removed: use kill instead.
	if err := s.RemoveWorker("w1", "owner", t0); !errors.Is(err, ErrNotPending) {
		t.Fatalf("RemoveWorker(launched) err = %v, want ErrNotPending", err)
	}
	if err := s.RemoveWorker("w2", "owner", t0); err != nil {
		t.Fatalf("RemoveWorker(pending) = %v", err)
	}
	if s.Worker("w2").State != WorkerRemoved {
		t.Fatalf("w2 state = %q, want removed", s.Worker("w2").State)
	}
	// Ids are never reused, even after a removal.
	w3, err := s.AddWorker(Worker{Project: "gamma", Task: "do c"}, "owner", t0)
	if err != nil || w3.ID != "w3" {
		t.Fatalf("w3 = %+v, %v", w3, err)
	}
	if err := s.RemoveWorker("w9", "owner", t0); !errors.Is(err, ErrNoWorker) {
		t.Fatalf("RemoveWorker(unknown) err = %v, want ErrNoWorker", err)
	}
	if err := s.MarkLaunched("w1", "other", "", t0); !errors.Is(err, ErrNotPending) {
		t.Fatalf("relaunch err = %v, want ErrNotPending", err)
	}

	// After a stop request nothing can be added.
	if !s.RequestStop("owner", t0) {
		t.Fatal("first RequestStop = false")
	}
	if s.RequestStop("owner", t0) {
		t.Fatal("second RequestStop = true; must be idempotent")
	}
	if _, err := s.AddWorker(Worker{Project: "delta", Task: "x"}, "owner", t0); !errors.Is(err, ErrStopped) {
		t.Fatalf("AddWorker after stop err = %v, want ErrStopped", err)
	}
	// Missing project/task is refused before anything is recorded.
	s2 := New(OriginOrchestrate, "g", t0)
	if _, err := s2.AddWorker(Worker{Task: "x"}, "owner", t0); err == nil {
		t.Fatal("AddWorker without project accepted")
	}
	if len(s2.Workers) != 0 {
		t.Fatalf("refused AddWorker still recorded a worker")
	}

	// Every mutation leaves an event with its actor.
	kinds := map[EventKind]int{}
	for _, e := range s.Events {
		kinds[e.Kind]++
		if e.Actor == "" {
			t.Errorf("event %s has no actor", e.Kind)
		}
	}
	for _, k := range []EventKind{EventCreated, EventWorkerAdded, EventWorkerLaunched, EventWorkerRemoved, EventStopRequested} {
		if kinds[k] == 0 {
			t.Errorf("no %s event recorded (events: %v)", k, kinds)
		}
	}
}

func TestRecordBoundsTruncate(t *testing.T) {
	s := New(OriginConduct, strings.Repeat("g", MaxGoalBytes+500), t0)
	if _, err := s.AddWorker(Worker{Project: "p", Task: strings.Repeat("t", MaxTaskBytes+10)}, "owner", t0); err != nil {
		t.Fatal(err)
	}
	s.SetSynthesis(strings.Repeat("s", MaxSynthesisBytes*2), "launcher", t0)
	for i := 0; i < MaxEvents+40; i++ {
		s.AppendEvent(Event{At: t0, Kind: EventSteered, Detail: strings.Repeat("d", 1000), Actor: "owner"})
	}
	s.Bound()
	if len(s.Goal) > MaxGoalBytes || len(s.Workers[0].Task) > MaxTaskBytes || len(s.Synthesis) > MaxSynthesisBytes {
		t.Fatalf("caps not applied: goal=%d task=%d synth=%d", len(s.Goal), len(s.Workers[0].Task), len(s.Synthesis))
	}
	if !strings.HasSuffix(s.Synthesis, TruncationMarker) {
		t.Fatalf("truncated synthesis lacks the marker")
	}
	if len(s.Events) != MaxEvents {
		t.Fatalf("events = %d, want %d", len(s.Events), MaxEvents)
	}
	if s.DroppedEvents < 40 {
		t.Fatalf("DroppedEvents = %d, want >= 40", s.DroppedEvents)
	}
	for _, e := range s.Events {
		if len(e.Detail) > MaxEventDetail {
			t.Fatalf("event detail %d bytes > %d", len(e.Detail), MaxEventDetail)
		}
	}
	// Roster cap: the 257th worker is refused, never silently dropped.
	big := New(OriginConduct, "g", t0)
	for i := 0; i < MaxWorkers; i++ {
		if _, err := big.AddWorker(Worker{Project: "p", Task: "t"}, "owner", t0); err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	if _, err := big.AddWorker(Worker{Project: "p", Task: "t"}, "owner", t0); !errors.Is(err, ErrRosterFull) {
		t.Fatalf("over-cap AddWorker err = %v, want ErrRosterFull", err)
	}
}

func TestPlanRevisionIsContentAddressed(t *testing.T) {
	a := []Worker{{ID: "w1", Project: "alpha", Task: "x", Verify: "go test"}, {ID: "w2", Project: "beta", Task: "y"}}
	b := []Worker{{ID: "w1", Project: "alpha", Task: "x", Verify: "go test", State: WorkerLaunched, RunID: "r"}, {ID: "w2", Project: "beta", Task: "y"}}
	if PlanRevision(a) != PlanRevision(b) {
		t.Fatal("launch state changed the plan revision; it must hash only the plan")
	}
	c := []Worker{{ID: "w1", Project: "alpha", Task: "x2", Verify: "go test"}, {ID: "w2", Project: "beta", Task: "y"}}
	if PlanRevision(a) == PlanRevision(c) {
		t.Fatal("a changed task kept the same plan revision")
	}
	if len(PlanRevision(a)) != 64 {
		t.Fatalf("plan revision %q is not a sha256 hex", PlanRevision(a))
	}
}
