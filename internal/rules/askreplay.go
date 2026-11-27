package rules

import (
	"time"

	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/project"
)

// The names of the rules that can make asksOwner true. They label an owner's
// attention feedback so a false flag is counted against the rule that fired.
const (
	AskRuleEndedEarly       = "ended_early"
	AskRuleOptions          = continuation.HaltOptions
	AskRuleAwaitingDecision = continuation.HaltAwaitingDecision
)

// ReplayAsk judges one stored assistant turn with the live asksOwner policy:
// it builds the minimal session that asksOwner reads (the agent spoke last,
// idle past the stall window, nothing in flight) and returns whether the turn
// is flagged as asking the owner, and which rule fired. Deterministic and
// transcript-only; no model output. It exists so a labeled corpus of owner
// feedback can be replayed through the same function the inbox uses, so a
// rule change that misclassifies an example fails a test.
func ReplayAsk(tail string, endedEarly bool) (asks bool, rule string) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	p := project.Project{
		Claude: &project.ClaudeStatus{
			WaitingInput:      true,
			WaitingSince:      now.Add(-stallMaxAge / 2),
			LastRole:          "assistant",
			LastAssistantTail: tail,
			EndedEarly:        endedEarly,
		},
	}
	if !asksOwner(p, now) {
		return false, ""
	}
	if endedEarly {
		return true, AskRuleEndedEarly
	}
	return true, continuation.HaltReason(tail)
}
