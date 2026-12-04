package buildslot

import (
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
	var mu sync.Mutex
	var order []string
	var wg sync.WaitGroup
	start := func(label string, release bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := tryFor(t, Request{N: one, Label: label, Release: release}, 10*time.Second)
			if err != nil {
				t.Errorf("%s: %v", label, err)
				return
			}
			mu.Lock()
			order = append(order, label)
			mu.Unlock()
			time.Sleep(100 * time.Millisecond)
			h.Release()
		}()
	}
	start("normal-early", false)
	time.Sleep(500 * time.Millisecond) // the normal waiter is registered first
	start("rc", true)
	time.Sleep(500 * time.Millisecond)
	if st, _ := Status(1); !st[0].Busy {
		t.Fatal("the running job lost its slot to a waiter")
	}
	running.Release()
	wg.Wait()
	if len(order) != 2 || order[0] != "rc" {
		t.Fatalf("the release job must start before the earlier normal job, got %v", order)
	}
}
