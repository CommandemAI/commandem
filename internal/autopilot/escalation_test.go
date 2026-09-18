package autopilot

import (
	"context"
	"strings"
	"testing"
)

func TestAutopilotEscalatesOnce(t *testing.T) {
	workerCalls, superCalls := 0, 0
	worker := func(_ context.Context, task, sid string) (string, string, float64, error) {
		workerCalls++
		if workerCalls == 1 {
			if sid != "" {
				t.Fatal(sid)
			}
			return "ESCALATE: choose the architecture", "worker-session", 1, nil
		}
		if sid != "worker-session" {
			t.Fatalf("worker resumed on %q", sid)
		}
		if workerCalls == 2 {
			if !strings.Contains(task, "super guidance") {
				t.Fatal(task)
			}
			return "ESCALATE: again", "worker-session", 1, nil
		}
		return Sentinel, "worker-session", 1, nil
	}
	super := func(_ context.Context, task, sid string) (string, string, float64, error) {
		superCalls++
		if sid != "" || !strings.Contains(task, "choose the architecture") {
			t.Fatalf("%s / %s", task, sid)
		}
		return "super guidance\n" + Sentinel, "super-session", 2, nil
	}
	out := Run(context.Background(), Config{Goal: "build the feature", MaxTurns: 5}, worker, Hooks{Escalate: super})
	if superCalls != 1 || workerCalls != 3 || out.Turns != 4 || out.CostUSD != 5 || out.Reason != "sentinel" || out.SessionID != "worker-session" {
		t.Fatalf("%+v, worker=%d super=%d", out, workerCalls, superCalls)
	}
	for _, cfg := range []Config{{MaxTurns: 1}, {MaxTurns: 5, MaxBudgetUSD: 1}} {
		workerCalls, superCalls = 0, 0
		out = Run(context.Background(), cfg, worker, Hooks{Escalate: super})
		if superCalls != 0 {
			t.Fatalf("escalation bypassed cap: %+v", out)
		}
	}
	if EscalationQuestion("I mention ESCALATE: inline") != "" {
		t.Fatal("inline mention routed")
	}
}
