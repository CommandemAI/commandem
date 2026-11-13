package agents

import "testing"

func TestSingleInvocationPostureHasNoTurnCap(t *testing.T) {
	if got := PostureFor("codex", false, "").SingleInvocation().OperativeCap; got != "none" {
		t.Errorf("codex runner posture cap = %q, want none (the runner has no turn cap)", got)
	}
	if got := PostureFor("codex", false, "").OperativeCap; got != "turns" {
		t.Errorf("autopilot/fan-out posture keeps turns (--max-turns), got %q", got)
	}
	if got := PostureFor("claude", false, "acceptEdits").SingleInvocation().OperativeCap; got != "budget" {
		t.Errorf("claude keeps its budget cap, got %q", got)
	}
}
