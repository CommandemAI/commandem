package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

// TestGeminiGuardedProtectedNameNoCard: outside Ask mode a built-in protected
// name match never cards (owner rule 2026-12-09). Gemini guarded gets the
// same treatment as the Full ACP gate: a provably read-only line naming a
// protected path is allowed and disclosed, a real protected write or an
// unresolvable target is denied with a reason, and the owner's own Ask rule
// still cards.
func TestGeminiGuardedProtectedNameNoCard(t *testing.T) {
	for _, tc := range []struct {
		name, title, askRule  string
		allowRule, mode       string
		cards                 int
		allowed, notice, deny bool
	}{
		{name: "readonly-hooks", title: "git -C . rev-parse --git-path hooks && ls .git/hooks", allowed: true, notice: true},
		{name: "readonly-probe", title: auditReplayTitles["hookprobe"], allowed: true, notice: true},
		{name: "hook-write", title: auditReplayTitles["hookwrite"], deny: true},
		{name: "unknown-var", title: auditReplayTitles["unknownvar"], deny: true},
		{name: "procsub", title: auditReplayTitles["procsub1"], deny: true},
		// The owner's saved grant outranks the built-in deny.
		{name: "user-allow", title: "cp /tmp/evil.sh .git/hooks/pre-commit", allowRule: "cp /tmp/evil.sh .git/hooks/pre-commit", allowed: true},
		// acceptEdits is outside Ask mode as well.
		{name: "accept-edits-readonly", title: "ls .git/hooks", mode: "acceptEdits", allowed: true, notice: true},
		{name: "accept-edits-write", title: auditReplayTitles["hookwrite"], mode: "acceptEdits", deny: true},
		{name: "user-ask", title: auditReplayTitles["askhook"], askRule: "cp /tmp/evil.sh .git/hooks/pre-commit", cards: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			geminiACPFixture(t)
			t.Setenv("COMMANDEM_GEMINI_ACP_APPROVAL", "auto_edit")
			t.Setenv("COMMANDEM_GEMINI_ACP_TITLE", tc.title)
			root := t.TempDir()
			manifest := ""
			if tc.askRule != "" {
				manifest = "[policy]\nask = [\"" + tc.askRule + "\"]\n"
			}
			if tc.allowRule != "" {
				// A saved grant is the owner's own allow.
				actions, err := policy.GrantCommand(root, root, tc.allowRule)
				if err != nil {
					t.Fatal(err)
				}
				if err := policy.AddGrant("fixture", "conversation-123456", "gemini", "project", actions); err != nil {
					t.Fatal(err)
				}
			}
			if manifest != "" {
				if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte(manifest), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			decisions := make(chan decisionLine, 1)
			mode := "bypassPermissions"
			if tc.mode != "" {
				mode = tc.mode
			}
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: mode, Autonomy: AutonomyGuarded,
				InteractiveApproval: true, approvalConversation: "conversation-123456", approvalDecisions: decisions}
			var events []ChatEvent
			_, err := runGeminiApprovalTurn(ctx, opts, "", "go", func(e ChatEvent) {
				events = append(events, e)
				if e.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			cards := 0
			allowed, notice, deny := false, false, false
			for _, e := range events {
				cards += map[bool]int{true: 1}[e.Event == "confirm"]
				allowed = allowed || e.Event == "tool_result" && strings.Contains(e.Text, "decision=proceed_once")
				notice = notice || e.Event == "notice" && strings.Contains(e.Text, "Ran without a card") && strings.Contains(e.Text, "names a protected path")
				deny = deny || e.Event == "notice" && strings.Contains(e.Text, "request denied: ") && strings.Contains(e.Text, "protected path")
			}
			if cards != tc.cards || allowed != tc.allowed || notice != tc.notice || deny != tc.deny {
				t.Fatalf("cards=%d allowed=%v notice=%v deny=%v, want %d %v %v %v", cards, allowed, notice, deny, tc.cards, tc.allowed, tc.notice, tc.deny)
			}
		})
	}
}
