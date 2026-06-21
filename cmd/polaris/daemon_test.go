package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/snapshot"
)

// TestRunNotifyWatcher_RespectsContextCancellation verifies that
// runNotifyWatcher returns promptly when its context is cancelled.
func TestRunNotifyWatcher_RespectsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	// started fires when the watcher takes its initial snapshot -- a
	// deterministic "it's running" signal instead of a fixed sleep that
	// could pass while masking a synchronous-start regression (or flake
	// on a loaded machine).
	started := make(chan struct{}, 1)
	fetcher := func(ctx context.Context) (*snapshot.Snapshot, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		return &snapshot.Snapshot{}, nil
	}
	sender := func(proj, reason string) error {
		return nil
	}

	done := make(chan int, 1)
	go func() {
		done <- runNotifyWatcher(ctx, 100*time.Millisecond, fetcher, sender)
	}()

	<-started // the watcher has started and taken its initial snapshot
	cancel()

	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("runNotifyWatcher returned %d, want 0", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runNotifyWatcher did not return after context cancellation")
	}
}

// TestBuildWebServer_ReturnsValidServer verifies that buildWebServer
// creates an *http.Server with the expected address and a non-nil
// handler.
func TestBuildWebServer_ReturnsValidServer(t *testing.T) {
	srv, err := buildWebServer("127.0.0.1:0", "test-token", "/usr/bin/true", 5*time.Second, false)
	if err != nil {
		t.Fatalf("buildWebServer returned error: %v", err)
	}
	if srv == nil {
		t.Fatal("buildWebServer returned nil server")
	}
	if srv.Addr != "127.0.0.1:0" {
		t.Errorf("server addr = %q, want %q", srv.Addr, "127.0.0.1:0")
	}
	if srv.Handler == nil {
		t.Error("server handler is nil")
	}
	if srv.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", srv.ReadHeaderTimeout)
	}
}

// TestBuildWebServer_ServesHealthz verifies that the server returned
// by buildWebServer responds to /healthz without authentication.
func TestBuildWebServer_ServesHealthz(t *testing.T) {
	srv, err := buildWebServer("127.0.0.1:0", "secret", "/usr/bin/true", 5*time.Second, false)
	if err != nil {
		t.Fatalf("buildWebServer: %v", err)
	}

	// Use httptest-style request against the handler directly.
	req, _ := http.NewRequest("GET", "/healthz", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	w := &statusRecorder{code: 0, header: http.Header{}}
	srv.Handler.ServeHTTP(w, req)

	if w.code != http.StatusNoContent {
		t.Errorf("/healthz status = %d, want %d", w.code, http.StatusNoContent)
	}
}

// statusRecorder is a minimal ResponseWriter for inline handler tests.
type statusRecorder struct {
	code   int
	header http.Header
}

func (r *statusRecorder) Header() http.Header         { return r.header }
func (r *statusRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *statusRecorder) WriteHeader(code int)        { r.code = code }
