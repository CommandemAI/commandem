package agents

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// dialAntigravityHook mirrors chatperm_test.go's dialHook (which is typed to
// *permGate) for the *antigravityApprovalGate socket.
func dialAntigravityHook(t *testing.T, g *antigravityApprovalGate, payload string) net.Conn {
	t.Helper()
	c, err := net.Dial("unix", g.sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if _, err := c.Write([]byte(payload + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	return c
}

// newTestAntigravityGate wires a gate with an in-memory decisions channel
// the test fully controls, mirroring how newProviderApprovalBridge's output
// feeds ChatOpts.approvalDecisions in production. Returns the gate (already
// serving) and the decisions channel to send replies on.
func newTestAntigravityGate(t *testing.T, mode string, timeout ...time.Duration) (*antigravityApprovalGate, chan decisionLine, chan ChatEvent) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // sandbox the approvals registry + evidence ledger
	// recordApproval enqueues onto interactionevents' background approval
	// queue rather than writing synchronously (see Record's enqueueApproval
	// call) -- chatperm_test.go's own tests flush it explicitly before
	// their TempDir is removed; without the same flush here, the queue's
	// worker can still be writing into COMMANDEM_HOME after the test
	// returns, racing t.TempDir()'s own cleanup ("directory not empty").
	// Registered BEFORE t.Setenv's/t.TempDir()'s cleanups run (LIFO), so
	// this flush always completes first.
	// The unbounded flush is what the Dec 4 batch killed: traversal_allow,
	// default/binary and acceptEdits/remove_parent sat in cleanup for 17 to
	// 19s with no assertion while the writer was behind. A load-tolerant
	// deadline still waits out that stall and names it if it does not finish.
	t.Cleanup(func() {
		if err := interactionevents.FlushApprovalJournalTimeout(45 * time.Second); err != nil {
			t.Errorf("approval journal flush: %v", err)
		}
	})
	ev := make(chan ChatEvent, 16)
	decisions := make(chan decisionLine, 4)
	opts := ChatOpts{Project: "testproj", WorkingDir: t.TempDir(), Mode: mode}
	if len(timeout) > 0 {
		opts.approvalTimeout = timeout[0]
	}
	opts.approvalDecisions = decisions
	opts.approvalConversation = "conv-test-0123456789abcdef"
	g, err := newAntigravityApprovalGate(opts, func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newAntigravityApprovalGate: %v", err)
	}
	t.Cleanup(g.close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go g.serve(ctx)
	return g, decisions, ev
}

func TestAntigravityGateExactlyOneCardThenAllowExecutesOnce(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "default")

	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-allow"}`)
	defer conn.Close()

	confirms := 0
	e := waitConfirm(t, ev)
	confirms++
	if e.ConfirmID != "tu-allow" || e.Tool != "Bash" {
		t.Fatalf("unexpected confirm: %+v", e)
	}

	// No side effect (the decision write) may happen before the decision is
	// sent -- verify the connection has nothing to read yet.
	select {
	case decisions <- decisionLine{ConfirmID: "tu-allow", Decision: "allow"}:
	case <-time.After(time.Second):
		t.Fatal("could not send decision")
	}
	d := readAntigravityDecision(t, conn)
	if d.Decision != "allow" {
		t.Fatalf("decision = %q, want allow", d.Decision)
	}
	if confirms != 1 {
		t.Fatalf("expected exactly one confirm card, saw %d", confirms)
	}
}

func TestAntigravityGateDenyDecisionDenies(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"rm -rf /tmp/x"},"tool_use_id":"tu-deny"}`)
	defer conn.Close()
	waitConfirm(t, ev)
	decisions <- decisionLine{ConfirmID: "tu-deny", Decision: "deny", Reason: "no"}
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny", d.Decision)
	}
}

func TestAntigravityGateStaleDecisionIgnoredThenRealOneApplies(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-real"}`)
	defer conn.Close()
	waitConfirm(t, ev)

	// A decision for a DIFFERENT (stale/unrelated) id must be ignored, not
	// mistakenly applied to the pending request.
	decisions <- decisionLine{ConfirmID: "tu-other-stale", Decision: "allow"}
	decisions <- decisionLine{ConfirmID: "tu-real", Decision: "deny"}
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny (the stale id must not have resolved this request)", d.Decision)
	}
}

func TestAntigravityGateTimeoutDeniesLeavingNoDecisionPending(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Cleanup(interactionevents.FlushApprovalJournal)
	ev := make(chan ChatEvent, 16)
	opts := ChatOpts{Project: "testproj", WorkingDir: t.TempDir(), Mode: "default"}
	opts.approvalDecisions = make(chan decisionLine, 1)
	opts.approvalTimeout = 50 * time.Millisecond
	g, err := newAntigravityApprovalGate(opts, func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newAntigravityApprovalGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)

	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-timeout"}`)
	defer conn.Close()
	waitConfirm(t, ev)
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny on timeout", d.Decision)
	}
}

func TestAntigravityGateContextCancelDenies(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Cleanup(interactionevents.FlushApprovalJournal)
	ev := make(chan ChatEvent, 16)
	opts := ChatOpts{Project: "testproj", WorkingDir: t.TempDir(), Mode: "default"}
	opts.approvalDecisions = make(chan decisionLine, 1)
	g, err := newAntigravityApprovalGate(opts, func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newAntigravityApprovalGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	go g.serve(ctx)

	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-cancel"}`)
	defer conn.Close()
	waitConfirm(t, ev)
	cancel() // the chat turn ended before a human decided
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny on cancellation", d.Decision)
	}
}

func TestAntigravityGateMalformedPayloadDenies(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `not json at all`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny for a malformed payload", d.Decision)
	}
}

func TestAntigravityGateWorkspaceMismatchDenies(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"cwd":"/somewhere/else","tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-wrongproj"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny for a workspace mismatch", d.Decision)
	}
}

func TestAntigravityGateHardFloorDeniesWithoutACard(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "default")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"ssh user@host"},"tool_use_id":"tu-floor"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny for a hard-floor remote-shell command", d.Decision)
	}
	select {
	case e := <-ev:
		if e.Event == "confirm" {
			t.Fatalf("a hard-floor command must never present a card (no override is wired for Antigravity): %+v", e)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

func TestAntigravityGateExplicitProjectDenyRuleDeniesWithoutACard(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Cleanup(interactionevents.FlushApprovalJournal)
	root := t.TempDir()
	// Minimal project-local policy deny via the manifest the policy package
	// reads (policy.LoadProject): a commandem.toml with a [policy] deny rule.
	manifest := "[policy]\ndeny = [\"rm -rf /\"]\n"
	if err := os.WriteFile(root+"/commandem.toml", []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := make(chan ChatEvent, 16)
	opts := ChatOpts{Project: "testproj", WorkingDir: root, Mode: "default"}
	opts.approvalDecisions = make(chan decisionLine, 1)
	g, err := newAntigravityApprovalGate(opts, func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newAntigravityApprovalGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)

	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"rm -rf /"},"tool_use_id":"tu-denyrule"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny for an explicit project deny rule", d.Decision)
	}
	select {
	case e := <-ev:
		if e.Event == "confirm" {
			t.Fatalf("an explicit deny rule must never present a card: %+v", e)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

func TestAntigravityGateBypassModeAutoAllowsNonFloorTools(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "bypassPermissions")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-bypass"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "allow" {
		t.Fatalf("decision = %q, want allow (Full access auto-approves)", d.Decision)
	}
	select {
	case e := <-ev:
		if e.Event == "confirm" {
			t.Fatalf("Full access must auto-approve WITHOUT a card: %+v", e)
		}
	case <-time.After(200 * time.Millisecond):
	}
}

// TestAntigravityGateBypassModeStillDeniesHardFloor proves Full access's
// auto-allow stops at the hard floor: this gate NEVER lifts it (no override
// arm is wired for Antigravity), so a genuine hard-floor command (a remote
// shell) must still deny even in bypassPermissions mode.
func TestAntigravityGateBypassModeStillDeniesHardFloor(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "bypassPermissions")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"ssh user@host"},"tool_use_id":"tu-bypass-floor"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "deny" {
		t.Fatalf("decision = %q, want deny: Full access must never lift the hard floor", d.Decision)
	}
}

// TestAntigravityGateBypassModeAllowsALiftableFloorCommand documents the
// companion case: "git push" is on the LIFTABLE remainder of the floor
// (MatchElevatedTool), not the hard floor (MatchFloorTool) -- bypassPermissions
// auto-allows it along with every other non-hard-floor tool, matching the
// pre-existing "Full access: every tool is auto-approved" promise.
func TestAntigravityGateBypassModeAllowsALiftableFloorCommand(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "bypassPermissions")
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"git push origin main --force"},"tool_use_id":"tu-bypass-liftable"}`)
	defer conn.Close()
	d := readAntigravityDecision(t, conn)
	if d.Decision != "allow" {
		t.Fatalf("decision = %q, want allow (a liftable, non-hard-floor command)", d.Decision)
	}
}

func TestAntigravityGateAcceptEditsAutoAllowsEditsButNotBash(t *testing.T) {
	g, decisions, ev := newTestAntigravityGate(t, "acceptEdits")

	// Edit-shaped: auto-approved, no card.
	connEdit := dialAntigravityHook(t, g, `{"tool_name":"Write","tool_input":{"file_path":"x.txt","content":"hi"},"tool_use_id":"tu-edit"}`)
	defer connEdit.Close()
	d := readAntigravityDecision(t, connEdit)
	if d.Decision != "allow" {
		t.Fatalf("Write under acceptEdits: decision = %q, want allow", d.Decision)
	}

	// Bash: still cards.
	connBash := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu-bash"}`)
	defer connBash.Close()
	waitConfirm(t, ev)
	decisions <- decisionLine{ConfirmID: "tu-bash", Decision: "allow"}
	d = readAntigravityDecision(t, connBash)
	if d.Decision != "allow" {
		t.Fatalf("Bash under acceptEdits after approval: decision = %q", d.Decision)
	}
}

func TestAntigravityApprovalEnabled(t *testing.T) {
	cases := []struct {
		name string
		opts ChatOpts
		env  string
		want bool
	}{
		{"interactive default", ChatOpts{InteractiveApproval: true, Mode: "default"}, "", true},
		{"interactive acceptEdits", ChatOpts{InteractiveApproval: true, Mode: "acceptEdits"}, "", true},
		{"interactive bypassPermissions", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions"}, "", true},
		{"plan excluded", ChatOpts{InteractiveApproval: true, Mode: "plan"}, "", false},
		{"not interactive", ChatOpts{InteractiveApproval: false, Mode: "default"}, "", false},
		{"unattended marker denies the gate", ChatOpts{InteractiveApproval: true, Mode: "default"}, "1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.env != "" {
				t.Setenv("COMMANDEM_AGENT_RUN", c.env)
			} else {
				t.Setenv("COMMANDEM_AGENT_RUN", "")
			}
			if got := AntigravityApprovalEnabled(c.opts); got != c.want {
				t.Errorf("AntigravityApprovalEnabled(%+v) = %v, want %v", c.opts, got, c.want)
			}
		})
	}
}
