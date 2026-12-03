package buildslot

import (
	"context"
	"testing"
	"time"
)

// A session that holds a slot, or waits behind a full queue, is reported as
// active so the Admiral reads a long build as work and not as silence.
func TestActiveSessionsHolderAndWaiter(t *testing.T) {
	isolate(t)
	one := func() int { return 1 }
	held, err := tryFor(t, Request{N: one, Label: "build", Session: "holder-session"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if h, err := AcquireWith(ctx, Request{N: one, Label: "test", Session: "waiter-session"}); err == nil {
			h.Release()
		}
	}()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(3 * time.Second)
	var got map[string]bool
	for time.Now().Before(deadline) {
		if got = ActiveSessions(1); got["holder-session"] && got["waiter-session"] {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !got["holder-session"] || !got["waiter-session"] || got["other"] {
		t.Fatalf("ActiveSessions = %v, want holder and waiter", got)
	}
}

func TestActiveSessionsFastHolder(t *testing.T) {
	isolate(t)
	held, err := tryFor(t, Request{N: func() int { return 1 }, Fast: true, Label: "fixture", Session: "fast-session"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(held.Release)
	if !ActiveSessions(1)["fast-session"] {
		t.Error("fast slot holder's session is missing from active sessions")
	}
	held.Release()
	if ActiveSessions(1)["fast-session"] {
		t.Error("released fast slot holder still appears active")
	}
}
