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

func TestRunPullsAddedWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active, peak atomic.Int32
	started := make(chan struct{})
	extra := make(chan struct{})
	polls := 0
	yielded := false
	results := Run(ctx, Config{Fanout: 2, PollInterval: time.Millisecond}, tasks(1), func(ctx context.Context, st SubTask) SubResult {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		if st.ID == 1 {
			close(started)
			select {
			case <-extra:
			case <-ctx.Done():
			}
		} else {
			close(extra)
		}
		return SubResult{Reason: "sentinel"}
	}, Hooks{Next: func() (SubTask, bool) {
		select {
		case <-started:
		default:
			return SubTask{}, false
		}
		polls++
		if polls < 3 || yielded {
			return SubTask{}, false
		}
		yielded = true
		return SubTask{ID: 2, Task: "added"}, true
	}})
	if ctx.Err() != nil || len(results) != 2 || results[0].ID != 1 || results[1].ID != 2 || results[1].Task != "added" || results[1].Reason != "sentinel" {
		t.Fatalf("results = %+v, context = %v", results, ctx.Err())
	}
	if peak.Load() > 2 {
		t.Fatalf("fanout exceeded: %d", peak.Load())
	}
	// A continuously ready source cannot bypass a full single-worker slot.
	active.Store(0)
	peak.Store(0)
	id := 1
	results = Run(ctx, Config{Fanout: 1, PollInterval: time.Millisecond}, tasks(1), func(_ context.Context, st SubTask) SubResult {
		if n := active.Add(1); n > 1 {
			t.Errorf("pulled worker bypassed fanout: %d", n)
		}
		time.Sleep(time.Millisecond)
		active.Add(-1)
		return SubResult{Reason: "sentinel"}
	}, Hooks{Next: func() (SubTask, bool) {
		id++
		return SubTask{ID: id, Task: "added"}, id <= 5
	}})
	if len(results) != 5 {
		t.Fatalf("results = %+v", results)
	}
	for i, r := range results {
		if r.ID != i+1 || r.Reason != "sentinel" {
			t.Fatalf("launch order lost: %+v", results)
		}
	}
}

func TestRunSkipsRemovedWorker(t *testing.T) {
	roster := []struct {
		task    SubTask
		removed bool
	}{{SubTask{ID: 3, Task: "removed"}, true}, {SubTask{ID: 4, Task: "added"}, false}}
	next := func() (SubTask, bool) {
		for len(roster) > 0 {
			w := roster[0]
			roster = roster[1:]
			if !w.removed {
				return w.task, true
			}
		}
		return SubTask{}, false
	}
	results := Run(context.Background(), Config{Fanout: 1}, tasks(2), func(_ context.Context, st SubTask) SubResult {
		if st.ID == 3 {
			t.Error("removed worker ran")
		}
		// Original assignments still use their caller's existing removal check.
		if st.ID == 2 {
			return SubResult{Reason: "stopped", Err: "removed"}
		}
		return SubResult{Reason: "sentinel"}
	}, Hooks{Next: next})
	if len(results) != 3 || results[0].ID != 1 || results[1].Reason != "stopped" || results[2].ID != 4 {
		t.Fatalf("results = %+v", results)
	}
}

func TestRunStopsLaunchingOnSwarmStop(t *testing.T) {
	for _, cancelContext := range []bool{false, true} {
		t.Run(map[bool]string{false: "swarm", true: "context"}[cancelContext], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var stopped atomic.Bool
			var launches atomic.Int32
			results := Run(ctx, Config{Fanout: 1, PollInterval: time.Millisecond}, tasks(3), func(_ context.Context, st SubTask) SubResult {
				launches.Add(1)
				stopped.Store(true)
				if cancelContext {
					cancel()
				}
				return SubResult{Reason: "sentinel"}
			}, Hooks{ShouldStop: func() bool { return !cancelContext && stopped.Load() }, Next: func() (SubTask, bool) {
				if stopped.Load() {
					t.Error("Next consulted after stop")
				}
				return SubTask{}, false
			}})
			if launches.Load() != 1 || len(results) != 3 || results[0].Reason != "sentinel" || !results[1].Skipped || !results[2].Skipped {
				t.Fatalf("launches=%d results=%+v", launches.Load(), results)
			}
		})
	}
}
