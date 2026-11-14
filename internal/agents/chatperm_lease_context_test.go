package agents

import (
	"context"
	"io"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// This fixture runs the real authenticated transport Session callback, permGate
// socket handler and serialized hook decision. It never starts a provider. The
// emit barrier is BEFORE the existing per-gate timer starts, so actual detach or
// replacement is delivered before timeout, without changing a tier mid-request.
type approvalLeaseFixture struct {
	ctx     context.Context
	server  *chattransport.Server
	client  *chattransport.Client
	info    chattransport.AttachInfo
	gate    *permGate
	events  chan ChatEvent
	release func()
}

func newApprovalLeaseFixture(t *testing.T, managed bool, timeout time.Duration) *approvalLeaseFixture {
	t.Helper()
	if managed && runtime.GOOS != "darwin" {
		t.Skip("protected transport peer identity is currently Darwin only")
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	f := &approvalLeaseFixture{ctx: ctx, events: make(chan ChatEvent, 32)}
	continuePrompt := make(chan struct{})
	var once sync.Once
	f.release = func() { once.Do(func() { close(continuePrompt) }) }
	gate, err := newPermGate(func(event ChatEvent) {
		f.events <- event
		if event.Event == "confirm" {
			<-continuePrompt
		}
	}, "lease-context-fixture", false)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	f.gate = gate
	gate.approvalTimeout = timeout
	if gate.tier != AutonomyStandard {
		cancel()
		gate.close()
		t.Fatal("fixture must use the unchanged Standard tier")
	}
	serveDone := make(chan struct{})
	serveStarted := make(chan struct{})
	startGate := func(sessionCtx context.Context) {
		close(serveStarted)
		go func() { defer close(serveDone); gate.serve(sessionCtx) }()
	}
	var directory string
	t.Cleanup(func() {
		f.release()
		cancel()
		if f.client != nil {
			_ = f.client.Close()
		}
		if f.server != nil {
			_ = f.server.Close()
		}
		gate.close()
		if f.server != nil {
			select {
			case <-f.server.CallbackDone():
			case <-time.After(2 * time.Second):
				t.Error("actual managed callback did not return during owned cleanup")
			}
		}
		select {
		case <-serveStarted:
			select {
			case <-serveDone:
			case <-time.After(2 * time.Second):
				t.Error("actual permission listener did not return during owned cleanup")
			}
		default:
		}

		interactionevents.FlushApprovalJournal()
		if directory != "" {
			if err := os.RemoveAll(directory); err != nil {
				t.Error(err)
			}
		}
	})
	if !managed {
		startGate(ctx)
		return f
	}
	// Darwin Unix socket names must stay short; this directory is private and
	// ephemeral, separate from the fixture's ordinary approval support root.
	directory, err = os.MkdirTemp("/tmp", "ctlease-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	server, err := chattransport.NewServer(ctx, chattransport.Config{
		Directory: directory,
		Scope: chattransport.Scope{Namespace: "approval-lease", Project: "fixture", Tab: "tab:0",
			Provider: "claude", Account: "fixture", Home: "private-fixture", Privacy: "standard"},
		Limits: chattransport.Limits{DetachedTTL: 5 * time.Second},
		Session: func(sessionCtx context.Context, _ io.Reader, _ io.Writer) error {
			startGate(sessionCtx)
			close(started)
			<-sessionCtx.Done()
			gate.close()
			return sessionCtx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.server = server
	client, info, err := chattransport.Dial(ctx, server.Descriptor(), chattransport.AttachOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f.client, f.info = client, info
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("actual authenticated Session did not start the permission gate")
	}
	if server.Status().Detached || server.Status().Terminal {
		t.Fatal("actual initial attached session not healthy")
	}
	return f
}

func (f *approvalLeaseFixture) detach(t *testing.T) {
	t.Helper()
	if err := f.client.Close(); err != nil {
		t.Fatal(err)
	}
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		status := f.server.Status()
		if status.Terminal {
			t.Fatal("session ended before the actual detach treatment was observed")
		}
		if status.Detached {
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("actual transport link did not detach")
		case <-f.ctx.Done():
			t.Fatal("fixture context ended before detach was observed")
		}
	}
}

func (f *approvalLeaseFixture) reattach(t *testing.T) {
	t.Helper()
	client, info, err := chattransport.Dial(f.ctx, f.server.Descriptor(), chattransport.AttachOptions{
		ExpectedGeneration: f.info.Generation, Offset: f.info.Floor - 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if info.Generation != f.info.Generation+1 {
		_ = client.Close()
		t.Fatal("actual replacement generation did not advance once")
	}
	f.client, f.info = client, info
	if f.server.Status().Detached || f.server.Status().Terminal {
		t.Fatal("replacement did not acquire the current authenticated link")
	}
}

func TestPermGateManagedLeaseDetachedTimeoutExplainsNoAttachedApp(t *testing.T) {
	f := newApprovalLeaseFixture(t, true, time.Millisecond)
	conn := dialHook(t, f.gate, `{"tool_name":"Bash","tool_input":{"command":"echo detached-timeout"},"tool_use_id":"lease-detached"}`)
	defer conn.Close()
	confirm := waitConfirm(t, f.events)
	if confirm.ConfirmID != "lease-detached" {
		t.Fatal("wrong real prompt reached the emission barrier")
	}
	f.detach(t)
	f.release()
	decision := readDecision(t, conn)
	if decision.Decision != "deny" {
		t.Fatalf("detached pending prompt decision=%+v, want the existing fail-closed deny", decision)
	}
	if decision.Reason != "commandem: approval timed out with no attached app" {
		t.Fatalf("actual detached timeout needs an owner-specific reason; existing DENY was already correct: %+v", decision)
	}
	resolved := 0
	for {
		select {
		case event := <-f.events:
			if event.Event == "confirm_resolved" && event.ConfirmID == confirm.ConfirmID {
				resolved++
			}
		default:
			if resolved != 1 {
				t.Fatalf("matching terminal card retirements=%d, want exactly one", resolved)
			}
			return
		}
	}
}

func TestPermGateManagedLeaseAttachedTimeoutKeepsExistingDenial(t *testing.T) {
	f := newApprovalLeaseFixture(t, true, time.Millisecond)
	conn := dialHook(t, f.gate, `{"tool_name":"Bash","tool_input":{"command":"echo attached-timeout"},"tool_use_id":"lease-attached"}`)
	defer conn.Close()
	_ = waitConfirm(t, f.events)
	f.release()
	if decision := readDecision(t, conn); decision.Decision != "deny" || decision.Reason != "commandem: approval timed out" {
		t.Fatalf("attached five-minute policy (short fixture timer) changed: %+v", decision)
	}
}

func TestPermGateManagedLeaseReattachBeforeTimeoutSeesCurrentOwner(t *testing.T) {
	f := newApprovalLeaseFixture(t, true, time.Millisecond)
	conn := dialHook(t, f.gate, `{"tool_name":"Bash","tool_input":{"command":"echo reattached-timeout"},"tool_use_id":"lease-replaced"}`)
	defer conn.Close()
	_ = waitConfirm(t, f.events)
	f.detach(t)
	f.reattach(t)
	f.release()
	if decision := readDecision(t, conn); decision.Decision != "deny" || decision.Reason != "commandem: approval timed out" {
		t.Fatalf("timeout captured a stale detached lease instead of current replacement: %+v", decision)
	}
}

func TestPermGateUnmanagedLeaseTimeoutKeepsOrdinaryStdioDenial(t *testing.T) {
	f := newApprovalLeaseFixture(t, false, time.Millisecond)
	conn := dialHook(t, f.gate, `{"tool_name":"Bash","tool_input":{"command":"echo stdio-timeout"},"tool_use_id":"lease-stdio"}`)
	defer conn.Close()
	_ = waitConfirm(t, f.events)
	f.release()
	if decision := readDecision(t, conn); decision.Decision != "deny" || decision.Reason != "commandem: approval timed out" {
		t.Fatalf("ordinary transport-off timeout changed: %+v", decision)
	}
}

func TestPermGateManagedLeaseExplicitAnswerBeforeExpiryStillWins(t *testing.T) {
	f := newApprovalLeaseFixture(t, true, time.Second)
	conn := dialHook(t, f.gate, `{"tool_name":"Bash","tool_input":{"command":"echo explicit-answer"},"tool_use_id":"lease-answer"}`)
	defer conn.Close()
	confirm := waitConfirm(t, f.events)
	f.detach(t)
	f.reattach(t)
	f.gate.resolve(confirm.ConfirmID, "allow", "fixture explicit answer", "", "")
	f.release()
	if decision := readDecision(t, conn); decision.Decision != "allow" || decision.Reason != "fixture explicit answer" {
		t.Fatalf("current explicit approval before expiry was not preserved: %+v", decision)
	}
}
