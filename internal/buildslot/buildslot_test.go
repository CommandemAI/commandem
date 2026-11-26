package buildslot

import (
	"context"
	"testing"
	"time"
)

func TestDefaultSlotsRule(t *testing.T) {
	cases := []struct {
		m    Machine
		want int
	}{
		{Machine{RAMBytes: 128 << 30, PerfCores: 12}, 3}, // this Mac: 64 GB and 12 perf cores
		{Machine{RAMBytes: 128 << 30, PerfCores: 16}, 3}, // fake 16-core, 128 GB
		{Machine{RAMBytes: 128 << 30, PerfCores: 11}, 2}, // under 12 perf cores
		{Machine{RAMBytes: 32 << 30, PerfCores: 16}, 2},  // under 64 GB
		{Machine{RAMBytes: 16 << 30, PerfCores: 12}, 1},  // under 24 GB
		{Machine{RAMBytes: 24 << 30, PerfCores: 8}, 1},   // under 10 perf cores
		{Machine{RAMBytes: 24 << 30, PerfCores: 10}, 2},  // boundary is inclusive
		{Machine{}, 1}, // unknown is small
	}
	for _, c := range cases {
		if got := DefaultSlots(c.m); got != c.want {
			t.Errorf("DefaultSlots(%+v) = %d, want %d", c.m, got, c.want)
		}
	}
}

func TestResolvePrecedence(t *testing.T) {
	m := Machine{RAMBytes: 128 << 30, PerfCores: 12}
	t.Setenv("COMMANDEM_BUILD_SLOTS", "")
	if n, _ := Resolve(0, m); n != 3 {
		t.Fatalf("default = %d", n)
	}
	if n, _ := Resolve(3, m); n != 3 {
		t.Fatalf("pref = %d", n)
	}
	t.Setenv("COMMANDEM_BUILD_SLOTS", "1")
	if n, src := Resolve(3, m); n != 1 || src == "" {
		t.Fatalf("env = %d %q", n, src)
	}
}

// With N slots exactly N holders succeed concurrently; the next one waits
// (and is told) until a holder releases.
func TestAcquireBoundsConcurrency(t *testing.T) {
	for _, n := range []int{1, 2} {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		var held []*Held
		for i := 0; i < n; i++ {
			h, err := Acquire(context.Background(), n, "h", "cmd", nil)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, h)
		}
		st, _ := Status(n)
		busy := 0
		for _, s := range st {
			if s.Busy && s.Holder != nil && s.Holder.Label == "h" {
				busy++
			}
		}
		if busy != n {
			t.Fatalf("n=%d busy=%d status=%+v", n, busy, st)
		}

		waited := make(chan struct{}, 1)
		got := make(chan *Held, 1)
		go func() {
			h, _ := Acquire(context.Background(), n, "w", "cmd", func([]SlotState) { waited <- struct{}{} })
			got <- h
		}()
		select {
		case <-waited:
		case <-time.After(3 * time.Second):
			t.Fatalf("n=%d: waiter was never told all slots are busy", n)
		}
		select {
		case <-got:
			t.Fatalf("n=%d: acquired beyond the limit", n)
		case <-time.After(400 * time.Millisecond):
		}
		held[0].Release()
		select {
		case h := <-got:
			if h == nil {
				t.Fatal("waiter failed")
			}
			h.Release()
		case <-time.After(3 * time.Second):
			t.Fatalf("n=%d: waiter never acquired after release", n)
		}
		for _, h := range held[1:] {
			h.Release()
		}
		if st, _ := Status(n); st[0].Busy {
			t.Fatalf("slot still busy after release: %+v", st)
		}
	}
}

func TestAcquireHonorsContext(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	h, _ := Acquire(context.Background(), 1, "a", "c", nil)
	defer h.Release()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := Acquire(ctx, 1, "b", "c", nil); err == nil {
		t.Fatal("expected context error")
	}
}
