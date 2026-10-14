//go:build !windows

package agents

// Isolated behind !windows: every test here exercises the REAL Unix memory
// watchdog (watchMemory, escalateKill, ReadRSSKB reading actual process RSS,
// SIGTERM/SIGKILL escalation, process-group signaling) that memwatch_unix.go
// implements and memwatch_windows.go deliberately does not -- its stub
// WatchMemory/ReadRSSKB both state "not supported on Windows yet" (same
// honesty class as internal/process.Signal's Windows stub). This was found
// as a SECOND, previously-unlisted GOOS=windows vet failure in this same
// package while fixing lock_lease_release_test.go's syscall.Flock gap
// (docs/known-limitations.md's "four test packages" note did not name this
// file specifically, but internal/agents as a whole package is one of the
// four) -- go vet only surfaces a package's NEXT compile error once the
// prior one is fixed, so this was invisible until the flock fix landed.

import (
	"context"
	"errors"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestReadRSSKB(t *testing.T) {
	// Our own process should have a readable RSS.
	rss, err := ReadRSSKB(os.Getpid())
	if err != nil {
		t.Fatalf("ReadRSSKB for self: %v", err)
	}
	if rss <= 0 {
		t.Errorf("expected positive RSS, got %d", rss)
	}
}

func TestReadRSSKB_DeadPID(t *testing.T) {
	// A non-existent pid should error.
	_, err := ReadRSSKB(99999999)
	if err == nil {
		t.Error("expected error for dead pid")
	}
}

func TestWatchMemory_NoLimit(t *testing.T) {
	// limitMB=0 should be a no-op (returns immediately).
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	WatchMemory(ctx, os.Getpid(), 0, nil)
	// If it blocks, the test will time out.
}

func TestWatchMemory_NegativeLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	WatchMemory(ctx, os.Getpid(), -1, nil)
}

func TestWatchMemory_ContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		// Use a very high limit so it never triggers, then cancel.
		WatchMemory(ctx, os.Getpid(), 999999, nil)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("WatchMemory did not exit on context cancel")
	}
}

func TestWatchMemory_DeadProcess(t *testing.T) {
	// Watching a non-existent pid should return promptly (first poll
	// fails -> exit).
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		WatchMemory(ctx, 99999999, 1, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("WatchMemory did not exit for dead pid")
	}
}

// A process that keeps growing and ignores SIGTERM must be escalated to
// SIGKILL after the grace window, not abandoned.
func TestWatchMemoryEscalatesToSIGKILL(t *testing.T) {
	var mu sync.Mutex
	var signals []syscall.Signal
	kill := func(_ int, s syscall.Signal) error {
		mu.Lock()
		signals = append(signals, s)
		mu.Unlock()
		return nil
	}
	overLimit := func(int) (int64, error) { return 10 * 1024, nil } // 10MB, always alive

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		watchMemory(ctx, 1234, 1, nil, time.Millisecond, overLimit, kill, func(int) string { return "s" })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchMemory did not return")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(signals) < 2 || signals[0] != syscall.SIGTERM ||
		signals[len(signals)-1] != syscall.SIGKILL {
		t.Fatalf("want SIGTERM then SIGKILL; got %v", signals)
	}
}

// The mem-kill must target the process GROUP (-pid), so a worker's MCP/tool
// grandchildren are killed too rather than orphaned.
func TestWatchMemorySignalsProcessGroup(t *testing.T) {
	var mu sync.Mutex
	var pids []int
	kill := func(pid int, _ syscall.Signal) error {
		mu.Lock()
		pids = append(pids, pid)
		mu.Unlock()
		return nil
	}
	overLimit := func(int) (int64, error) { return 10 * 1024, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		watchMemory(ctx, 1234, 1, nil, time.Millisecond, overLimit, kill, func(int) string { return "s" })
		close(done)
	}()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(pids) == 0 {
		t.Fatal("expected a kill signal")
	}
	for _, p := range pids {
		if p != -1234 {
			t.Errorf("kill target = %d, want -1234 (the process group), else grandchildren orphan", p)
		}
	}
}

// A pid the OS reused (the original worker exited between polls) must NEVER be
// signaled -- the lstart guard catches it.
func TestWatchMemoryPidReuseNotSignaled(t *testing.T) {
	var mu sync.Mutex
	killed := false
	kill := func(int, syscall.Signal) error { mu.Lock(); killed = true; mu.Unlock(); return nil }
	overLimit := func(int) (int64, error) { return 10 * 1024, nil } // always "alive" + over
	// lstart changes after the first (start-time) read: the watched pid is now a
	// DIFFERENT process. First call returns the pinned value; later calls differ.
	var lc int
	lstart := func(int) string {
		mu.Lock()
		defer mu.Unlock()
		lc++
		if lc == 1 {
			return "original"
		}
		return "reused"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		watchMemory(ctx, 1234, 1, nil, time.Millisecond, overLimit, kill, lstart)
		close(done)
	}()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if killed {
		t.Fatal("must NOT signal a pid whose start-time changed (pid reused)")
	}
}

// A process that exits on SIGTERM must NOT receive a SIGKILL.
func TestWatchMemoryNoSIGKILLWhenTermWorks(t *testing.T) {
	var mu sync.Mutex
	var signals []syscall.Signal
	termed := false
	kill := func(_ int, s syscall.Signal) error {
		mu.Lock()
		signals = append(signals, s)
		if s == syscall.SIGTERM {
			termed = true
		}
		mu.Unlock()
		return nil
	}
	readRSS := func(int) (int64, error) {
		mu.Lock()
		defer mu.Unlock()
		if termed {
			return 0, errors.New("gone") // exited on SIGTERM
		}
		return 10 * 1024, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		watchMemory(ctx, 1234, 1, nil, time.Millisecond, readRSS, kill, func(int) string { return "s" })
		close(done)
	}()
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(signals) == 0 || signals[0] != syscall.SIGTERM {
		t.Fatalf("expected a SIGTERM; got %v", signals)
	}
	for _, s := range signals {
		if s == syscall.SIGKILL {
			t.Fatalf("must not SIGKILL a process that exited on SIGTERM; got %v", signals)
		}
	}
}
