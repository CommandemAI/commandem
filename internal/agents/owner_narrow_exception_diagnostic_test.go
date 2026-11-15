package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/policy"
)

func ownerNarrowExpectedReason(command string) string {
	return fmt.Sprintf("Owner policy needs repair: owner Allow %q narrows owner Deny %q using syntax not qualified for native enforcement; use supported literal Bash prefixes.", command, "make")
}

// Reuse the real owned Unix gate fixture and its handler joins. This observer
// additionally checks the actual card's note or terminal refusal reason and
// preserves an intentionally seeded store/cache rather than requiring no store.
func ownerNarrowObserve(t *testing.T, f *ownerRuleGateFixture, command, want, wantReason string) {
	t.Helper()
	ownerRuleRequireHookMatcher(t, f, "Bash")
	beforeStore, storeErr := os.ReadFile(policy.GrantsPath())
	if storeErr != nil && !os.IsNotExist(storeErr) {
		t.Fatalf("INSTRUMENT_INVALID: read initial owned grants: %v", storeErr)
	}
	f.gate.mu.Lock()
	beforeSession := append([]string(nil), f.gate.sessionAllows...)
	beforeFloor := append([]string(nil), f.gate.sessionFloorAllows...)
	f.gate.mu.Unlock()
	defer func() {
		for path, before := range f.files {
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("repair request changed policy source %s: %v", path, err)
			}
		}
		after, err := os.ReadFile(policy.GrantsPath())
		if storeErr == nil {
			if err != nil || !bytes.Equal(beforeStore, after) {
				t.Errorf("NARROW_REPAIR_TOUCHED_GRANT: err=%v", err)
			}
		} else if !os.IsNotExist(err) {
			t.Errorf("repair request created an owned grant store: %v", err)
		}
		f.gate.mu.Lock()
		unchanged := slices.Equal(beforeSession, f.gate.sessionAllows) && slices.Equal(beforeFloor, f.gate.sessionFloorAllows)
		f.gate.mu.Unlock()
		if !unchanged {
			t.Error("repair request widened or removed existing session authority")
		}
		if f.overflow.Load() {
			t.Error("INSTRUMENT_INVALID: event channel overflowed")
		}
	}()
	conn, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	id := "owner-narrow-" + randomNonce()
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(hookPayload{Cwd: f.root, ToolName: "Bash", ToolUseID: id, ToolInput: input}); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	type result struct {
		decision permDecision
		err      error
	}
	terminal := make(chan result, 1)
	go func() {
		answer, err := ownerRuleReadReply(conn)
		conn.Close()
		terminal <- result{answer, err}
	}()
	joined := false
	defer func() {
		if !joined {
			f.cancel()
			f.gate.close()
			conn.Close()
			select {
			case <-terminal:
			case <-time.After(2 * time.Second):
				t.Error("INSTRUMENT_INVALID: owned repair hook reader did not join")
			}
		}
	}()
	seenCard := false
	decisionAcknowledged := false
	var card ChatEvent
	deadline := time.NewTimer(6 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case event := <-f.events:
			if event.Event != "confirm" || event.ConfirmID != id {
				continue
			}
			if seenCard {
				t.Error("INSTRUMENT_INVALID: duplicate repair card")
			}
			seenCard, card = true, event
			entry, found, err := approvals.Get(id)
			if err != nil || !found || entry.Socket != f.gate.sock || entry.Nonce == "" || entry.Pattern != event.Pattern {
				t.Fatalf("INSTRUMENT_INVALID: actual repair card/nonce mismatch: found=%v err=%v", found, err)
			}
			answer, err := net.DialTimeout("unix", f.gate.sock, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := answer.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				answer.Close()
				t.Fatal(err)
			}
			err = json.NewEncoder(answer).Encode(map[string]string{"type": "decision", "id": id, "nonce": entry.Nonce, "decision": "deny", "reason": "declined by owned narrow-exception control"})
			if err != nil {
				answer.Close()
				t.Fatal(err)
			}
			ack, err := ownerRuleReadReply(answer)
			answer.Close()
			if err != nil || ack.Decision != "ok" {
				t.Fatalf("INSTRUMENT_INVALID: owned repair decision ACK/EOF: %+v err=%v", ack, err)
			}
			decisionAcknowledged = true
		case got := <-terminal:
			joined = true
			if got.err != nil {
				t.Fatalf("INSTRUMENT_INVALID: repair hook terminal/EOF: %v", got.err)
			}
		drain:
			for {
				select {
				case event := <-f.events:
					if event.Event == "confirm" && event.ConfirmID == id {
						seenCard, card = true, event
					}
				default:
					break drain
				}
			}
			switch want {
			case "ask":
				if seenCard && !decisionAcknowledged {
					t.Fatal("INSTRUMENT_INVALID: terminal reply arrived before the owned nonce Deny was acknowledged with EOF")
				}
				if !seenCard || !decisionAcknowledged || !card.PolicyAsk || card.PolicyAskNote != wantReason || got.decision.Decision != "deny" {
					t.Errorf("NARROW_EXCEPTION_SKIPPED_NAMED_REPAIR: card=%v decision_acknowledged=%v policy_ask=%v note=%q terminal=%q reason=%q want_note=%q", seenCard, decisionAcknowledged, card.PolicyAsk, card.PolicyAskNote, got.decision.Decision, got.decision.Reason, wantReason)
				}
			case "deny":
				if seenCard || got.decision.Decision != "deny" || got.decision.Reason == "" || wantReason != "" && got.decision.Reason != wantReason {
					t.Errorf("NARROW_EXCEPTION_REFUSAL_MISSING: card=%v terminal=%q reason=%q want_reason=%q", seenCard, got.decision.Decision, got.decision.Reason, wantReason)
				}
			case "allow":
				if seenCard || got.decision.Decision != "allow" {
					t.Errorf("qualified ASCII owner exception was not allowed: card=%v terminal=%q reason=%q", seenCard, got.decision.Decision, got.decision.Reason)
				}
			default:
				t.Fatal("INSTRUMENT_INVALID: unknown expected repair outcome")
			}
			return
		case <-deadline.C:
			t.Fatal("INSTRUMENT_INVALID: actual repair request did not close within fixture bound")
		}
	}
}

func ownerNarrowFixture(t *testing.T, command string) *ownerRuleGateFixture {
	t.Helper()
	f := newOwnerRuleGateFixture(t, fmt.Sprintf("deny = [\"make\"]\nallow = [%q]", command), "", AutonomyGuarded, false)
	if !ownerRuleHas(f.global.Deny, "make") || !ownerRuleHas(f.global.Allow, command) {
		t.Fatal("INSTRUMENT_INVALID: actual owner file did not deliver both exception rules")
	}
	return f
}

func TestOwnerNarrowExceptionRequestsNamedRepair(t *testing.T) {
	for _, command := range []string{"make release*", "make release'quoted'"} {
		t.Run(command, func(t *testing.T) {
			f := ownerNarrowFixture(t, command)
			for _, wall := range [][]string{
				policyChatWall(f.effective, true, false, true),
				policyTierWall(f.effective, AutonomyGuarded, true),
			} {
				if ownerRuleHas(wall, "Bash(make:*)") {
					t.Errorf("NARROW_REPAIR_NATIVE_PATH_BLOCKED: live gate cannot show the requested repair while broad make Deny is still in native argv: %v", wall)
				}
			}
			ownerNarrowObserve(t, f, command, "ask", ownerNarrowExpectedReason(command))
		})
	}
}

func TestOwnerNarrowExceptionRefusesUnattendedAndPlugin(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			command := "make release*"
			f := ownerNarrowFixture(t, command)
			// A defensive hook-entry control: normal unattended callers do not
			// install this human gate. No provider is started by this test.
			t.Setenv(marker, "1")
			ownerNarrowObserve(t, f, command, "deny", ownerNarrowExpectedReason(command))
		})
	}
}

func TestOwnerNarrowExceptionCannotReuseSavedAuthority(t *testing.T) {
	for _, authority := range []string{"saved_project_grant", "session_cache"} {
		t.Run(authority, func(t *testing.T) {
			command := "make release*"
			f := ownerNarrowFixture(t, command)
			switch authority {
			case "saved_project_grant":
				actions, err := policy.GrantCommand(f.root, f.root, command)
				if err != nil || len(actions) != 1 {
					t.Fatalf("INSTRUMENT_INVALID: owned grant actions: %v", err)
				}
				if err := policy.AddGrant(f.gate.project, f.gate.conversation, "claude", "project", actions); err != nil {
					t.Fatal(err)
				}
				doc, err := policy.ReadGrants()
				if err != nil || len(doc.Grants) != 1 || len(doc.Grants[0].Actions) != 1 || doc.Grants[0].Actions[0] != actions[0] {
					t.Fatalf("INSTRUMENT_INVALID: actual saved grant absent: err=%v doc=%+v", err, doc)
				}
			case "session_cache":
				f.gate.mu.Lock()
				f.gate.sessionAllows = append(f.gate.sessionAllows, command)
				matched := sessionAllowMatch(f.gate.sessionAllows, "Bash", command)
				f.gate.mu.Unlock()
				if !matched {
					t.Fatal("INSTRUMENT_INVALID: owned session-cache seed does not match")
				}
			}
			ownerNarrowObserve(t, f, command, "ask", ownerNarrowExpectedReason(command))
		})
	}
}

func TestOwnerNarrowExceptionDeniedComplementStaysDeny(t *testing.T) {
	f := ownerNarrowFixture(t, "make release*")
	ownerNarrowObserve(t, f, "make debug", "deny", "")
}

func TestOwnerNarrowExceptionQualifiedASCIIStillAllows(t *testing.T) {
	f := ownerNarrowFixture(t, "make release")
	ownerNarrowObserve(t, f, "make release", "allow", "")
}

func TestOwnerNarrowExceptionSupportedSiblingDoesNotHideRepair(t *testing.T) {
	command := "make release *"
	f := newOwnerRuleGateFixture(t, fmt.Sprintf("deny = [\"make\"]\nallow = [\"make release\", %q]", command), "", AutonomyGuarded, false)
	if !ownerRuleHas(f.global.Allow, "make release") || !ownerRuleHas(f.global.Allow, command) {
		t.Fatal("INSTRUMENT_INVALID: both owner Allow siblings were not delivered")
	}
	for _, wall := range [][]string{
		policyChatWall(f.effective, true, false, true),
		policyTierWall(f.effective, AutonomyGuarded, true),
	} {
		if ownerRuleHas(wall, "Bash(make:*)") {
			t.Fatal("INSTRUMENT_INVALID: supported sibling did not route broad owner Deny to the live gate")
		}
	}
	ownerNarrowObserve(t, f, command, "ask", ownerNarrowExpectedReason(command))
}

func TestOwnerNarrowExceptionNativeRefusalOpposites(t *testing.T) {
	for _, tc := range []struct {
		name, deny, allow, projectDeny, want string
		gate                                 bool
	}{
		{"no_live_gate", "make", "make release*", "", "Bash(make:*)", false},
		{"repository_deny", "make", "make release*", "make", "Bash(make:*)", true},
		{"unqualified_broad_deny", "make release*", "make release* target", "", "Bash(make release*:*)", true},
		{"unarmed_hard_floor", "ssh", "ssh fixture-host*", "", "Bash(ssh:*)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := policy.Policy{Deny: []string{tc.deny}, Allow: []string{tc.allow}}
			project := policy.Policy{}
			if tc.projectDeny != "" {
				project.Deny = []string{tc.projectDeny}
			}
			effective := policy.EffectiveMerge(owner, project)
			for _, wall := range [][]string{
				policyChatWall(effective, tc.gate, false, tc.gate),
				policyTierWall(effective, AutonomyGuarded, tc.gate),
			} {
				if !ownerRuleHas(wall, tc.want) {
					t.Errorf("NARROW_REPAIR_NATIVE_FENCE_LOST: %s wall does not retain %q: %v", tc.name, tc.want, wall)
				}
			}
		})
	}
}
