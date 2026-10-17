package chattransport

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// This runtime capability check also compiles against the preceding kernel.
// Missing EndpointDone is a missing bridge capability, not a violation of the
// earlier Done contract, which only promised a terminal session decision.
func TestEndpointOperationsReceiptSeparatesTerminalDecisionFromClosure(t *testing.T) {
	f := newTransportFixture(t, Limits{DetachedTTL: time.Minute},
		func(context.Context, io.Reader, io.Writer) error { return nil })
	endpoint, ok := any(f.server).(interface{ EndpointDone() <-chan struct{} })
	if !ok {
		t.Fatal("kernel lacks the separate endpoint-operations receipt required by the opt-in bridge")
	}
	if endpoint.EndpointDone() == nil {
		t.Fatal("endpoint-operations receipt is nil")
	}
	_, _ = f.attached()
	if !waitChannel(t, f.server.Done(), "actual callback terminal decision") ||
		!waitChannel(t, f.server.CallbackDone(), "actual callback return") {
		t.FailNow()
	}
	select {
	case <-endpoint.EndpointDone():
		t.Fatal("terminal callback decision substituted for endpoint closure")
	default:
	}
	descriptor := f.server.Descriptor()
	for _, path := range []string{descriptor.SocketPath, descriptor.CredentialPath} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("terminal fixture lost its still-owned endpoint: %v", err)
		}
	}
	// A successful raw connection distinguishes an actual live listener from
	// an inode left behind by an already-closed socket. It sends no credential.
	probe, err := net.DialTimeout("unix", descriptor.SocketPath, time.Second)
	if err != nil {
		t.Fatalf("terminal fixture listener already closed: %v", err)
	}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, endpoint.EndpointDone(), "actual endpoint closure operations") {
		t.FailNow()
	}
	// These are independent fixture observations, not guarantees inferred from
	// the receipt: Close retains replacement inodes and suppresses I/O errors.
	for _, path := range []string{descriptor.SocketPath, descriptor.CredentialPath} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unreplaced owned endpoint remains after Close: %v", err)
		}
	}
	probe, err = net.DialTimeout("unix", descriptor.SocketPath, time.Second)
	if err == nil {
		_ = probe.Close()
		t.Fatal("owned listener still accepted a connection after Close")
	}
}
