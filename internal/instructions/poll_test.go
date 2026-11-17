package instructions

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The poller runs at most once per gap, never overlaps itself, and counts a
// slow pass without shortening the gap.
func TestPollerHonorsMinimumGap(t *testing.T) {
	var runs int32
	p := &Poller{Gap: time.Minute, Run: func() { atomic.AddInt32(&runs, 1) }}
	t0 := time.Unix(1000, 0)
	if !p.Tick(t0) {
		t.Fatalf("first tick must run")
	}
	if p.Tick(t0.Add(59 * time.Second)) {
		t.Fatalf("tick inside the gap must not run")
	}
	if !p.Tick(t0.Add(61 * time.Second)) {
		t.Fatalf("tick after the gap must run")
	}
	if atomic.LoadInt32(&runs) != 2 {
		t.Fatalf("runs = %d, want 2", runs)
	}
}

func TestPollerNeverOverlaps(t *testing.T) {
	var live, peak int32
	release := make(chan struct{})
	p := &Poller{Gap: 0, Run: func() {
		n := atomic.AddInt32(&live, 1)
		if n > atomic.LoadInt32(&peak) {
			atomic.StoreInt32(&peak, n)
		}
		<-release
		atomic.AddInt32(&live, -1)
	}}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p.Tick(time.Now()) }()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if peak != 1 {
		t.Fatalf("overlapping runs: peak %d", peak)
	}
}
