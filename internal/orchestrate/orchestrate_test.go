package orchestrate

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func tasks(n int) []SubTask {
	out := make([]SubTask, n)
	for i := range out {
		out[i] = SubTask{ID: i + 1, Task: "task"}
	}
	return out
}

// TestRunBoundsConcurrency confirms the fan-out never exceeds Fanout and every
// sub-task's result lands in order.
func TestRunBoundsConcurrency(t *testing.T) {
	var inFlight, maxSeen int64
	run := func(ctx context.Context, st SubTask) SubResult {
		cur := atomic.AddInt64(&inFlight, 1)
		for {
			old := atomic.LoadInt64(&maxSeen)
			if cur <= old || atomic.CompareAndSwapInt64(&maxSeen, old, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		atomic.AddInt64(&inFlight, -1)
		return SubResult{Reason: "sentinel", Turns: st.ID}
	}

	results := Run(context.Background(), Config{Fanout: 2}, tasks(6), run, Hooks{})
	if got := atomic.LoadInt64(&maxSeen); got > 2 {
		t.Errorf("max concurrent = %d, want <= 2 (Fanout)", got)
	}
	if len(results) != 6 {
		t.Fatalf("results = %d, want 6", len(results))
	}
	for i, r := range results {
		if r.ID != i+1 || r.Turns != i+1 {
			t.Errorf("result[%d] = %+v, want ID/Turns %d (order preserved)", i, r, i+1)
		}
	}
}

// TestRunStopSkipsRemaining confirms ShouldStop halts further launches and the
// not-yet-started sub-tasks come back as skipped.
func TestRunStopSkipsRemaining(t *testing.T) {
	var started int64
	var mu sync.Mutex
	stop := false
	run := func(ctx context.Context, st SubTask) SubResult {
		atomic.AddInt64(&started, 1)
		mu.Lock()
		stop = true // after the first launches, request stop
		mu.Unlock()
		return SubResult{Reason: "sentinel"}
	}
	hooks := Hooks{ShouldStop: func() bool { mu.Lock(); defer mu.Unlock(); return stop }}

	results := Run(context.Background(), Config{Fanout: 1}, tasks(5), run, hooks)
	skipped := 0
	for _, r := range results {
		if r.Skipped {
			skipped++
			if r.Reason != "skipped" {
				t.Errorf("skipped result reason = %q", r.Reason)
			}
		}
	}
	if skipped == 0 {
		t.Error("expected some sub-tasks to be skipped after stop")
	}
	if got := atomic.LoadInt64(&started); got >= 5 {
		t.Errorf("started %d sub-tasks; stop should have prevented some", got)
	}
}
