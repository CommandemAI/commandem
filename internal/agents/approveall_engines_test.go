package agents

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The shared protected-set check for engine requests.
func TestApproveAllEngineBlockKeepsTheProtectedSet(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	work := t.TempDir()
	if why := approveAllEngineBlock("go test ./...", nil, work); why != "" {
		t.Fatalf("an ordinary command must be approvable, got %q", why)
	}
	if why := approveAllEngineBlock("", []string{filepath.Join(work, "main.go")}, work); why != "" {
		t.Fatalf("an ordinary edit must be approvable, got %q", why)
	}
	for name, c := range map[string]struct {
		cmd   string
		paths []string
	}{
		"floor":        {cmd: "ssh user@host"},
		"go public":    {cmd: "gh repo edit o/r --visibility public"},
		"hook":         {cmd: "echo x > .git/hooks/pre-commit"},
		"destructive":  {cmd: "rm -rf build"},
		"posture file": {paths: []string{filepath.Join(state, "policy.toml")}},
		"hook file":    {paths: []string{filepath.Join(work, ".git", "hooks", "pre-push")}},
		"unclassified": {},
	} {
		if approveAllEngineBlock(c.cmd, c.paths, work) == "" {
			t.Errorf("%s must stay protected", name)
		}
	}
}

// Codex: an admitted approve-all accepts an ordinary request without a card;
// a hard-floor request is not accepted by approve-all. Without the opt-in the
// same ordinary request still raises a card.
func TestCodexApproveAllAcceptsOrdinaryButNotTheFloor(t *testing.T) {
	run := func(t *testing.T, kind string, approveAll bool) (string, int) {
		codexApprovalFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		decisions := make(chan decisionLine, 4)
		opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, ApproveAll: approveAll, approvalDecisions: decisions}
		cards := 0
		var joined strings.Builder
		_, _ = runCodexApprovalTurn(ctx, opts, "owned-thread", kind, func(e ChatEvent) {
			joined.WriteString(e.Text + " " + e.Event + "\n")
			if e.Event == "confirm" {
				cards++
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
			}
		})
		return joined.String(), cards
	}
	t.Run("ordinary accepted without a card", func(t *testing.T) {
		out, cards := run(t, "allow", true)
		if cards != 0 || !strings.Contains(out, "approve-all") || !strings.Contains(out, "decision=accept") {
			t.Fatalf("approve-all must accept git push without a card (cards=%d):\n%s", cards, out)
		}
	})
	t.Run("floor not accepted", func(t *testing.T) {
		out, _ := run(t, "hard-floor", true)
		if strings.Contains(out, "Approved by this session's approve-all") || strings.Contains(out, "decision=accept") {
			t.Fatalf("approve-all must never accept a hard-floor request:\n%s", out)
		}
	})
	t.Run("no carry without the opt-in", func(t *testing.T) {
		if _, cards := run(t, "allow", false); cards == 0 {
			t.Fatal("without approve-all the request must still raise a card")
		}
	})
}

// Antigravity: in the default (asking) mode an admitted approve-all allows an
// ordinary shell call without a card, while going public still raises one.
func TestAntigravityApproveAllAllowsOrdinaryButKeepsProtected(t *testing.T) {
	g, _, ev := newTestAntigravityGate(t, "default", 500*time.Millisecond)
	g.approveAll = true
	conn := dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"go test ./..."},"tool_use_id":"tu-aa-1"}`)
	d := readAntigravityDecision(t, conn)
	conn.Close()
	if d.Decision != "allow" {
		t.Fatalf("approve-all must allow an ordinary command, got %q", d.Decision)
	}
	select {
	case e := <-ev:
		if e.Event == "confirm" {
			t.Fatalf("approve-all must not raise a card: %+v", e)
		}
	case <-time.After(150 * time.Millisecond):
	}
	conn = dialAntigravityHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"gh repo edit o/r --visibility public"},"tool_use_id":"tu-aa-2"}`)
	defer conn.Close()
	carded := false
	deadline := time.After(2 * time.Second)
	for !carded {
		select {
		case e := <-ev:
			carded = e.Event == "confirm"
		case <-deadline:
			t.Fatal("going public must still raise a card under approve-all")
		}
	}
}
