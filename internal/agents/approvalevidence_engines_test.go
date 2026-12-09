package agents

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// Codex, Grok and Gemini engine approval cards must journal the same fields
// the Claude gate does (command_head, reason), so `approvals --history`
// covers every engine, not only Claude.
func TestEngineApprovalCardsJournalCommandHeadAndReason(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		card     ChatEvent
		head     string
		reason   string
	}{
		{"codex", "codex", ChatEvent{Event: "confirm", Tool: "Bash", approvalAuditInput: "git rebase -i main", approvalPolicyCause: CauseAskRule}, "git rebase", CauseAskRule},
		{"grok", "grok", ChatEvent{Event: "confirm", Tool: "Bash", approvalAuditInput: "ls -la /tmp"}, "ls", CauseUnknown},
		{"gemini", "gemini", ChatEvent{Event: "confirm", Tool: "Bash", approvalAuditInput: "npm install left-pad", Floor: true}, "npm install", CauseHardFloor},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "approval.jsonl")
			journal := interactionevents.Journal{Path: path, MaxLines: 20, Now: time.Now}
			evidence := interactionevents.NewApprovalLifecycle(interactionevents.ApprovalContext{
				ID: tc.name + "-1", Provider: approvalProvider(tc.provider),
				ActionClass: approvalActionClass(tc.card.Tool), Journal: &journal,
			})
			recordApproval(evidence, "requested", "", "provider", "", "provider")
			recordEnginePresented(evidence, tc.card)
			events, _ := interactionevents.Read(path)
			if len(events) != 2 {
				t.Fatalf("events=%+v", events)
			}
			got := events[1]
			if got.Stage != "presented" || got.CommandHead != tc.head || got.Reason != tc.reason {
				t.Fatalf("presented row = stage %q head %q reason %q; want head %q reason %q",
					got.Stage, got.CommandHead, got.Reason, tc.head, tc.reason)
			}
			if got.Provider != tc.provider {
				t.Fatalf("provider=%q want %q", got.Provider, tc.provider)
			}
		})
	}
}
