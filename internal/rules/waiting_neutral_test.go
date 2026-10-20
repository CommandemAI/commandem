package rules

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func TestWaitingInputTagProviderNeutral(t *testing.T) {
	p := project.Project{ChatWaitingInput: true, ChatWaitingAgent: "codex"}
	if got := WaitingInputTag(p); got != "  (waiting for input)" {
		t.Fatalf("neutral waiting tag = %q", got)
	}
	p.ChatWaitingInput = false
	if got := WaitingInputTag(p); got != "" {
		t.Fatalf("quiet tag = %q", got)
	}
	p.Claude = &project.ClaudeStatus{WaitingInput: true}
	if got := WaitingInputTag(p); got != "  (waiting for input)" {
		t.Fatalf("legacy Claude waiting tag changed: %q", got)
	}
}
