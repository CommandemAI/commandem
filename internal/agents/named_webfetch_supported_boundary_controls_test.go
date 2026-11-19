package agents

// Source-only follow-up controls. Claude uses its actual settings and socket
// handler; Local proves unsupported receiving, never a fictional fetch route.
import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

func TestNamedWebFetchClaudeBoundaryMatrix(t *testing.T) {
	for _, tc := range []struct{ name, owner, repository, want, source string }{
		{"owner_ask", `ask = ["WebFetch"]`, "", "ask", "global"},
		{"owner_deny", `deny = ["WebFetch"]`, "", "deny", "global"},
		{"repository_ask", "", `ask = ["WebFetch"]`, "ask", "project"},
		{"repository_deny", "", `deny = ["WebFetch"]`, "deny", "project"},
		{"no_rule", "", "", "allow", "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnerRuleGateFixture(t, tc.owner, tc.repository, AutonomyGuardedWeb, false)
			verdict, rule := explicitPolicyView(f.effective).Test("WebFetch")
			if verdict != tc.want || rule.Source != tc.source {
				t.Fatalf("NAMED_WEBFETCH_BOUNDARY_INVALID: explicit policy source differs: %q/%q", verdict, rule.Source)
			}
			ownerRuleRequireHookMatcher(t, f, "WebFetch")
			// The shared helper observes the real nonce-bound owner decision, EOF,
			// actual card PolicyAsk, no grant/session widening and joined handlers.
			namedWebFetchObserveToolRequest(t, f, "WebFetch", map[string]string{"url": "https://named-boundary.invalid/owned", "prompt": "owned inert request"}, tc.want, tc.name)
		})
	}
}

func TestNamedWebFetchLocalIsUnsupported(t *testing.T) {
	restrictedBPrivateEnvironment(t)
	root := t.TempDir()
	cards := 0
	result := handleLocalTool(t.Context(), ChatOpts{WorkingDir: root, Project: "named-webfetch-unsupported", Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}, localchat.ToolCall{ID: "unsupported-webfetch", Name: "WebFetch", Arguments: `{}`}, func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
		}
	})
	actual, err := json.Marshal(map[string]any{"tool_name": "WebFetch", "cards": cards, "result_is_error": result.IsError, "result_text": result.Text})
	if err != nil {
		t.Fatalf("NAMED_WEBFETCH_BOUNDARY_INVALID: actual Local result encoding failed: %v", err)
	}
	t.Logf("NAMED_WEBFETCH_LOCAL_UNSUPPORTED_JSON %s", actual)

	if !result.IsError || !strings.Contains(result.Text, `unsupported tool "WebFetch"`) || cards != 0 {
		t.Errorf("NAMED_WEBFETCH_UNSUPPORTED_MUST_REFUSE: error=%v cards=%d result=%q", result.IsError, cards, result.Text)
	}
	if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
		t.Fatalf("NAMED_WEBFETCH_BOUNDARY_INVALID: unsupported request touched grants: %v", err)
	}
}

// Exact qualified observer with additive actual-result logging only.
func namedWebFetchObserveToolRequest(t *testing.T, f *ownerRuleGateFixture, tool string, toolInput map[string]string, want, sourceCase string) {
	t.Helper()
	ownerRuleRequireHookMatcher(t, f, tool)
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	id := "owner-rule-" + randomNonce()
	input, err := json.Marshal(toolInput)
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: f.root, ToolName: tool, ToolUseID: id, ToolInput: input}); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	type result struct {
		decision permDecision
		err      error
	}
	terminal := make(chan result, 1)
	go func() { answer, err := ownerRuleReadReply(conn); conn.Close(); terminal <- result{answer, err} }()
	joined := false
	defer func() {
		if !joined {
			f.cancel()
			f.gate.close()
			conn.Close()
			select {
			case <-terminal:
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: owned hook reader did not join")
			}
		}
	}()
	seenCard, seenAsk, decisionAcked := false, false, false
	deadline := time.NewTimer(6 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-f.events:
			if event.Event != "confirm" || event.ConfirmID != id {
				continue
			}
			if seenCard {
				t.Error("INSTRUMENT_INVALID: duplicate native card publication")
			}
			seenCard, seenAsk = true, event.PolicyAsk
			if want != "ask" && want != "prompt" {
				t.Errorf("OWNER_RULE_UNEXPECTED_CARD: want=%s policy_ask=%v", want, event.PolicyAsk)
			}
			entry, found, err := approvals.Get(id)
			if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != event.Pattern {
				t.Fatalf("INSTRUMENT_INVALID: actual published card/nonce mismatch: found=%v error=%v", found, err)
			}
			answer, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := answer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				answer.Close()
				t.Fatal(err)
			}
			err = json.NewEncoder(answer).Encode(map[string]string{"type": "decision", "id": id, "nonce": entry.Nonce, "decision": "deny", "reason": "declined by owned owner-rule control"})
			if err != nil {
				answer.Close()
				t.Fatal(err)
			}
			ack, err := ownerRuleReadReply(answer)
			answer.Close()
			if err != nil || ack.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: actual deny delivery was not accepted: decision=%q error=%v", ack.Decision, err)
			}
			decisionAcked = true
		case got := <-terminal:
			joined = true
			if got.err != nil {
				t.Fatalf("INSTRUMENT_INVALID: actual hook terminal/EOF: %v", got.err)
			}
		drain:
			for {
				select {
				case event := <-f.events:
					if event.Event == "confirm" && event.ConfirmID == id {
						seenCard, seenAsk = true, event.PolicyAsk
					}
				default:
					break drain
				}
			}
			if want == "ask" {
				if !seenCard || !seenAsk || got.decision.Decision != "deny" {
					t.Errorf("OWNER_ASK_WAS_AUTO_ALLOWED: card=%v policy_ask=%v terminal=%q reason=%q", seenCard, seenAsk, got.decision.Decision, got.decision.Reason)
				}
			} else if want == "prompt" {
				if !seenCard || seenAsk || got.decision.Decision != "deny" {
					t.Errorf("REVOKED_CONFIGURED_ALLOW_WAS_REUSED: card=%v policy_ask=%v terminal=%q reason=%q", seenCard, seenAsk, got.decision.Decision, got.decision.Reason)
				}
			} else if want == "deny" {
				if seenCard || got.decision.Decision != "deny" || got.decision.Reason == "" {
					t.Errorf("OWNER_DENY_WAS_NOT_AUTHORITATIVE: card=%v terminal=%q reason=%q", seenCard, got.decision.Decision, got.decision.Reason)
				}
			} else if seenCard || got.decision.Decision != "allow" {
				t.Errorf("healthy configured authority did not allow: card=%v terminal=%q reason=%q", seenCard, got.decision.Decision, got.decision.Reason)
			}
			if f.overflow.Load() {
				t.Error("INSTRUMENT_INVALID: event channel overflowed")
			}
			for path, before := range f.files {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Errorf("gate request changed source %s: %v", path, err)
				}
			}
			f.gate.mu.Lock()
			ordinary, floor := len(f.gate.sessionAllows), len(f.gate.sessionFloorAllows)
			f.gate.mu.Unlock()
			if ordinary != 0 || floor != 0 {
				t.Errorf("one-off control widened session authority: ordinary=%d floor=%d", ordinary, floor)
			}
			if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
				t.Errorf("one-off control wrote grant store: %v", err)
			}
			verdict, rule := explicitPolicyView(f.effective).Test(tool)
			cards := 0
			if seenCard {
				cards = 1
			}
			actual, err := json.Marshal(map[string]any{"case": sourceCase, "tool_name": tool, "tool_input": toolInput, "policy_verdict": verdict, "policy_source": rule.Source, "cards": cards, "policy_ask": seenAsk, "owner_acknowledged": decisionAcked, "actual_decision": got.decision.Decision, "actual_reason": got.decision.Reason})
			if err != nil {
				t.Fatalf("NAMED_WEBFETCH_BOUNDARY_INVALID: actual hook result encoding failed: %v", err)
			}
			t.Logf("NAMED_WEBFETCH_CLAUDE_ACTUAL_JSON %s", actual)

			return
		case <-deadline.C:
			t.Fatal("INSTRUMENT_INVALID: real gate produced no completed request within fixture bound")
		}
	}
}
