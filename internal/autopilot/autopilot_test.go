package autopilot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestContainsSentinel(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"AUTOPILOT_DONE", true},
		{"all done\nAUTOPILOT_DONE", true},
		{"  AUTOPILOT_DONE  \n", true},
		{"I will output AUTOPILOT_DONE when finished", false}, // mid-sentence mention
		{"not done yet", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ContainsSentinel(c.text); got != c.want {
			t.Errorf("ContainsSentinel(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestRunStopsOnSentinel(t *testing.T) {
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		return "working...", "sess1", 0.01, nil
	}
	// Wrap so turn 3 emits the sentinel.
	n := 0
	wrapped := func(ctx context.Context, task, resume string) (string, string, float64, error) {
		n++
		if n == 3 {
			return "result\nAUTOPILOT_DONE", "sess1", 0.01, nil
		}
		return turn(ctx, task, resume)
	}
	out := Run(context.Background(), Config{Goal: "do x", MaxTurns: 10}, wrapped, Hooks{})
	if out.Reason != "sentinel" {
		t.Errorf("Reason = %q, want sentinel", out.Reason)
	}
	if out.Turns != 3 {
		t.Errorf("Turns = %d, want 3", out.Turns)
	}
}

func TestRunStopsOnMaxTurns(t *testing.T) {
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		return "still going", "s", 0.01, nil
	}
	out := Run(context.Background(), Config{Goal: "g", MaxTurns: 4}, turn, Hooks{})
	if out.Reason != "max-turns" || out.Turns != 4 {
		t.Errorf("Reason=%q Turns=%d, want max-turns/4", out.Reason, out.Turns)
	}
}

func TestRunStopsOnUntil(t *testing.T) {
	met := false
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		met = true // goal becomes satisfied after the first turn runs
		return "did work", "s", 0.01, nil
	}
	out := Run(context.Background(), Config{Goal: "g", MaxTurns: 10}, turn,
		Hooks{GoalMet: func() bool { return met }})
	if out.Reason != "until" {
		t.Errorf("Reason = %q, want until", out.Reason)
	}
	if out.Turns != 1 {
		t.Errorf("Turns = %d, want 1", out.Turns)
	}
}

func TestRunUntilAlreadyTrueSpendsNoTurns(t *testing.T) {
	called := 0
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		called++
		return "x", "s", 0.01, nil
	}
	out := Run(context.Background(), Config{Goal: "g"}, turn,
		Hooks{GoalMet: func() bool { return true }})
	if out.Reason != "until" || out.Turns != 0 || called != 0 {
		t.Errorf("an already-satisfied goal must run 0 turns: reason=%q turns=%d called=%d",
			out.Reason, out.Turns, called)
	}
}

func TestRunStopsOnBudget(t *testing.T) {
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		return "spending", "s", 0.50, nil
	}
	out := Run(context.Background(), Config{Goal: "g", MaxTurns: 100, MaxBudgetUSD: 1.0}, turn, Hooks{})
	if out.Reason != "budget" {
		t.Errorf("Reason = %q, want budget", out.Reason)
	}
	if out.Turns != 2 { // 0.50 + 0.50 = 1.0 >= cap
		t.Errorf("Turns = %d, want 2", out.Turns)
	}
}

func TestRunStopsOnKillSwitch(t *testing.T) {
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		return "x", "s", 0.01, nil
	}
	out := Run(context.Background(), Config{Goal: "g"}, turn,
		Hooks{ShouldStop: func() bool { return true }})
	if out.Reason != "stopped" || out.Turns != 0 {
		t.Errorf("kill switch should stop before turn 1: reason=%q turns=%d", out.Reason, out.Turns)
	}
}

func TestRunStopsOnError(t *testing.T) {
	turn := func(_ context.Context, _, _ string) (string, string, float64, error) {
		return "", "", 0, errors.New("claude exploded")
	}
	out := Run(context.Background(), Config{Goal: "g"}, turn, Hooks{})
	if out.Reason != "error" || out.Err == nil {
		t.Errorf("Reason=%q Err=%v, want error/non-nil", out.Reason, out.Err)
	}
}

// The first turn gets an empty resumeID; every later turn gets the session
// id returned by the first, so the conversation actually continues.
func TestRunChainsSessionViaResume(t *testing.T) {
	var resumes []string
	n := 0
	turn := func(_ context.Context, _, resume string) (string, string, float64, error) {
		resumes = append(resumes, resume)
		n++
		if n == 3 {
			return "AUTOPILOT_DONE", "sess-xyz", 0.01, nil
		}
		return "more", "sess-xyz", 0.01, nil
	}
	Run(context.Background(), Config{Goal: "g", MaxTurns: 10}, turn, Hooks{})
	if len(resumes) != 3 {
		t.Fatalf("expected 3 turns, got %d", len(resumes))
	}
	if resumes[0] != "" {
		t.Errorf("turn 1 resumeID = %q, want empty", resumes[0])
	}
	if resumes[1] != "sess-xyz" || resumes[2] != "sess-xyz" {
		t.Errorf("later turns must resume the session: %v", resumes)
	}
}

// The first turn's task carries the goal + the sentinel instruction;
// continuation turns carry the continuation prompt.
func TestRunFirstTurnCarriesGoal(t *testing.T) {
	var tasks []string
	n := 0
	turn := func(_ context.Context, task, _ string) (string, string, float64, error) {
		tasks = append(tasks, task)
		n++
		if n == 2 {
			return "AUTOPILOT_DONE", "s", 0.01, nil
		}
		return "more", "s", 0.01, nil
	}
	Run(context.Background(), Config{Goal: "refactor the parser", MaxTurns: 10}, turn, Hooks{})
	if !strings.Contains(tasks[0], "refactor the parser") || !strings.Contains(tasks[0], Sentinel) {
		t.Errorf("turn 1 task should carry goal + sentinel instruction, got %q", tasks[0])
	}
	if !strings.Contains(tasks[1], Sentinel) {
		t.Errorf("continuation task should mention the sentinel, got %q", tasks[1])
	}
}
