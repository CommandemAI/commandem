package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

func handoffRestartAtNextIdleTurnEnd(t *testing.T, opts ChatOpts, carry carryPlan, tokens int) compactDecision {
	t.Helper()
	tr := newCompactTracker(testPolicy())
	noteStartHandoff(tr, opts, carry)
	return turnEnd(tr, tokens)
}

func TestRoleChangeOnALargeLaneRestartsAtTheNextTurnEnd(t *testing.T) {
	opts := ChatOpts{ResumeID: "s1", LaneRole: contract.LaneRoleCoordinator, PriorLaneRole: contract.LaneRoleWorker}
	if d := handoffRestartAtNextIdleTurnEnd(t, opts, carryPlan{}, 260000); !d.Send || d.Action != compactActionRestart || d.Reason != "handoff" {
		t.Fatalf("a role change past the boundary restarts at the next turn end: %+v", d)
	}
}

func TestAccountSwitchCarryOnALargeLaneRestartsAtTheNextTurnEnd(t *testing.T) {
	opts := ChatOpts{ResumeID: "s1", Account: "work"}
	if d := handoffRestartAtNextIdleTurnEnd(t, opts, carryPlan{Handled: true}, 260000); !d.Send || d.Action != compactActionRestart || d.Reason != "handoff" {
		t.Fatalf("an account-switch carry past the boundary restarts: %+v", d)
	}
}

func TestHandoffControls(t *testing.T) {
	changed := ChatOpts{ResumeID: "s1", LaneRole: contract.LaneRoleCoordinator, PriorLaneRole: contract.LaneRoleWorker}
	if d := handoffRestartAtNextIdleTurnEnd(t, changed, carryPlan{}, 50000); d.Send {
		t.Fatalf("small context never restarts: %+v", d)
	}
	same := ChatOpts{ResumeID: "s1", LaneRole: contract.LaneRoleWorker, PriorLaneRole: contract.LaneRoleWorker}
	if d := handoffRestartAtNextIdleTurnEnd(t, same, carryPlan{}, 260000); d.Send {
		t.Fatalf("no change, no restart: %+v", d)
	}
	unknown := ChatOpts{ResumeID: "s1", LaneRole: contract.LaneRoleWorker}
	if d := handoffRestartAtNextIdleTurnEnd(t, unknown, carryPlan{}, 260000); d.Send {
		t.Fatalf("an unknown prior role is not a change: %+v", d)
	}
	fresh := ChatOpts{LaneRole: contract.LaneRoleCoordinator, PriorLaneRole: contract.LaneRoleWorker}
	if d := handoffRestartAtNextIdleTurnEnd(t, fresh, carryPlan{}, 260000); d.Send {
		t.Fatalf("a fresh session has nothing to hand off: %+v", d)
	}
	// Mid-turn never: tool and message events after the handoff decide nothing.
	tr := newCompactTracker(testPolicy())
	noteStartHandoff(tr, changed, carryPlan{})
	for _, e := range []ChatEvent{{Event: "message", Role: "assistant", Text: "x"}, {Event: "tool", Tool: "Bash", ToolID: "1", ToolInput: "ls"}, {Event: "tool_result", ToolID: "1"}} {
		if d := tr.Observe(e); d.Send {
			t.Fatalf("a mid-turn event decided a restart: %+v", d)
		}
	}
	if d := turnEnd(tr, 260000); !d.Send || d.Action != compactActionRestart {
		t.Fatalf("the turn end after those events restarts: %+v", d)
	}
	// The handoff is consumed once.
	if d := turnEnd(tr, 270000); d.Send && d.Reason == "handoff" {
		t.Fatalf("a handoff restarts only once: %+v", d)
	}
}
