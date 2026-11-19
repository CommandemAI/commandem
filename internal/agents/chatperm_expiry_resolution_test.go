package agents

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// serve detaches its handlers. Observe the accepted connection's final Close
// (handle's last defer) so registry/journal cleanup finishes before test state
// is restored, and join the accept loop separately after closing the listener.
type expiryResolutionListener struct {
	net.Listener
	handlerClosed chan struct{}
}

func (l *expiryResolutionListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &expiryResolutionConn{UnixConn: c.(*net.UnixConn), done: l.handlerClosed}, nil
}

type expiryResolutionConn struct {
	*net.UnixConn
	done chan struct{}
	once sync.Once
}

func (c *expiryResolutionConn) Close() error {
	err := c.UnixConn.Close()
	c.once.Do(func() { close(c.done) })
	return err
}

func TestPermGateTerminalRetiresPresentedConfirm(t *testing.T) {
	for _, mode := range []string{"resolved_deny_control", "expired_deny"} {
		t.Run(mode, func(t *testing.T) {
			state := t.TempDir()
			t.Setenv("COMMANDEM_HOME", state)
			t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "synthetic-project:tab:2")
			const id = "synthetic-terminal-retirement"
			var mu sync.Mutex
			var events []ChatEvent
			presented := make(chan ChatEvent, 1)
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			g, err := newPermGate(func(e ChatEvent) {
				mu.Lock()
				events = append(events, e)
				mu.Unlock()
				if e.Event == "confirm" {
					presented <- e
					// Inspect the real registry before handle begins its wait.
					<-release
				}
			}, "synthetic-project", false)
			if err != nil {
				t.Fatal(err)
			}
			// Existing per-instance seam; production's zero remains five minutes.
			g.approvalTimeout = 20 * time.Millisecond
			handlerClosed := make(chan struct{})
			g.ln = &expiryResolutionListener{Listener: g.ln, handlerClosed: handlerClosed}
			ctx, cancel := context.WithCancel(context.Background())
			serveDone := make(chan struct{})
			go func() { g.serve(ctx); close(serveDone) }()
			var hook net.Conn
			waitClosed := func(ch <-chan struct{}, label string) {
				t.Helper()
				select {
				case <-ch:
				case <-time.After(2 * time.Second):
					t.Errorf("cleanup: %s did not finish", label)
				}
			}
			t.Cleanup(func() {
				unblock()
				cancel()
				g.close()
				if hook != nil {
					_ = hook.Close()
				}
				waitClosed(serveDone, "serve loop")
				if hook != nil {
					waitClosed(handlerClosed, "hook final cleanup")
				}
				interactionevents.FlushApprovalJournal()
			})

			// Retain the connection before writing so even an early write failure
			// follows the same joined cleanup path.
			hook, err = net.DialTimeout("unix", g.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := hook.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(hook, `{"tool_name":"Bash","tool_input":{"command":"printf synthetic"},"tool_use_id":"synthetic-terminal-retirement"}`+"\n"); err != nil {
				t.Fatal(err)
			}
			select {
			case event := <-presented:
				if event.ConfirmID != id || event.Tool != "Bash" {
					t.Fatalf("delivery: unexpected confirm id=%q tool=%q", event.ConfirmID, event.Tool)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("delivery: no real confirm")
			}
			if entry, ok, err := approvals.Get(id); err != nil || !ok || entry.Socket != g.sock || entry.PreferenceKey != "synthetic-project:tab:2" {
				t.Fatalf("delivery: real pending registry missing: ok=%v err=%v", ok, err)
			}
			if mode == "resolved_deny_control" {
				g.resolve(id, "deny", "synthetic control denial", "", "")
			}
			unblock()
			decision := readDecision(t, hook)
			if decision.Decision != "deny" {
				t.Errorf("decision: got %q, want deny", decision.Decision)
			}
			if trailing, err := io.ReadAll(hook); err != nil || len(trailing) != 0 {
				t.Fatalf("cleanup: hook did not reach clean EOF: bytes=%d err=%v", len(trailing), err)
			}
			waitClosed(handlerClosed, "hook final cleanup")
			if _, ok, err := approvals.Get(id); err != nil || ok {
				t.Errorf("cleanup: retired registry remains: present=%v err=%v", ok, err)
			}
			g.mu.Lock()
			_, pending := g.pending[id]
			_, shared := g.sharedPending[id]
			g.mu.Unlock()
			if pending || shared {
				t.Errorf("cleanup: pending=%v shared=%v", pending, shared)
			}
			if _, err := os.Stat(filepath.Join(state, "permissions.json")); !os.IsNotExist(err) {
				t.Errorf("authority: unexpected grant store or stat failure: %v", err)
			}

			interactionevents.FlushApprovalJournal()
			evidence, _ := interactionevents.Read(filepath.Join(state, "interaction_go.jsonl"))
			wantStage, wantOutcome, wantSource := "resolved", "deny", "desktop_chat"
			if mode == "expired_deny" {
				wantStage, wantOutcome, wantSource = "expired", "timeout", "timeout"
				if !strings.Contains(decision.Reason, "timed out") {
					t.Errorf("delivery: timeout reason missing: %q", decision.Reason)
				}
			}
			if len(evidence) != 3 || evidence[0].ApprovalID != id || evidence[0].Stage != "requested" ||
				evidence[1].ApprovalID != id || evidence[1].Stage != "presented" ||
				evidence[2].ApprovalID != id || evidence[2].Stage != wantStage ||
				evidence[2].Outcome != wantOutcome || evidence[2].Source != wantSource {
				t.Fatalf("delivery: expected requested/presented/%s(%s), got %+v", wantStage, wantOutcome, evidence)
			}
			mu.Lock()
			captured := append([]ChatEvent(nil), events...)
			mu.Unlock()
			confirms, retired, timeoutMessages := 0, 0, 0
			for _, event := range captured {
				if event.ConfirmID == id && event.Event == "confirm" {
					confirms++
				}
				if event.ConfirmID == id && event.Event == "confirm_resolved" {
					retired++
				}
				if event.Event == "message" && event.Text == "Waited 20ms for your answer. The request did not run. Ask again to start a new request." {
					timeoutMessages++
					if event.ConfirmID != id || event.ToolInput != "printf synthetic" {
						t.Errorf("timeout metadata: id=%q preview=%q", event.ConfirmID, event.ToolInput)
					}
				}
			}
			if confirms != 1 || (mode == "expired_deny" && timeoutMessages != 1) ||
				(mode == "resolved_deny_control" && timeoutMessages != 0) {
				t.Fatalf("delivery: confirms=%d timeout_messages=%d mode=%s", confirms, timeoutMessages, mode)
			}
			t.Logf("mode=%s decision=%s terminal=%s/%s confirm=%d confirm_resolved=%d registry_absent=true pending_absent=true grants_absent=true",
				mode, decision.Decision, wantStage, wantOutcome, confirms, retired)
			if retired != 1 {
				t.Errorf("retirement: presented request %q emitted %d matching confirm_resolved events, want exactly 1", id, retired)
			}
		})
	}
}
