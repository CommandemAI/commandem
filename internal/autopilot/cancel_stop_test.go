package autopilot

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAutopilotCancellationDuringTurnIsStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := Run(ctx, Config{Goal: "fixture", MaxTurns: 2}, func(context.Context, string, string) (string, string, float64, error) {
		cancel()
		return "", "", 0, context.Canceled
	}, Hooks{})
	if out.Reason != "stopped" {
		t.Fatalf("reason=%q want=stopped", out.Reason)
	}
}

func TestAutopilotExpiredDeadlineIsNotAHumanStop(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	out := Run(ctx, Config{Goal: "fixture", MaxTurns: 1}, func(context.Context, string, string) (string, string, float64, error) {
		t.Fatal("expired deadline must not start a turn")
		return "", "", 0, nil
	}, Hooks{})
	if out.Reason != "error" || out.ExitCode() != ExitRunError {
		t.Fatalf("deadline %+v exit=%d, want error/1", out, out.ExitCode())
	}
}

func TestProviderCancellationWithoutStopSignalIsAnError(t *testing.T) {
	out := Run(context.Background(), Config{Goal: "fixture", MaxTurns: 1}, func(context.Context, string, string) (string, string, float64, error) {
		return "", "", 0, context.Canceled
	}, Hooks{})
	if out.Reason != "error" || out.ExitCode() != ExitRunError {
		t.Fatalf("unobserved stop %+v exit=%d", out, out.ExitCode())
	}
}

func TestObservedKillDuringFailedTurnRemainsAHumanStop(t *testing.T) {
	stopped := false
	out := Run(context.Background(), Config{Goal: "fixture", MaxTurns: 1}, func(context.Context, string, string) (string, string, float64, error) {
		stopped = true
		return "", "", 0, errors.New("fixture interrupted")
	}, Hooks{ShouldStop: func() bool { return stopped }})
	if out.Reason != "stopped" || out.ExitCode() != ExitStopped {
		t.Fatalf("observed stop %+v exit=%d", out, out.ExitCode())
	}
}

func TestObservedStopAtLastTurnIsNotHiddenByABackstop(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		cost       float64
		verify     bool
		want       int
	}{
		{name: "turn cap", text: "working", want: ExitStopped},
		{name: "budget", text: "working", cost: .02, want: ExitStopped},
		{name: "rejected verify", text: "AUTOPILOT_DONE", verify: true, want: ExitStopped},
		{name: "goal reached", text: "AUTOPILOT_DONE", want: ExitGoalReached},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stopped := false
			h := Hooks{ShouldStop: func() bool { return stopped }}
			if tc.verify {
				h.Verify = func() (bool, string) { return false, "fixture rejection" }
			}
			out := Run(context.Background(), Config{Goal: "fixture", MaxTurns: 1, MaxBudgetUSD: .01}, func(context.Context, string, string) (string, string, float64, error) {
				stopped = true
				return tc.text, "", tc.cost, nil
			}, h)
			if out.ExitCode() != tc.want {
				t.Errorf("reason=%s exit=%d want=%d", out.Reason, out.ExitCode(), tc.want)
			}
		})
	}
}
