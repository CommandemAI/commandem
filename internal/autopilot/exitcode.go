package autopilot

// Process exit codes for completed foreground autopilot runs. Usage/argument
// refusal remains the CLI's existing 2, before the loop starts. Zero means a
// declared completion condition, not an independent proof of the deliverable.
const (
	ExitGoalReached     = 0
	ExitRunError        = 1
	ExitBudget          = 3
	ExitTurnCap         = 4
	ExitVerifyExhausted = 5
	ExitBlocked         = 6
	ExitStopped         = 130
)

// IsCompletionReason is the loop's existing declared-success vocabulary.
// Receipts keep these original reason strings; no JSON fields are added.
func IsCompletionReason(reason string) bool {
	switch reason {
	case "sentinel", "verified", "until":
		return true
	default:
		return false
	}
}

// ExitCode distinguishes an unmet goal/backstop from declared completion.
// A rejected verifier followed by a real completion is still success; only
// exhausting the turn cap with rejected completions is verify-exhausted.
func (o Outcome) ExitCode() int {
	if o.Err != nil && o.Reason != "stopped" && o.Reason != "budget" {
		return ExitRunError
	}
	if IsCompletionReason(o.Reason) {
		return ExitGoalReached
	}
	switch o.Reason {
	case "budget":
		return ExitBudget
	case "max-turns":
		if o.VerifyFails > 0 {
			return ExitVerifyExhausted
		}
		return ExitTurnCap
	case "blocked":
		return ExitBlocked
	case "stopped":
		return ExitStopped
	default:
		return ExitRunError
	}
}
