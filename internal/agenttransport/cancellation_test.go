package agenttransport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// sendSelectionBarrierContext gates select operand evaluation, not production
// code. Once Done returns, the real send select has both acknowledgement and
// stopping ready. No child, pipe, writer or provider participates in this test.
type sendSelectionBarrierContext struct {
	context.Context
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (c *sendSelectionBarrierContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	select {
	case <-c.release:
	case <-c.Context.Done():
	}
	return c.Context.Done()
}

// This is a synthetic schedule control, not proof that a real pipe produces
// this acknowledgement or that a remote operation stopped. Go randomizes the
// two ready select arms; 64 identical readiness setups expose either choice
// without sleeps. A missing violation in an unchanged baseline is inconclusive.
func TestSendAcknowledgementPreservesPublishedCancellationCause(t *testing.T) {
	const attempts = 64
	bound, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ackOverrides := 0
	for attempt := 0; attempt < attempts; attempt++ {
		err := syntheticReadyAcknowledgement(t, bound)
		if errors.Is(err, context.Canceled) {
			continue
		}
		if !errors.Is(err, os.ErrClosed) {
			t.Fatalf("invalid synthetic schedule outcome at attempt %d: %v", attempt, err)
		}
		ackOverrides++
	}
	t.Logf("synthetic_ready_schedules=%d completed=%d cancellation_outcomes=%d acknowledgement_overrides=%d synthetic_child_launches=0", attempts, attempts, attempts-ackOverrides, ackOverrides)
	if ackOverrides != 0 {
		t.Fatalf("published cancellation cause overwritten by synthetic closed acknowledgement in %d/%d ready schedules", ackOverrides, attempts)
	}
}

func syntheticReadyAcknowledgement(t *testing.T, bound context.Context) error {
	t.Helper()
	ctx, cancel := context.WithCancel(bound)
	gated := &sendSelectionBarrierContext{Context: ctx, entered: make(chan struct{}), release: make(chan struct{})}
	limits, err := (Limits{}).normalized()
	if err != nil {
		cancel()
		t.Fatal("invalid synthetic limits", err)
	}
	c := &Conn{limits: limits, writes: make(chan writeJob, 1), stopping: make(chan struct{})}
	returned := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		returned <- c.send(gated, Frame{Method: "fixture/synthetic-ack", Params: json.RawMessage(`{}`)})
	}()
	defer func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Error("invalid synthetic schedule: send goroutine did not close")
		}
	}()
	var job writeJob
	select {
	case job = <-c.writes:
	case <-bound.Done():
		t.Fatal("invalid synthetic schedule: actual send did not enqueue before bound")
	}
	select {
	case <-gated.entered:
	case <-bound.Done():
		t.Fatal("invalid synthetic schedule: select operand barrier not reached")
	}
	if job.ctx != gated || cap(job.ack) != 1 || len(job.raw) == 0 || job.raw[len(job.raw)-1] != '\n' {
		t.Fatal("invalid synthetic schedule: queued job was not the actual framed send")
	}
	frame, err := DecodeFrame(job.raw[:len(job.raw)-1], limits.MaxFrameBytes)
	if err != nil || frame.Method != "fixture/synthetic-ack" || string(frame.Params) != `{}` {
		t.Fatal("invalid synthetic schedule: actual send frame mismatch", err)
	}
	c.mu.Lock()
	c.cause = context.Canceled
	close(c.stopping)
	c.mu.Unlock()
	select {
	case job.ack <- os.ErrClosed:
	default:
		t.Fatal("invalid synthetic schedule: acknowledgement was not available")
	}
	select {
	case <-c.stopping:
	default:
		t.Fatal("invalid synthetic schedule: stopping was not ready")
	}
	if len(job.ack) != 1 {
		t.Fatal("invalid synthetic schedule: acknowledgement not ready before barrier release")
	}
	close(gated.release)
	select {
	case err := <-returned:
		return err
	case <-bound.Done():
		t.Fatal("invalid synthetic schedule: actual send did not return before bound")
		return nil
	}
}
