package chattransport

import (
	"context"
	"io"
	"testing"
	"time"
)

func requireLeaseStatus(t *testing.T, ctx context.Context, wantManaged, wantAttached bool) {
	t.Helper()
	managed, attached := LeaseStatus(ctx)
	if managed != wantManaged || attached != wantAttached {
		t.Fatalf("actual callback lease managed=%t attached=%t, want managed=%t attached=%t", managed, attached, wantManaged, wantAttached)
	}
}

func TestSessionLeaseContextTracksActualAttachDetachAndReattach(t *testing.T) {
	callback := make(chan context.Context, 1)
	f := newTransportFixture(t, Limits{DetachedTTL: 5 * time.Second}, func(ctx context.Context, _ io.Reader, _ io.Writer) error {
		callback <- ctx
		<-ctx.Done()
		return ctx.Err()
	})
	a, first := f.attached()
	var original context.Context
	select {
	case original = <-callback:
	case <-f.ctx.Done():
		t.Fatal("actual authenticated attachment did not deliver callback context")
	}
	requireLeaseStatus(t, original, true, true)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, f.server, func(status Status) bool { return status.Detached && !status.Terminal }, "actual A link detached before reading callback lease")
	if original.Err() != nil {
		t.Fatal("detach canceled the live session callback")
	}
	requireLeaseStatus(t, original, true, false)
	f.model.set(first.Owner.PID, ProcessDead, "")
	b, next, err := f.dial(AttachOptions{ExpectedGeneration: first.Generation, Offset: first.Floor - 1})
	if err != nil {
		t.Fatal(err)
	}
	if next.Generation != first.Generation+1 || next.Owner == first.Owner {
		t.Fatalf("actual owner replacement receipt first=%+v next=%+v", first, next)
	}
	requireLeaseStatus(t, original, true, true)
	if f.calls() != 1 {
		t.Fatalf("replacement started %d callbacks, want the same callback", f.calls())
	}
	select {
	case <-callback:
		t.Fatal("replacement delivered a second callback context")
	default:
	}
	if err := b.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "same callback returned after explicit Stop") {
		t.FailNow()
	}
	requireLeaseStatus(t, original, true, false)
}

func TestSessionLeaseContextDoesNotBorrowAnotherSessionsAttachment(t *testing.T) {
	makeSession := func() (*transportFixture, *Client, context.Context) {
		seen := make(chan context.Context, 1)
		f := newTransportFixture(t, Limits{DetachedTTL: 5 * time.Second}, func(ctx context.Context, _ io.Reader, _ io.Writer) error {
			seen <- ctx
			<-ctx.Done()
			return ctx.Err()
		})
		client, _ := f.attached()
		select {
		case ctx := <-seen:
			return f, client, ctx
		case <-f.ctx.Done():
			t.Fatal("actual callback context not observed")
			return nil, nil, nil
		}
	}
	first, a, ctxA := makeSession()
	_, _, ctxB := makeSession()
	requireLeaseStatus(t, ctxA, true, true)
	requireLeaseStatus(t, ctxB, true, true)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	awaitStatus(t, first.server, func(status Status) bool { return status.Detached && !status.Terminal }, "first real session detached")
	requireLeaseStatus(t, ctxA, true, false)
	requireLeaseStatus(t, ctxB, true, true)
}

func TestSessionLeaseContextLeavesOrdinaryContextsUnmanaged(t *testing.T) {
	requireLeaseStatus(t, context.Background(), false, false)
	ctx, cancel := context.WithCancel(context.Background())
	requireLeaseStatus(t, ctx, false, false)
	cancel()
	requireLeaseStatus(t, ctx, false, false)
	requireLeaseStatus(t, nil, false, false)
}
