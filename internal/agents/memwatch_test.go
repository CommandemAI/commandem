package agents

import (
	"context"
	"os"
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
