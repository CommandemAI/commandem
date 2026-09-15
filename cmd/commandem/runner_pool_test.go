package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestRunClaimedPoolIsBoundedConcurrentAndDistinct(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_FANOUT", "2")
	claimed := make([]*agents.AgentRun, 5)
	for i := range claimed {
		claimed[i] = &agents.AgentRun{RunID: fmt.Sprintf("run-%d", i)}
	}

	var active atomic.Int32
	var peak atomic.Int32
	var mu sync.Mutex
	seen := map[string]int{}
	started := make(chan struct{}, len(claimed))
	release := make(chan struct{})
	done := make(chan int, 1)
	go func() {
		done <- runClaimedPool(context.Background(), claimed, 99, t.Logf,
			func(_ context.Context, run *agents.AgentRun) bool {
				n := active.Add(1)
				for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
				}
				mu.Lock()
				seen[run.RunID]++
				mu.Unlock()
				started <- struct{}{}
				<-release
				active.Add(-1)
				return true
			})
	}()

	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("two workers did not overlap")
		}
	}
	select {
	case <-started:
		t.Fatal("a third worker started above the configured ceiling")
	case <-time.After(25 * time.Millisecond):
	}
	close(release)

	select {
	case got := <-done:
		if got != len(claimed) {
			t.Fatalf("accounted = %d, want %d", got, len(claimed))
		}
	case <-time.After(time.Second):
		t.Fatal("pool did not drain")
	}
	if got := peak.Load(); got != 2 {
		t.Errorf("peak concurrency = %d, want 2", got)
	}
	for _, run := range claimed {
		if seen[run.RunID] != 1 {
			t.Errorf("run %s executed %d times, want once", run.RunID, seen[run.RunID])
		}
	}
}

func TestRunClaimedPoolRecoversOneWorkerPanic(t *testing.T) {
	claimed := []*agents.AgentRun{{RunID: "panic"}, {RunID: "healthy"}}
	var logs atomic.Int32
	got := runClaimedPool(context.Background(), claimed, 2, func(string, ...any) {
		logs.Add(1)
	}, func(_ context.Context, run *agents.AgentRun) bool {
		if run.RunID == "panic" {
			panic("boom")
		}
		return true
	})
	if got != 1 {
		t.Errorf("accounted = %d, want only the healthy run", got)
	}
	if logs.Load() != 1 {
		t.Errorf("panic logs = %d, want 1", logs.Load())
	}
}

func TestRunnerWorkerCount(t *testing.T) {
	t.Setenv("COMMANDEM_MAX_FANOUT", "4")
	for _, tc := range []struct {
		requested int
		want      int
	}{{0, 1}, {-1, 1}, {1, 1}, {3, 3}, {20, 4}} {
		if got := runnerWorkerCount(tc.requested); got != tc.want {
			t.Errorf("runnerWorkerCount(%d) = %d, want %d", tc.requested, got, tc.want)
		}
	}
}

func TestRunnerStepClaimsDistinctBatchThroughInjectedExecutor(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_MAX_FANOUT", "4")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Minute)
	for _, run := range []*agents.AgentRun{
		{RunID: "a1", Project: "A", Phase: agents.Queued, EnqueuedAt: base},
		{RunID: "a2", Project: "A", Phase: agents.Queued, EnqueuedAt: base.Add(time.Second)},
		{RunID: "b1", Project: "B", Phase: agents.Queued, EnqueuedAt: base.Add(2 * time.Second)},
	} {
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var got []string
	done := 0
	stop := runnerStep(context.Background(), t.Logf, &done, 2, 3, false, false, "",
		func(_ context.Context, _ *agents.Store, run *agents.AgentRun, _ func(string, ...any), _, _ bool, _ string) bool {
			mu.Lock()
			got = append(got, run.RunID)
			mu.Unlock()
			return true
		})
	if !stop || done != 2 {
		t.Fatalf("runnerStep stop=%v done=%d, want true/2 at budget", stop, done)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("executed %v, want two runs", got)
	}
	seen := map[string]bool{}
	for _, id := range got {
		seen[id] = true
	}
	if !seen["a1"] || !seen["b1"] || seen["a2"] {
		t.Errorf("executed %v, want a1+b1 with a2 queued", got)
	}
}
