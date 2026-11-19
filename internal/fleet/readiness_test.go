package fleet

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestEvaluateReadinessUsesNewestTerminalEvidence(t *testing.T) {
	t0 := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		runs     []*agents.AgentRun
		receipts []agents.Receipt
		want     string
	}{
		{name: "empty is unknown", want: ReadinessUnknown},
		{
			name: "unrelated failure is unknown",
			runs: []*agents.AgentRun{{Phase: agents.Failed, Err: "tests failed", EndedAt: t0}},
			want: ReadinessUnknown,
		},
		{
			name: "authentication failure blocks",
			runs: []*agents.AgentRun{{Agent: "claude", Phase: agents.Failed, Err: "OAuth session expired and could not be refreshed", EndedAt: t0}},
			want: ReadinessBlocked,
		},
		{
			name: "later successful run clears block",
			runs: []*agents.AgentRun{
				{Agent: "claude", Phase: agents.Failed, Err: "not logged in", EndedAt: t0},
				{Agent: "claude", Phase: agents.Done, EndedAt: t0.Add(time.Minute)},
			},
			want: ReadinessReady,
		},
		{
			name:     "later completion receipt clears block",
			runs:     []*agents.AgentRun{{Agent: "claude", Phase: agents.Failed, Err: "not logged in", EndedAt: t0}},
			receipts: []agents.Receipt{{Agent: "claude", Reason: "verified", FinishedAt: t0.Add(time.Minute)}},
			want:     ReadinessReady,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluateReadiness(tc.runs, tc.receipts)
			if got.Status != tc.want {
				t.Fatalf("status = %q, want %q (%+v)", got.Status, tc.want, got)
			}
		})
	}
}
