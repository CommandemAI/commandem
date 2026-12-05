package buildslot

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Release priority (Mission m-a7a462a7). A release job is for an RC build that
// the owner is waiting on: it goes to the head of the queue and bypasses the
// load-adaptive hold, but never the hard ceiling the starvation guard uses.

// A release job is admitted above the adaptive hold (load 47 > 40) even though
// another job runs; a normal job under the same conditions waits (control).
func TestReleaseJobAdmittedAboveAdaptiveHold(t *testing.T) {
	isolate(t)
	two := func() int { return 2 }
	running, err := tryFor(t, Request{N: two, Label: "running"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Release()
	var load atomic.Value
	load.Store(47.0)

	// Control: a normal job is held.
	if h, err := tryFor(t, Request{N: two, Label: "normal", Policy: holdPolicy(time.Hour), Load: fakeLoad(&load)}, 400*time.Millisecond); err == nil {
		h.Release()
		t.Fatal("control: a normal job must wait at load 47 > 40 with another job running")
	}
	h, err := tryFor(t, Request{N: two, Label: "rc", Release: true, Policy: holdPolicy(time.Hour), Load: fakeLoad(&load)}, 3*time.Second)
	if err != nil {
		t.Fatalf("a release job must be admitted above the adaptive hold: %v", err)
	}
	defer h.Release()
	if h.Hold == nil || h.Hold.Outcome != "hold bypassed: release" {
		t.Fatalf("the receipt must record the bypass, got %+v", h.Hold)
	}
}

// Above the hard ceiling (240 in holdPolicy) even a release job waits, so the
// machine cannot be driven past its safety limit; it is admitted once the load
// falls under the ceiling.
func TestReleaseJobStillWaitsAboveTheHardCeiling(t *testing.T) {
	isolate(t)
	two := func() int { return 2 }
	running, err := tryFor(t, Request{N: two, Label: "running"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Release()
	var load atomic.Value
	load.Store(300.0)
	req := Request{N: two, Label: "rc", Release: true, Policy: holdPolicy(time.Hour), Load: fakeLoad(&load)}
	if h, err := tryFor(t, req, 500*time.Millisecond); err == nil {
		h.Release()
		t.Fatal("a release job must wait above the hard ceiling (load 300 >= 240)")
	}
	go func() { time.Sleep(300 * time.Millisecond); load.Store(100.0) }()
	h, err := tryFor(t, req, 5*time.Second)
	if err != nil {
		t.Fatalf("a release job must be admitted once the load is under the ceiling: %v", err)
	}
	h.Release()
}

// A release waiter registered after a normal waiter is admitted first; the
// running job is never touched.
func TestReleaseWaiterOvertakesEarlierNormalWaiter(t *testing.T) {
	isolate(t)
	one := func() int { return 1 }
	running, err := tryFor(t, Request{N: one, Label: "running"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		running.Release()
		wg.Wait()
	}()
	policy := ResourcePolicy{MinCPUIdlePercent: 20, HardLoad: 384}
	sample := func(context.Context) MachineSample {
		return MachineSample{CPUIdle: 80, CPUKnown: true, MemoryKnown: true}
	}
	order := make(chan string, 2)
	start := func(label string, release bool) {
		t.Helper()
		waiting := make(chan int, 1)
		var firstWait sync.Once
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := AcquireWith(ctx, Request{
				N:              one,
				Label:          label,
				Release:        release,
				ResourcePolicy: &policy,
				SampleMachine:  sample,
				OnWait: func(_ []SlotState, pos int) {
					firstWait.Do(func() { waiting <- pos })
				},
			})
			if err != nil {
				t.Errorf("%s: %v", label, err)
				return
			}
			order <- label
			h.Release()
		}()
		select {
		case pos := <-waiting:
			if pos != 1 {
				t.Fatalf("%s: queue position = %d, want 1", label, pos)
			}
		case <-ctx.Done():
			t.Fatalf("%s did not enter its queue: %v", label, ctx.Err())
		}
	}
	start("normal-early", false)
	start("rc", true)
	st, err := Status(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 1 || st[0].Holder == nil || !st[0].Busy || st[0].Holder.Label != "running" {
		t.Fatalf("the running job lost its slot to a waiter: %+v", st)
	}
	running.Release()
	wg.Wait()
	close(order)
	var got []string
	for label := range order {
		got = append(got, label)
	}
	if len(got) != 2 || got[0] != "rc" || got[1] != "normal-early" {
		t.Fatalf("want acquisition order [rc normal-early], got %v", got)
	}
}
