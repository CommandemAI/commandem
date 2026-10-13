package chattransport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

type writeRequest struct {
	payload string
	entered chan struct{}
	result  chan error
}

func outputSession(requests <-chan writeRequest) func(context.Context, io.Reader, io.Writer) error {
	return func(ctx context.Context, _ io.Reader, out io.Writer) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case request := <-requests:
				close(request.entered)
				_, err := fmt.Fprintln(out, request.payload)
				request.result <- err
				if err != nil {
					return err
				}
			}
		}
	}
}

func emitRequest(t *testing.T, requests chan<- writeRequest, payload string) writeRequest {
	t.Helper()
	request := writeRequest{payload: payload, entered: make(chan struct{}), result: make(chan error, 1)}
	select {
	case requests <- request:
	case <-time.After(3 * time.Second):
		t.Fatal("fixture output request was not delivered")
	}
	if !waitChannel(t, request.entered, "callback entered actual writer") {
		t.FailNow()
	}
	return request
}

func waitWritten(t *testing.T, request writeRequest) {
	t.Helper()
	select {
	case err := <-request.result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("actual journal write did not finish")
	}
}

func TestSynchronizationFencesFixedAttachHighWater(t *testing.T) {
	requests := make(chan writeRequest, 2)
	f := newTransportFixture(t, Limits{}, outputSession(requests))
	a, first := f.attached()
	f.synced(a, first)
	waitWritten(t, emitRequest(t, requests, `{"event":"before-attach"}`))
	b, second := f.replaceDetached(a, first)
	if second.Barrier != 1 {
		t.Fatalf("attach barrier %d, want1", second.Barrier)
	}
	waitWritten(t, emitRequest(t, requests, `{"event":"after-attach"}`))
	if f.server.Status().HighWater != 2 {
		t.Fatal("post-attach event treatment missing")
	}
	if err := b.Synced(f.ctx, 2); err == nil {
		t.Fatal("current high-water replaced the fixed attach fence")
	} else {
		expectProblem(t, err, ErrNotSynced)
	}
	_, err := b.Submit(f.ctx, 1, json.RawMessage(`{"request":"before-fence"}`))
	expectProblem(t, err, ErrNotSynced)
	events, err := b.Events(f.ctx, 0, 1)
	if err != nil || len(events) != 1 || events[0].Sequence != 1 {
		t.Fatalf("fixed fence delivery events=%v err=%v", events, err)
	}
	if err := b.Synced(f.ctx, second.Barrier); err != nil {
		t.Fatal(err)
	}
	if !f.server.Status().Synced {
		t.Fatal("production lease did not synchronize")
	}
	if err := b.Ack(f.ctx, 2); err == nil {
		t.Fatal("ACK accepted an undelivered event")
	} else {
		expectProblem(t, err, ErrGap)
	}
	events, err = b.Events(f.ctx, 1, 1)
	if err != nil || len(events) != 1 || events[0].Sequence != 2 || string(events[0].Payload) != `{"event":"after-attach"}` {
		t.Fatalf("post-fence events=%v err=%v", events, err)
	}
	if err := b.Ack(f.ctx, 2); err != nil {
		t.Fatal(err)
	}
	if f.server.Status().Floor != 3 {
		t.Fatal("ACK did not release both retained events")
	}
}

func TestJournalBackpressureSurvivesDetachAndWinningAckUnblocks(t *testing.T) {
	requests := make(chan writeRequest, 2)
	f := newTransportFixture(t, Limits{EventBytes: 128, JournalBytes: 128, JournalEvents: 1}, outputSession(requests))
	a, first := f.attached()
	f.synced(a, first)
	waitWritten(t, emitRequest(t, requests, `{"event":"retained-first"}`))
	blocked := emitRequest(t, requests, `{"event":"blocked-second"}`)
	select {
	case err := <-blocked.result:
		t.Fatalf("journal cap did not backpressure writer: %v", err)
	default:
	}
	if f.server.Status().HighWater != 1 {
		t.Fatal("blocked output was dropped or bypassed journal cap")
	}
	b, second := f.replaceDetached(a, first)
	if err := b.Ack(f.ctx, 1); err == nil {
		t.Fatal("unsynchronized replacement freed journal")
	} else {
		expectProblem(t, err, ErrNotSynced)
	}
	events, err := b.Events(f.ctx, 0, 1)
	if err != nil || len(events) != 1 || string(events[0].Payload) != `{"event":"retained-first"}` {
		t.Fatalf("retained event receipt events=%v err=%v", events, err)
	}
	if err := b.Synced(f.ctx, second.Barrier); err != nil {
		t.Fatal(err)
	}
	if err := b.Ack(f.ctx, 1); err != nil {
		t.Fatal(err)
	}
	waitWritten(t, blocked)
	events, err = b.Events(f.ctx, 1, 1)
	if err != nil || len(events) != 1 || events[0].Sequence != 2 || string(events[0].Payload) != `{"event":"blocked-second"}` {
		t.Fatalf("unblocked event receipt events=%v err=%v", events, err)
	}
	if f.calls() != 1 {
		t.Fatal("backpressure detach restarted the callback")
	}
}

func TestAcknowledgedFloorGapAndStaleLeaseCannotEvict(t *testing.T) {
	requests := make(chan writeRequest, 1)
	f := newTransportFixture(t, Limits{}, outputSession(requests))
	a, first := f.attached()
	f.synced(a, first)
	waitWritten(t, emitRequest(t, requests, `{"event":"must-retain"}`))
	f.model.forceNext(first.Owner.PID)
	b, second, err := f.dial(AttachOptions{ExpectedGeneration: first.Generation})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Ack(f.ctx, 1); err == nil {
		t.Fatal("old lease ACK evicted winner's event")
	} else {
		expectProblem(t, err, ErrGeneration)
	}
	if f.server.Status().Floor != 1 {
		t.Fatal("stale lease changed journal floor")
	}
	f.synced(b, second)
	if err := b.Ack(f.ctx, 1); err != nil {
		t.Fatal(err)
	}
	if f.server.Status().Floor != 2 {
		t.Fatal("winning ACK treatment missing")
	}
	_, err = b.Events(f.ctx, 0, 1)
	expectProblem(t, err, ErrGap)
	_, _, err = f.dial(AttachOptions{ExpectedGeneration: second.Generation, Offset: 0})
	expectProblem(t, err, ErrGap)
	if f.server.Status().Generation != second.Generation {
		t.Fatal("gap attachment consumed a generation")
	}
	_, err = b.Events(f.ctx, 1, 0)
	expectProblem(t, err, ErrCapacity)
}

func TestStopUnblocksBackpressuredOutputAndJoinsCallback(t *testing.T) {
	requests := make(chan writeRequest, 2)
	f := newTransportFixture(t, Limits{EventBytes: 128, JournalBytes: 128, JournalEvents: 1}, outputSession(requests))
	a, initial := f.attached()
	f.synced(a, initial)
	waitWritten(t, emitRequest(t, requests, `{"event":"fills-cap"}`))
	blocked := emitRequest(t, requests, `{"event":"blocked"}`)
	select {
	case err := <-blocked.result:
		t.Fatalf("output was not backpressured: %v", err)
	default:
	}
	if err := a.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-blocked.result:
		expectProblem(t, err, ErrStopped)
	case <-time.After(3 * time.Second):
		t.Fatal("Stop failed to release blocked writer")
	}
	if !waitChannel(t, f.server.CallbackDone(), "blocked writer callback joined") {
		t.FailNow()
	}
	if f.server.Status().HighWater != 1 {
		t.Fatal("Stop reported blocked event as committed output")
	}
}

func TestAcceptedLiteralHTMLJSONRemainsDeliverableWithinFrameBudget(t *testing.T) {
	requests := make(chan writeRequest, 1)
	f := newTransportFixture(t, Limits{FrameBytes: 9500, CommandBytes: 1024, EventBytes: 1024, JournalBytes: 4096, JournalEvents: 4}, outputSession(requests))
	a, initial := f.attached()
	f.synced(a, initial)
	payload := `{"literal":"` + strings.Repeat("<>&", 300) + `"}`
	for i := 0; i < 4; i++ {
		waitWritten(t, emitRequest(t, requests, payload))
	}
	if f.server.Status().HighWater != 4 {
		t.Fatal("valid literal JSON was not admitted to the configured journal")
	}
	events, err := a.Events(f.ctx, 0, 4)
	if err != nil || len(events) != 4 {
		t.Fatalf("accepted events became undeliverable: count=%d err=%v", len(events), err)
	}
	for i, event := range events {
		if event.Sequence != uint64(i+1) || string(event.Payload) != payload {
			t.Fatal("literal output was altered or reordered")
		}
	}
	if err := a.Ack(f.ctx, 4); err != nil {
		t.Fatal(err)
	}
	if f.server.Status().Floor != 5 {
		t.Fatal("deliverable literal events could not release journal capacity")
	}
}
