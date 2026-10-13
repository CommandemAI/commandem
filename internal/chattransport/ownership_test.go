package chattransport

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestUnsupportedLookupStateCannotAuthorizeTakeover(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	a, initial := f.attached()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "old owner detached")
	f.model.set(initial.Owner.PID, ProcessState(99), "")
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	expectProblem(t, err, ErrOwnerUnknown)
	if f.server.Status().Generation != initial.Generation || f.calls() != 1 {
		t.Fatal("unsupported state acquired ownership or restarted callback")
	}
}

func TestReusedOwnerPIDRequiresDifferentVerifiedBirth(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	a, initial := f.attached()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "old modeled owner detached")
	f.model.set(initial.Owner.PID, ProcessAlive, "verified-reused-model-birth")
	f.model.forceNext(initial.Owner.PID)
	b, next, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	if err != nil {
		t.Fatal(err)
	}
	f.synced(b, next)
	if next.Owner.PID != initial.Owner.PID || next.Owner.Birth == initial.Owner.Birth || next.Generation != initial.Generation+1 || f.calls() != 1 {
		t.Fatal("reused identity was conflated with the prior owner or callback")
	}
}

func TestDeathLookupMustRecheckGenerationAfterYield(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	a, initial := f.attached()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "old owner detached before yielded lookup")
	entered, release := make(chan struct{}), make(chan struct{})
	var once, releaseOnce sync.Once
	f.model.setHook(func(_ context.Context, pid int) (ProcessStatus, bool) {
		if pid != initial.Owner.PID {
			return ProcessStatus{}, false
		}
		blocked := false
		once.Do(func() { blocked = true; close(entered) })
		if blocked {
			<-release
		}
		return ProcessStatus{State: ProcessDead}, true
	})
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	type answer struct {
		client *Client
		info   AttachInfo
		err    error
	}
	result := make(chan answer, 1)
	go func() {
		client, info, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
		result <- answer{client, info, err}
	}()
	if !waitChannel(t, entered, "B reached actual previous-owner lookup outside lease lock") {
		t.FailNow()
	}
	c, winner, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	if err != nil {
		t.Fatal(err)
	}
	f.synced(c, winner)
	releaseOnce.Do(func() { close(release) })
	select {
	case loser := <-result:
		expectProblem(t, loser.err, ErrGeneration)
		if loser.client != nil {
			t.Fatal("stale yielded lookup returned a client lease")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("yielded lookup did not return")
	}
	status := f.server.Status()
	if status.Generation != winner.Generation || status.Owner != winner.Owner || status.Detached || status.Terminal || f.calls() != 1 {
		t.Fatal("stale death observation displaced the actual winner")
	}
}

func TestLookupTimeoutReturnsUncertaintyAndPreservesOwner(t *testing.T) {
	f := newTransportFixture(t, Limits{LookupTimeout: 50 * time.Millisecond}, idleSession)
	a, initial := f.attached()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "old owner detached")
	entered, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	deadlineSeen := make(chan time.Duration, 1)
	f.model.setHook(func(ctx context.Context, pid int) (ProcessStatus, bool) {
		if pid != initial.Owner.PID {
			return ProcessStatus{}, false
		}
		deadline, present := ctx.Deadline()
		if present {
			deadlineSeen <- time.Until(deadline)
		} else {
			deadlineSeen <- 0
		}
		close(entered)
		<-release // Deliberately ignores cancellation to test the bounded wrapper.
		close(returned)
		return ProcessStatus{State: ProcessDead}, true
	})
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		waitChannel(t, returned, "owned delayed lookup callback returned")
	})
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	expectProblem(t, err, ErrOwnerUnknown)
	if !waitChannel(t, entered, "actual finite owner lookup delivered") {
		t.FailNow()
	}
	select {
	case duration := <-deadlineSeen:
		if duration <= 0 || duration > 50*time.Millisecond {
			t.Fatalf("lookup lacked configured finite deadline: %v", duration)
		}
	default:
		t.Fatal("lookup deadline receipt missing")
	}
	if f.server.Status().Generation != initial.Generation || f.server.Status().Owner != initial.Owner {
		t.Fatal("timed-out late death proof changed the owner")
	}
	once.Do(func() { close(release) })
	if !waitChannel(t, returned, "late lookup callback explicitly joined") {
		t.FailNow()
	}
	if f.server.Status().Generation != initial.Generation {
		t.Fatal("late callback result acquired a lease")
	}
}

func TestStaleStopCannotKillWinningSameOwnerLease(t *testing.T) {
	inputs := make(chan string, 1)
	f := newTransportFixture(t, Limits{}, inputSession(inputs))
	a, initial := f.attached()
	f.synced(a, initial)
	f.model.forceNext(initial.Owner.PID)
	b, winner, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	if err != nil {
		t.Fatal(err)
	}
	f.synced(b, winner)
	if err := a.Stop(f.ctx); err == nil {
		t.Fatal("stale owner Stop succeeded")
	} else {
		expectProblem(t, err, ErrGeneration)
	}
	if _, err := b.Submit(f.ctx, 1, json.RawMessage(`{"proof":"winner-after-stale-stop"}`)); err != nil {
		t.Fatal(err)
	}
	nextInput(t, inputs, `{"proof":"winner-after-stale-stop"}`)
	status := f.server.Status()
	if status.Terminal || status.Detached || status.Owner != winner.Owner || status.Generation != winner.Generation {
		t.Fatal("old Stop killed the already-acquired new lease")
	}
}
