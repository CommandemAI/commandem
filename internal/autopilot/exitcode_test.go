package autopilot

import (
	"context"
	"errors"
	"testing"
)

func TestOutcomeExitCodesKeepCompletionAndBackstopsDistinct(t *testing.T) {
	for _, tc := range []struct {
		out  Outcome
		code int
	}{
		{Outcome{Reason: "sentinel"}, ExitGoalReached},
		{Outcome{Reason: "verified", VerifyFails: 3}, ExitGoalReached},
		{Outcome{Reason: "until"}, ExitGoalReached},
		{Outcome{Reason: "budget"}, ExitBudget},
		{Outcome{Reason: "budget", Err: errors.New("spend cannot be tracked")}, ExitBudget},
		{Outcome{Reason: "max-turns"}, ExitTurnCap},
		{Outcome{Reason: "max-turns", VerifyFails: 1}, ExitVerifyExhausted},
		{Outcome{Reason: "blocked"}, ExitBlocked},
		{Outcome{Reason: "stopped", Err: context.Canceled}, ExitStopped},
		{Outcome{Reason: "quota_exhausted"}, ExitRunError},
		{Outcome{Reason: "error", Err: errors.New("fixture")}, ExitRunError},
		{Outcome{Reason: "read-only-diverged"}, ExitRunError},
		{Outcome{Reason: "future-reason"}, ExitRunError},
		{Outcome{Reason: "verified", Err: errors.New("contradictory error")}, ExitRunError},
	} {
		if got := tc.out.ExitCode(); got != tc.code {
			t.Errorf("%+v exit %d want %d", tc.out, got, tc.code)
		}
	}
}
