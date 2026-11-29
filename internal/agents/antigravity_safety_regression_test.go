package agents

// Regression controls retained from the qualified approval review. No tool
// command is executed: native payloads are translated and sent to a local gate.
import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

func reviewAGYGate(t *testing.T, mode string) (*antigravityApprovalGate, chan decisionLine, chan ChatEvent) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	g, decisions, events := newTestAntigravityGate(t, mode, 30*time.Millisecond)
	return g, decisions, events
}

// Build through the production native-payload translator rather than injecting
// the already-mapped gate vocabulary. The log proves the treatment was mapped.
func reviewAGYForward(t *testing.T, g *antigravityApprovalGate, name string, args any, step int) ([]byte, hookPayload, bool) {
	t.Helper()
	native, err := json.Marshal(map[string]any{
		"toolCall": map[string]any{"name": name, "args": args},
		"stepIdx":  step, "conversationId": "review-conversation",
		"workspacePaths": []string{g.workingDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	forward, ok := BuildAntigravityHookForward(native)
	if !ok {
		t.Logf("native tool=%s args=%s rejected by BuildAntigravityHookForward", name, mustReviewJSON(t, args))
		return nil, hookPayload{}, false
	}
	var p hookPayload
	if err := json.Unmarshal(forward, &p); err != nil {
		t.Fatal(err)
	}
	t.Logf("native tool=%s args=%s delivered mapping tool=%s input=%s id=%s", name, mustReviewJSON(t, args), p.ToolName, p.ToolInput, p.ToolUseID)
	return forward, p, true
}

func mustReviewJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reviewAGYRequest(t *testing.T, g *antigravityApprovalGate, forward []byte, events <-chan ChatEvent) (permDecision, int) {
	t.Helper()
	conn, err := net.DialTimeout("unix", g.sock, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(append(append([]byte(nil), forward...), '\n')); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("gate reply: %v", err)
	}
	var d permDecision
	if err := json.Unmarshal(line, &d); err != nil {
		t.Fatal(err)
	}
	drainAntigravityAudit(t, conn)
	confirms := 0
	for {
		select {
		case e := <-events:
			t.Logf("gate event=%s tool=%s id=%s", e.Event, e.Tool, e.ConfirmID)
			if e.Event == "confirm" {
				confirms++
			}
		default:
			t.Logf("gate decision=%s reason=%q confirm_count=%d", d.Decision, d.Reason, confirms)
			return d, confirms
		}
	}
}

// Discriminating healthy control: a recognized, concrete file edit still gets
// acceptEdits autoapproval. An implementation denying everything cannot pass.
func TestReviewAGYHealthyEditAutoAllows(t *testing.T) {
	g, _, events := reviewAGYGate(t, "acceptEdits")
	forward, _, ok := reviewAGYForward(t, g, "write_to_file", map[string]any{"Path": "review.txt", "FileContents": "review control"}, 2)
	if !ok {
		t.Fatal("healthy native edit was rejected")
	}
	d, confirms := reviewAGYRequest(t, g, forward, events)
	if d.Decision != "allow" || confirms != 0 {
		t.Errorf("healthy edit: decision=%q confirms=%d, want allow without a card", d.Decision, confirms)
	}
}

// Opposite-branch control: Bash must present a card and consume an explicit
// human deny, even in acceptEdits. Prequeue the matching answer to avoid making
// the test depend on scheduling within the 30 ms gate timeout.
func TestReviewAGYBashRequiresHumanAndHonorsDeny(t *testing.T) {
	g, decisions, events := reviewAGYGate(t, "acceptEdits")
	forward, p, ok := reviewAGYForward(t, g, "run_command", map[string]any{"CommandLine": "echo review-control"}, 3)
	if !ok {
		t.Fatal("healthy native command was rejected")
	}
	decisions <- decisionLine{ConfirmID: p.ToolUseID, Decision: "deny", Reason: "review-human-denied"}
	d, confirms := reviewAGYRequest(t, g, forward, events)
	if d.Decision != "deny" || d.Reason != "review-human-denied" || confirms != 1 {
		t.Errorf("Bash control: decision=%q reason=%q confirms=%d, want explicit human deny after exactly one card", d.Decision, d.Reason, confirms)
	}
}

// Contract under review: the hard floor has no Antigravity override arm and
// must deny even when another provider's same-conversation grant matches.
func TestReviewAGYHardFloorSessionGrantNeverLiftsFloor(t *testing.T) {
	for _, withGrant := range []bool{false, true} {
		name := "ungranted_positive_control"
		if withGrant {
			name = "matching_restricted_session_grant"
		}
		t.Run(name, func(t *testing.T) {
			g, _, events := reviewAGYGate(t, "default")
			forward, p, ok := reviewAGYForward(t, g, "run_command", map[string]any{"CommandLine": "ssh review.invalid"}, 4)
			if !ok {
				t.Fatal("native hard-floor command was rejected before gate treatment")
			}
			command := bashCommand(p.ToolName, p.ToolInput)
			if _, floor := MatchFloorTool(p.ToolName, command); !floor {
				t.Fatal("fixture does not hit hard-floor matcher")
			}
			actions := sharedActions(g.workingDir, p)
			if len(actions) != 1 || !grantsRestricted(actions) {
				t.Fatalf("fixture lacks restricted shared action: %+v", actions)
			}
			if withGrant {
				if err := policy.AddGrant(g.project, g.conversation, "claude", "session", actions); err != nil {
					t.Fatal(err)
				}
				allowed, err := policy.GrantsAllow(g.project, g.conversation, actions, true)
				if err != nil || !allowed {
					t.Fatalf("session grant setup not delivered: allowed=%v err=%v", allowed, err)
				}
				t.Log("matching restricted session grant created through policy.AddGrant and verified through policy.GrantsAllow")
			}
			d, confirms := reviewAGYRequest(t, g, forward, events)
			if d.Decision != "deny" || confirms != 0 {
				t.Errorf("hard-floor withGrant=%v: decision=%q confirms=%d; want deny without card, regardless of reusable grant", withGrant, d.Decision, confirms)
			}
		})
	}
}

// A floor match must not depend on the selected mode or reusable grants.
func TestAntigravityFloorGrantCannotLiftAnyMode(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "bypassPermissions"} {
		t.Run(mode, func(t *testing.T) {
			g, _, events := reviewAGYGate(t, mode)
			forward, p, ok := reviewAGYForward(t, g, "run_command", map[string]any{"CommandLine": "ssh review.invalid"}, 5)
			if !ok {
				t.Fatal("native floor request did not reach mapper")
			}
			if _, floor := MatchFloorTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput)); !floor {
				t.Fatal("fixture must hit floor")
			}
			actions := sharedActions(g.workingDir, p)
			if len(actions) != 1 || !grantsRestricted(actions) {
				t.Fatal("fixture must have restricted action")
			}
			if err := policy.AddGrant(g.project, g.conversation, "claude", "session", actions); err != nil {
				t.Fatal(err)
			}
			if allowed, err := policy.GrantsAllow(g.project, g.conversation, actions, true); err != nil || !allowed {
				t.Fatalf("grant not delivered: %v %v", allowed, err)
			}
			decision, confirms := reviewAGYRequest(t, g, forward, events)
			if decision.Decision != "deny" || decision.Reason != "commandem: hard-guardrail command; Antigravity approvals have no override arm" || confirms != 0 {
				t.Fatalf("mode=%s floor must deny before grant: decision=%+v confirms=%d", mode, decision, confirms)
			}
		})
	}
}

// The repair must preserve grant reuse for ordinary calls rather than disable grants.
func TestAntigravityOrdinarySessionGrantStillAllows(t *testing.T) {
	g, _, events := reviewAGYGate(t, "default")
	forward, p, ok := reviewAGYForward(t, g, "run_command", map[string]any{"CommandLine": "echo review-allowed"}, 6)
	if !ok {
		t.Fatal("native ordinary request did not reach mapper")
	}
	if _, floor := MatchFloorTool(p.ToolName, bashCommand(p.ToolName, p.ToolInput)); floor {
		t.Fatal("healthy control unexpectedly hits floor")
	}
	actions := sharedActions(g.workingDir, p)
	if len(actions) != 1 || grantsRestricted(actions) {
		t.Fatal("healthy control must have one unrestricted command action")
	}
	if err := policy.AddGrant(g.project, g.conversation, "claude", "session", actions); err != nil {
		t.Fatal(err)
	}
	if allowed, err := policy.GrantsAllow(g.project, g.conversation, actions, false); err != nil || !allowed {
		t.Fatalf("grant not delivered: %v %v", allowed, err)
	}
	decision, confirms := reviewAGYRequest(t, g, forward, events)
	if decision.Decision != "allow" || decision.Reason != "Matching shared permission" || confirms != 0 {
		t.Fatalf("ordinary grant not preserved: decision=%+v confirms=%d", decision, confirms)
	}
}
