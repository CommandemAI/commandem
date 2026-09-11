package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// The timeline formatters (phase 382) join a run's lifecycle with its receipt.
// Pure functions, unit-tested -- the render is what the app Run view and the
// SSH `queue --timeline` both draw from.
func TestRunTimelineLine(t *testing.T) {
	now := time.Now()
	r := agents.AgentRun{
		RunID: "1699999999-abcdef012345", Project: "beacon", Phase: agents.Done,
		Kind: "conduct", StartedAt: now.Add(-90 * time.Second), EndedAt: now,
	}
	rc := agents.Receipt{RunID: r.RunID, Turns: 7, CostUSD: 1.25, Graded: "pass", DurationS: 90}
	line := runTimelineLine(r, rc)
	for _, want := range []string{"beacon", "done", "90s", "7t", "$1.25", "✓check"} {
		if !strings.Contains(line, want) {
			t.Errorf("timeline line missing %q:\n%s", want, line)
		}
	}
	// A FAILED grade badges the lane so review is drawn to it.
	rc.Graded = "fail"
	if !strings.Contains(runTimelineLine(r, rc), "✗check-FAILED") {
		t.Error("failed grade not badged on the lane")
	}
}

func TestRunTimelineDetail(t *testing.T) {
	now := time.Now()
	r := agents.AgentRun{
		RunID: "run-x", Project: "beacon", Phase: agents.Done, Kind: "orchestrate",
		Task: "add the parser", EnqueuedAt: now.Add(-2 * time.Minute),
		StartedAt: now.Add(-90 * time.Second), EndedAt: now, WorktreeBranch: "orch-beacon-1",
	}
	rc := agents.Receipt{RunID: "run-x", Turns: 5, CostUSD: 0.8, VerifyFails: 2,
		Graded: "fail", GradeDetail: "build failed: undefined X"}
	d := runTimelineDetail(r, rc)
	for _, want := range []string{"Run run-x", "beacon · orchestrate", "add the parser",
		"5 turns", "2 verify-rejects", "orch-beacon-1", "✗check-FAILED", "build failed"} {
		if !strings.Contains(d, want) {
			t.Errorf("detail missing %q:\n%s", want, d)
		}
	}
}
