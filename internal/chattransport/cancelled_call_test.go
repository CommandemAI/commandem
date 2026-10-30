package chattransport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

type submissionReadWitness struct {
	io.Reader
	once sync.Once
	read chan struct{}
}

func (r *submissionReadWitness) Read(p []byte) (int, error) {
	r.once.Do(func() { close(r.read) })
	return r.Reader.Read(p)
}

// A real Client.call can lose its channel on cancellation. A later Stop
// method invocation is consequently not proof that the server stopped.
func TestCancelledRPCDoesNotConfirmRemoteStop(t *testing.T) {
	f := newTransportFixture(t, Limits{DetachedTTL: time.Hour}, idleSession)
	client, info := f.attached()
	f.synced(client, info)
	read := make(chan struct{})
	client.mu.Lock()
	client.reader = bufio.NewReader(&submissionReadWitness{Reader: client.reader, read: read})
	client.mu.Unlock()
	f.server.session.mu.Lock()
	var unlock sync.Once
	defer unlock.Do(f.server.session.mu.Unlock)
	rpcCtx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := client.Events(rpcCtx, 0, 1); done <- err }()
	select {
	case <-read: // Actual request write returned; actual response read is blocked.
	case <-time.After(3 * time.Second):
		t.Fatal("actual blocked RPC read witness missing")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled actual RPC returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled actual RPC did not join")
	}
	select {
	case <-client.closed:
	default:
		t.Fatal("cancelled actual call did not close its client")
	}
	unlock.Do(f.server.session.mu.Unlock)
	stopCtx, stopCancel := context.WithTimeout(f.ctx, time.Second)
	defer stopCancel()
	expectProblem(t, client.Stop(stopCtx), ErrStopped)
	select {
	case <-f.server.Done():
		t.Fatal("closed-client Stop falsely terminated the actual server")
	default:
	}
}
