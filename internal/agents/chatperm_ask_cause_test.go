package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

// Every policy-audit row that ends an asked call says why it was asked
// (2026-12-08): an ordinary workbench command was asked and then timed out,
// and policy_audit.jsonl kept only `kind=ask decision=deny reason="timed out"`,
// so the asking layer could not be named. The terminal row now carries the
// approval id, the layer that asked (approval_source and approval_reason),
// the classifier cause, and the always-allow pattern the card offered.
// Instrument only: no decision changes.
func TestPermGateTerminalAuditRowCarriesTheAskCause(t *testing.T) {
	for _, mode := range []string{"resolved_deny_control", "expired_deny"} {
		t.Run(mode, func(t *testing.T) {
			state := t.TempDir()
			t.Setenv("COMMANDEM_HOME", state)
			t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "synthetic-project:tab:3")
			const id = "synthetic-ask-cause"
			presented := make(chan ChatEvent, 1)
			release := make(chan struct{})
			g, err := newPermGate(func(e ChatEvent) {
				if e.Event == "confirm" {
					presented <- e
					<-release
				}
			}, "synthetic-project", false)
			if err != nil {
				t.Fatal(err)
			}
			g.approvalTimeout = 20 * time.Millisecond
			handlerClosed := make(chan struct{})
			g.ln = &expiryResolutionListener{Listener: g.ln, handlerClosed: handlerClosed}
			ctx, cancel := context.WithCancel(context.Background())
			serveDone := make(chan struct{})
			go func() { g.serve(ctx); close(serveDone) }()
			hook, err := net.DialTimeout("unix", g.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
				cancel()
				g.close()
				_ = hook.Close()
				<-serveDone
				interactionevents.FlushApprovalJournal()
			})
			_ = hook.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := io.WriteString(hook, `{"tool_name":"Bash","tool_input":{"command":"printf synthetic"},"tool_use_id":"`+id+`"}`+"\n"); err != nil {
				t.Fatal(err)
			}
			var card ChatEvent
			select {
			case card = <-presented:
			case <-time.After(2 * time.Second):
				t.Fatal("INVALID_INSTRUMENT: no confirm card was presented")
			}
			if mode == "resolved_deny_control" {
				g.resolve(id, "deny", "synthetic control denial", "", "")
			}
			close(release)
			if d := readDecision(t, hook); d.Decision != "deny" {
				t.Fatalf("decision %q, want deny", d.Decision)
			}
			_, _ = io.ReadAll(hook)
			select {
			case <-handlerClosed:
			case <-time.After(2 * time.Second):
				t.Fatal("handler did not finish")
			}

			f, err := os.Open(support.Path("policy_audit.jsonl"))
			if err != nil {
				t.Fatalf("INVALID_INSTRUMENT: no audit file: %v", err)
			}
			defer f.Close()
			var last *auditEntry
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			for sc.Scan() {
				var e auditEntry
				if json.Unmarshal(sc.Bytes(), &e) == nil && e.Tool == "Bash" && e.Decision == "deny" {
					last = &e
				}
			}
			if last == nil {
				t.Fatal("INVALID_INSTRUMENT: no terminal deny row was written")
			}
			if last.ID != id {
				t.Errorf("terminal row id %q, want %q", last.ID, id)
			}
			if last.ApprovalSource == "" || last.ApprovalSource != card.ApprovalSource {
				t.Errorf("terminal row names no asking layer: approval_source=%q (card %q)", last.ApprovalSource, card.ApprovalSource)
			}
			if last.ApprovalReason != card.ApprovalReason {
				t.Errorf("terminal row approval_reason=%q, card %q", last.ApprovalReason, card.ApprovalReason)
			}
			if last.Cause == "" {
				t.Errorf("terminal row names no classifier cause: %+v", *last)
			}
			want := map[string]string{"resolved_deny_control": ResolutionOwnerDecision, "expired_deny": ResolutionTimeout}[mode]
			if last.Resolution != want || last.Prompted == nil || !*last.Prompted {
				t.Errorf("terminal row resolution=%q prompted=%v, want %q and prompted", last.Resolution, last.Prompted, want)
			}
			if last.Pattern != card.Pattern {
				t.Errorf("terminal row pattern=%q, card offered %q", last.Pattern, card.Pattern)
			}
		})
	}
}
