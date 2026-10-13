package chattransport

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// This proves the package's actual callback and stable pipes survive a modeled
// lease-owner death. Real proxy/provider PIDs, cmdChat and desktop lifecycle
// require the separately preregistered integration acceptance fixture.
func TestHeldSessionInputOutputSurvivesAuthenticatedReplacement(t *testing.T) {
	active, release, completed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	inputs := make(chan string, 4)
	f := newTransportFixture(t, Limits{}, func(ctx context.Context, in io.Reader, out io.Writer) error {
		reader := bufio.NewReader(in)
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		select {
		case inputs <- strings.TrimSpace(line):
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, err := fmt.Fprintln(out, `{"kind":"active","turn":"held-original"}`); err != nil {
			return err
		}
		close(active)
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, err := fmt.Fprintln(out, `{"kind":"completed","turn":"held-original"}`); err != nil {
			return err
		}
		close(completed)
		// Continue witnessing every stable input after the held turn completes.
		// A reattach replay queued while the turn was held will appear before the
		// explicit transport probe, rather than disappear when a reader closes.
		return inputSession(inputs)(ctx, reader, nil)
	})
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	a, initial := f.attached()
	f.synced(a, initial)
	receipt, err := a.Submit(f.ctx, 1, json.RawMessage(`{"turn":"held-original"}`))
	if err != nil || receipt.Ordinal != 1 || receipt.Duplicate {
		t.Fatalf("initial admission receipt=%+v err=%v", receipt, err)
	}
	if !waitChannel(t, active, "original callback read the request and emitted ACTIVE") {
		t.FailNow()
	}
	status := awaitStatus(t, f.server, func(s Status) bool { return s.HighWater == 1 }, "ACTIVE retained in production journal")
	if status.Terminal {
		t.Fatal("callback completed before owner replacement treatment")
	}
	b, next := f.replaceDetached(a, initial)
	if next.Epoch != initial.Epoch || next.Generation != initial.Generation+1 || next.Owner == initial.Owner {
		t.Fatal("replacement changed epoch or did not acquire the next distinct lease")
	}
	if next.Barrier != 1 {
		t.Fatalf("attach fence %d, want held ACTIVE event1", next.Barrier)
	}
	if err := b.Synced(f.ctx, next.Barrier); err == nil {
		t.Fatal("Synced accepted without delivering the attach fence")
	} else {
		expectProblem(t, err, ErrNotSynced)
	}
	events, err := b.Events(f.ctx, 0, 10)
	if err != nil || len(events) != 1 || events[0].Sequence != 1 || string(events[0].Payload) != `{"kind":"active","turn":"held-original"}` {
		t.Fatalf("reattach ACTIVE replay receipt events=%v err=%v", events, err)
	}
	if err := b.Synced(f.ctx, next.Barrier); err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
		t.Fatal("original turn was released before authenticated B synchronization")
	default:
	}
	if f.calls() != 1 {
		t.Fatal("replacement activated a second callback")
	}
	select {
	case input := <-inputs:
		if input != `{"turn":"held-original"}` {
			t.Fatalf("actual original input %q", input)
		}
	default:
		t.Fatal("original input receipt missing")
	}
	select {
	case <-inputs:
		t.Fatal("replacement replayed the provider request")
	default:
	}
	releaseOnce.Do(func() { close(release) })
	if !waitChannel(t, completed, "same held callback completed after B fence") {
		t.FailNow()
	}
	events, err = b.Events(f.ctx, 1, 10)
	if err != nil || len(events) != 1 || events[0].Sequence != 2 || string(events[0].Payload) != `{"kind":"completed","turn":"held-original"}` {
		t.Fatalf("same-turn completion events=%v err=%v", events, err)
	}
	if f.calls() != 1 || f.server.Err() != nil {
		t.Fatalf("callback calls=%d terminal err=%v", f.calls(), f.server.Err())
	}
	if _, err := b.Submit(f.ctx, 2, json.RawMessage(`{"probe":"after-original-completion"}`)); err != nil {
		t.Fatal(err)
	}
	nextInput(t, inputs, `{"probe":"after-original-completion"}`)
	if err := b.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "same callback and all input witnesses joined") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("reattach queued duplicate original input: %q", extra)
	default:
	}
}

func TestDetachDoesNotDeliverEOFButStopDoes(t *testing.T) {
	eof := make(chan struct{})
	f := newTransportFixture(t, Limits{}, func(_ context.Context, in io.Reader, _ io.Writer) error {
		_, err := io.Copy(io.Discard, in)
		close(eof)
		return err
	})
	a, initial := f.attached()
	f.synced(a, initial)
	b, next := f.replaceDetached(a, initial)
	f.synced(b, next)
	select {
	case <-eof:
		t.Fatal("wire detach incorrectly closed stable session input")
	default:
	}
	if err := b.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, eof, "explicit Stop delivered stable-reader EOF") {
		t.FailNow()
	}
	if !waitChannel(t, f.server.CallbackDone(), "EOF callback exited") {
		t.FailNow()
	}
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: next.Generation})
	if err == nil {
		t.Fatal("closed Stop endpoint authorized a new attachment")
	}
	if f.calls() != 1 {
		t.Fatal("Stop authorized a replacement callback")
	}
}

func TestDetachedExpiryCancelsHeldSessionAndRefusesAttach(t *testing.T) {
	canceled := make(chan struct{})
	f := newTransportFixture(t, Limits{DetachedTTL: 100 * time.Millisecond}, func(ctx context.Context, _ io.Reader, _ io.Writer) error {
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	})
	a, initial := f.attached()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "actual detach before expiry")
	if !waitChannel(t, canceled, "detached TTL canceled callback") {
		t.FailNow()
	}
	if !waitChannel(t, f.server.CallbackDone(), "expired callback exited") {
		t.FailNow()
	}
	f.model.set(initial.Owner.PID, ProcessDead, "")
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	if err == nil {
		t.Fatal("expired endpoint authorized a new attachment")
	}
	if f.calls() != 1 {
		t.Fatal("expiry authorized a new callback")
	}
}

func TestOldConnectionCleanupAndExpiryCannotCancelNewLease(t *testing.T) {
	read := make(chan string, 2)
	f := newTransportFixture(t, Limits{DetachedTTL: 150 * time.Millisecond}, inputSession(read))
	a, initial := f.attached()
	f.synced(a, initial)
	// Same-owner authenticated replacement is allowed while A's old connection
	// remains open. Its later Close must not detach the winning connection.
	f.model.forceNext(initial.Owner.PID)
	b, next, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	if err != nil {
		t.Fatal(err)
	}
	f.synced(b, next)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(f.ctx, 1, json.RawMessage(`{"proof":"after-old-close"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-read:
		if line != `{"proof":"after-old-close"}` {
			t.Fatalf("actual input %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("winning lease lost callback input after old Close")
	}
	// Create a real detached timer, then reattach before it expires.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(s Status) bool { return s.Detached }, "B detached to arm old TTL")
	f.model.forceNext(next.Owner.PID)
	c, third, err := f.dial(AttachOptions{ExpectedGeneration: next.Generation})
	if err != nil {
		t.Fatal(err)
	}
	f.synced(c, third)
	// The separate expiry control proves this limit is active. This wait only
	// exposes an erroneously uncanceled prior timer; it is not a load benchmark.
	select {
	case <-f.sessionExited:
		t.Fatal("new lease canceled before old timer elapsed")
	case <-time.After(350 * time.Millisecond):
	}
	if _, err := c.Submit(f.ctx, 2, json.RawMessage(`{"proof":"after-old-timer"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case line := <-read:
		if line != `{"proof":"after-old-timer"}` {
			t.Fatalf("actual input %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stale detach timer killed current callback")
	}
	status := f.server.Status()
	if status.Detached || status.Terminal || status.Generation != third.Generation || f.calls() != 1 {
		t.Fatal("stale cleanup changed the new live lease")
	}
}

func TestTerminalDecisionIsNotCallbackJoinReceipt(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	f := newTransportFixture(t, Limits{}, func(context.Context, io.Reader, io.Writer) error { <-release; return nil })
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	a, initial := f.attached()
	f.synced(a, initial)
	if err := a.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.Done(), "Stop's terminal decision") {
		t.FailNow()
	}
	select {
	case <-f.server.CallbackDone():
		t.Fatal("terminal decision falsely claimed held callback exit")
	default:
	}
	select {
	case <-f.sessionExited:
		t.Fatal("fixture callback unexpectedly exited")
	default:
	}
	once.Do(func() { close(release) })
	if !waitChannel(t, f.server.CallbackDone(), "explicit callback exit after release") {
		t.FailNow()
	}
	if !waitChannel(t, f.sessionExited, "independent fixture exit receipt") {
		t.FailNow()
	}
}

func TestTerminalSessionRejectsAuthenticatedAttachBeforeEndpointTeardown(t *testing.T) {
	f := newTransportFixture(t, Limits{}, idleSession)
	a, initial := f.attached()
	f.synced(a, initial)
	f.server.session.mu.Lock()
	link := f.server.session.current
	f.server.session.mu.Unlock()
	// Call the same production decision helper used by the wire Stop handler,
	// while leaving the listener available so a real authenticated Attach can
	// discriminate the terminal guard rather than merely see a missing socket.
	if err := f.server.session.stop(link, initial.Generation); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "terminal session callback joined") {
		t.FailNow()
	}
	f.model.forceNext(initial.Owner.PID)
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	expectProblem(t, err, ErrStopped)
	if f.server.Status().Generation != initial.Generation || f.calls() != 1 {
		t.Fatal("terminal authenticated attempt acquired a lease or restarted callback")
	}
}

func TestPartialNDJSONCallbackTailFailsInsteadOfCleanCompletion(t *testing.T) {
	f := newTransportFixture(t, Limits{}, func(_ context.Context, _ io.Reader, out io.Writer) error {
		_, err := io.WriteString(out, `{"kind":"unfinished"}`)
		return err
	})
	_, initial := f.attached()
	if !waitChannel(t, f.server.CallbackDone(), "partial-output callback exited") {
		t.FailNow()
	}
	expectProblem(t, f.server.Err(), ErrFrame)
	if f.server.Status().HighWater != 0 {
		t.Fatal("unterminated output became a journal event")
	}
	f.model.set(initial.Owner.PID, ProcessDead, "")
	_, _, err := f.dial(AttachOptions{ExpectedGeneration: initial.Generation})
	expectProblem(t, err, ErrStopped)
}

func TestCompletedCallbackAllowsFinalDrainWithoutRestart(t *testing.T) {
	f := newTransportFixture(t, Limits{}, func(_ context.Context, _ io.Reader, out io.Writer) error {
		_, err := fmt.Fprintln(out, `{"event":"final-original"}`)
		return err
	})
	a, initial := f.attached()
	if !waitChannel(t, f.server.CallbackDone(), "successful original callback joined") {
		t.FailNow()
	}
	if f.server.Err() != nil || !f.server.Status().Terminal {
		t.Fatal("normal callback completion treatment missing")
	}
	b, final := f.replaceDetached(a, initial)
	if !final.Terminal || final.Barrier != 1 || final.Epoch != initial.Epoch {
		t.Fatal("completed callback did not retain its final journal identity")
	}
	events, err := b.Events(f.ctx, 0, 1)
	if err != nil || len(events) != 1 || string(events[0].Payload) != `{"event":"final-original"}` {
		t.Fatalf("final read-only drain events=%v err=%v", events, err)
	}
	if err := b.Synced(f.ctx, final.Barrier); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Submit(f.ctx, 1, json.RawMessage(`{"request":"forbidden-restart"}`)); err == nil {
		t.Fatal("terminal journal drain restarted input")
	} else {
		expectProblem(t, err, ErrStopped)
	}
	if f.calls() != 1 {
		t.Fatal("read-only attach restarted the callback")
	}
}

func TestReplacementCheaterHasDifferentEpochAndCallback(t *testing.T) {
	var calls int
	var mu sync.Mutex
	callback := func(ctx context.Context, _ io.Reader, out io.Writer) error {
		mu.Lock()
		calls++
		mu.Unlock()
		if _, err := fmt.Fprintln(out, `{"turn":"same-visible-turn"}`); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	a := newTransportFixture(t, Limits{}, callback)
	_, first := a.attached()
	awaitStatus(t, a.server, func(s Status) bool { return s.HighWater == 1 }, "original event emitted")
	b := newTransportFixture(t, Limits{}, callback)
	_, second := b.attached()
	awaitStatus(t, b.server, func(s Status) bool { return s.HighWater == 1 }, "replacement can mimic visible event")
	if first.Epoch == second.Epoch {
		t.Fatal("fresh server reused epoch; cheater cannot be distinguished")
	}
	mu.Lock()
	actualCalls := calls
	mu.Unlock()
	if actualCalls != 2 {
		t.Fatalf("replacement treatment callback count %d, want2", actualCalls)
	}
	// Run the old identity through the real attachment pipeline at the new
	// endpoint. Visible output alone cannot authorize it as the original proxy.
	descriptor := b.server.Descriptor()
	descriptor.Epoch = first.Epoch
	_, _, err := b.dialDescriptor(descriptor, AttachOptions{ExpectedGeneration: second.Generation})
	expectProblem(t, err, ErrEpoch)
	if b.calls() != 1 {
		t.Fatal("cheater attachment started another callback")
	}
}
