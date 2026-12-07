package buildslot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func runningJob(id string, pid int, mut func(*Job)) Job {
	j := NewJob(id, "job-"+id, "cmd", "/w", time.Now())
	j.State, j.PID = JobRunning, pid
	if mut != nil {
		mut(&j)
	}
	return j
}

// 2026-12-07: a job suspended at its VM gate released its slot, so `slot ls`
// showed free slots while it was still running, and a resuming job at the head
// of the queue (waiting for its own, now taken, slot) blocked everyone behind.
func TestOffSlotJobsListsRunningJobsThatHoldNoSlot(t *testing.T) {
	states := []SlotState{
		{Slot: 0},
		{Slot: 2, Busy: true, Holder: &Holder{PID: 100, Label: "plan"}},
	}
	jobs := []Job{
		runningJob("a1", 100, nil), // holds slot 2
		runningJob("b2", 200, func(j *Job) { j.Position = 1; j.ResourceHold = "cpu idle 12% < 20%" }),
		runningJob("c3", 300, func(j *Job) { j.Gate = "VM gate" }),
		runningJob("d4", 400, func(j *Job) { j.State = JobDone }),
		runningJob("e5", 500, func(j *Job) { j.State = JobQueued }),
	}
	got := OffSlotJobs(states, SlotState{Lane: "fast"}, jobs)
	if len(got) != 2 {
		t.Fatalf("want the resuming and the VM-gated job, got %+v", got)
	}
	byPID := map[int]OffSlot{}
	for _, o := range got {
		byPID[o.Job.PID] = o
	}
	b := byPID[200]
	if !b.Head || !strings.Contains(b.Why, "resum") || !strings.Contains(b.Why, "position 1") || !strings.Contains(b.Why, "cpu idle 12% < 20%") {
		t.Fatalf("the resuming head must say so, with its gate: %+v", b)
	}
	c := byPID[300]
	if c.Head || !strings.Contains(c.Why, "VM gate") {
		t.Fatalf("a VM-gated job is listed with its gate: %+v", c)
	}
}

func TestOffSlotJobsControls(t *testing.T) {
	states := []SlotState{{Slot: 0, Busy: true, Holder: &Holder{PID: 100}}}
	if got := OffSlotJobs(states, SlotState{}, []Job{runningJob("a1", 100, nil)}); len(got) != 0 {
		t.Fatalf("a job holding a slot is not off-slot: %+v", got)
	}
	fast := SlotState{Lane: "fast", Busy: true, Holder: &Holder{PID: 700}}
	if got := OffSlotJobs(states, fast, []Job{runningJob("f7", 700, nil)}); len(got) != 0 {
		t.Fatalf("a job holding the fast lane is not off-slot: %+v", got)
	}
	if got := OffSlotJobs(nil, SlotState{}, nil); len(got) != 0 {
		t.Fatalf("no jobs, no rows: %+v", got)
	}
}

func TestHeadTicketNamesTheFirstWaiterAndChangesNothing(t *testing.T) {
	isolate(t)
	dir := filepath.Join(Dir(), queueGeneral)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, ok := HeadTicket(); ok {
		t.Fatal("an empty queue has no head")
	}
	mk := func(name, session string, lock bool) *os.File {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(session); err != nil {
			t.Fatal(err)
		}
		if lock {
			if ok, err := filelock.TryLock(f); err != nil || !ok {
				t.Fatalf("lock: %v %v", ok, err)
			}
		}
		return f
	}
	head := mk("wait-00000000000000000018", "01a24b9a-e1f2", true)
	defer head.Close()
	second := mk("wait-00000000000000000020", "5f17f13c", true)
	defer second.Close()
	got, ok := HeadTicket()
	if !ok || got.Ticket != "wait-00000000000000000018" || got.Session != "01a24b9a-e1f2" || !got.Live || got.Waiters != 2 {
		t.Fatalf("head = %+v ok=%v", got, ok)
	}
	for _, n := range []string{"wait-00000000000000000018", "wait-00000000000000000020"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("reading the head must not remove %s: %v", n, err)
		}
	}
}

func TestHeadTicketMarksADeadWaiterNotLive(t *testing.T) {
	isolate(t)
	dir := filepath.Join(Dir(), queueGeneral)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "wait-00000000000000000003")
	if err := os.WriteFile(p, []byte("dead-session"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, ok := HeadTicket()
	if !ok || got.Live {
		t.Fatalf("an unlocked ticket is a dead waiter, not live: %+v", got)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("status must not reap the ticket: %v", err)
	}
}

// 2026-12-07: a suspended VM job re-entering admission waits for its OWN slot.
// That slot had been taken by another job, so the resume waiter sat at queue
// position 1 and every other job waited behind it with slots free.
func TestResumeWaiterBlockedOnItsOwnSlotDoesNotBlockTheQueue(t *testing.T) {
	isolate(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req := Request{N: func() int { return 3 }, Label: "vm"}
	a0, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	a1, err := AcquireWith(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	vm, err := AcquireWith(ctx, req)
	if err != nil || vm.Slot != 2 {
		t.Fatalf("vm slot: %+v %v", vm, err)
	}
	if err := vm.Suspend(); err != nil {
		t.Fatal(err)
	}
	b, err := AcquireWith(ctx, Request{N: req.N, Label: "other"}) // takes the VM's slot
	if err != nil || b.Slot != 2 {
		t.Fatalf("contender must take slot 2: %+v %v", b, err)
	}
	a0.Release()
	a1.Release()

	resumeReq := req
	resumeReq.Resume = vm
	resumed := make(chan error, 1)
	waiting := make(chan struct{}, 1)
	resumeReq.OnWait = func([]SlotState, int) {
		select {
		case waiting <- struct{}{}:
		default:
		}
	}
	go func() { _, err := AcquireWith(ctx, resumeReq); resumed <- err }()
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("the resume waiter never queued")
	}
	time.Sleep(600 * time.Millisecond) // let it reach the head and fail to take its slot

	// A non-VM job behind it must still get a free slot.
	cctx, ccancel := context.WithTimeout(ctx, 4*time.Second)
	defer ccancel()
	c, err := AcquireWith(cctx, Request{N: req.N, Label: "go"})
	if err != nil {
		t.Fatalf("a job behind a blocked resume waiter was held with slots free: %v", err)
	}
	defer c.Release()
	if c.Slot == 2 {
		t.Fatalf("a general job took the slot a resume waiter is waiting for")
	}
	e, err := AcquireWith(cctx, Request{N: req.N, Label: "go2"})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Release()

	// A job with no other slot to take must not steal the VM's slot either.
	dctx, dcancel := context.WithTimeout(ctx, 6*time.Second)
	defer dcancel()
	stolen := make(chan *Held, 1)
	go func() { h, _ := AcquireWith(dctx, Request{N: req.N, Label: "late"}); stolen <- h }()
	time.Sleep(600 * time.Millisecond)
	b.Release()
	select {
	case err := <-resumed:
		if err != nil {
			t.Fatalf("resume failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the resume waiter did not get its slot when it was freed")
	}
	dcancel()
	if h := <-stolen; h != nil {
		t.Fatalf("a late job took slot %d", h.Slot)
	}
	vm.Release()
}
