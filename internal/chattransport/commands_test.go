package chattransport

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"
)

func nextInput(t *testing.T, inputs <-chan string, want string) {
	t.Helper()
	select {
	case got := <-inputs:
		if got != want {
			t.Fatalf("actual stable input %q, want%q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing stable session input receipt")
	}
}

func inputSession(inputs chan<- string) func(context.Context, io.Reader, io.Writer) error {
	return func(ctx context.Context, in io.Reader, _ io.Writer) error {
		scanner := bufio.NewScanner(in)
		for scanner.Scan() {
			select {
			case inputs <- scanner.Text():
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return scanner.Err()
	}
}

func TestAdmissionRetryConflictAndFloorCannotReplayCommands(t *testing.T) {
	inputs := make(chan string, 4)
	f := newTransportFixture(t, Limits{CommandHistory: 1}, inputSession(inputs))
	a, first := f.attached()
	f.synced(a, first)
	original, err := a.Submit(f.ctx, 1, json.RawMessage(`{"request":"original"}`))
	if err != nil || original.Duplicate || original.Digest == "" {
		t.Fatalf("original admission=%+v err=%v", original, err)
	}
	nextInput(t, inputs, `{"request":"original"}`)
	b, second := f.replaceDetached(a, first)
	f.synced(b, second)
	retry, err := b.Submit(f.ctx, 1, json.RawMessage(`{"request":"original"}`))
	if err != nil || !retry.Duplicate || retry.Digest != original.Digest {
		t.Fatalf("lost-ACK retry=%+v err=%v", retry, err)
	}
	_, err = b.Submit(f.ctx, 1, json.RawMessage(`{"request":"changed"}`))
	expectProblem(t, err, ErrConflict)
	_, err = b.Submit(f.ctx, 3, json.RawMessage(`{"request":"skip-ordinal"}`))
	expectProblem(t, err, ErrOrdinal)
	secondReceipt, err := b.Submit(f.ctx, 2, json.RawMessage(`{"request":"next"}`))
	if err != nil || secondReceipt.Duplicate {
		t.Fatalf("next admission=%+v err=%v", secondReceipt, err)
	}
	nextInput(t, inputs, `{"request":"next"}`)
	if f.server.Status().CommandFloor != 2 || f.server.Status().CommandHighWater != 2 {
		t.Fatal("history-cap eviction treatment was not delivered")
	}
	_, err = b.Submit(f.ctx, 1, json.RawMessage(`{"request":"original"}`))
	expectProblem(t, err, ErrCommandGap)
	if err := b.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "input consumer joined after Stop") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("retry/conflict/evicted command was forwarded again: %q", extra)
	default:
	}
}

func TestPendingAdmissionSurvivesDetachWithoutNewOrdinal(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	inputs := make(chan string, 3)
	f := newTransportFixture(t, Limits{CommandBytes: 1024, PendingCommands: 2}, func(ctx context.Context, in io.Reader, _ io.Writer) error {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return inputSession(inputs)(ctx, in, nil)
	})
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	a, initial := f.attached()
	f.synced(a, initial)
	original, err := a.Submit(f.ctx, 1, json.RawMessage(`{"request":"pending-original"}`))
	if err != nil || original.Duplicate {
		t.Fatalf("pending admission=%+v err=%v", original, err)
	}
	select {
	case <-inputs:
		t.Fatal("held Reader was not backpressured")
	default:
	}
	b, next := f.replaceDetached(a, initial)
	f.synced(b, next)
	retry, err := b.Submit(f.ctx, 1, json.RawMessage(`{"request":"pending-original"}`))
	if err != nil || !retry.Duplicate || retry.Digest != original.Digest {
		t.Fatalf("pending duplicate=%+v err=%v", retry, err)
	}
	if f.server.Status().CommandHighWater != 1 {
		t.Fatal("pending retry allocated a replacement ordinal")
	}
	once.Do(func() { close(release) })
	nextInput(t, inputs, `{"request":"pending-original"}`)
	if _, err := b.Submit(f.ctx, 2, json.RawMessage(`{"request":"ordered-next"}`)); err != nil {
		t.Fatal(err)
	}
	nextInput(t, inputs, `{"request":"ordered-next"}`)
	if err := b.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "pending reader joined") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("pending admission was forwarded twice: %q", extra)
	default:
	}
}

func TestBackpressuredInputKeepsStopResponsive(t *testing.T) {
	canceled := make(chan struct{})
	f := newTransportFixture(t, Limits{CommandBytes: 1024}, func(ctx context.Context, _ io.Reader, _ io.Writer) error {
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	})
	a, initial := f.attached()
	f.synced(a, initial)
	if _, err := a.Submit(f.ctx, 1, json.RawMessage(`{"request":"held-reader"}`)); err != nil {
		t.Fatal(err)
	}
	if f.server.Status().CommandHighWater != 1 {
		t.Fatal("backpressured command was not admitted")
	}
	if err := a.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, canceled, "Stop canceled callback with blocked input forwarder") {
		t.FailNow()
	}
	if !waitChannel(t, f.server.CallbackDone(), "blocked-reader callback exited") {
		t.FailNow()
	}
}

func TestInputBeforeSynchronizationIsRejected(t *testing.T) {
	inputs := make(chan string, 2)
	f := newTransportFixture(t, Limits{}, inputSession(inputs))
	a, initial := f.attached()
	_, err := a.Submit(f.ctx, 1, json.RawMessage(`{"request":"too-soon"}`))
	expectProblem(t, err, ErrNotSynced)
	if f.server.Status().CommandHighWater != 0 {
		t.Fatal("unsynchronized input consumed the ordinal budget")
	}
	f.synced(a, initial)
	if _, err := a.Submit(f.ctx, 1, json.RawMessage(`{"request":"after-sync"}`)); err != nil {
		t.Fatal(err)
	}
	nextInput(t, inputs, `{"request":"after-sync"}`)
	if err := a.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "synchronized reader joined") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("unsynchronized request reached callback: %q", extra)
	default:
	}
}

func TestMultilineAdmissionForwardsOneNDJSONLineAndRetainsRetryDigest(t *testing.T) {
	inputs := make(chan string, 3)
	f := newTransportFixture(t, Limits{}, inputSession(inputs))
	a, initial := f.attached()
	f.synced(a, initial)
	f.server.session.mu.Lock()
	link := f.server.session.current
	f.server.session.mu.Unlock()
	// Public Client.Submit's JSON encoder already compacts RawMessage. Use the
	// actual production admission helper to expose a multiline queue regression
	// that the outer encoder would hide, then read its real stable session pipe.
	pretty := json.RawMessage("{\n  \"request\": \"multiline\"\n}")
	first, err := f.server.session.submit(link, initial.Generation, 1, pretty)
	if err != nil || first.Duplicate {
		t.Fatalf("multiline admission=%+v err=%v", first, err)
	}
	nextInput(t, inputs, `{"request":"multiline"}`)
	retry, err := f.server.session.submit(link, initial.Generation, 1, pretty)
	if err != nil || !retry.Duplicate || retry.Digest != first.Digest {
		t.Fatalf("original multiline digest retry=%+v err=%v", retry, err)
	}
	// Forwarding compaction must not rewrite the admitted original-byte digest.
	// A different spelling of the same object is still a conflicting retry.
	_, err = f.server.session.submit(link, initial.Generation, 1, json.RawMessage(`{"request":"multiline"}`))
	expectProblem(t, err, ErrConflict)
	_, err = f.server.session.submit(link, initial.Generation, 1, json.RawMessage(`{"request":"changed"}`))
	expectProblem(t, err, ErrConflict)
	if _, err := f.server.session.submit(link, initial.Generation, 2, json.RawMessage(`{"request":"ordered-after"}`)); err != nil {
		t.Fatal(err)
	}
	nextInput(t, inputs, `{"request":"ordered-after"}`)
	if err := a.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "multiline input consumer joined") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("one multiline ordinal split into extra input or replay: %q", extra)
	default:
	}
}
