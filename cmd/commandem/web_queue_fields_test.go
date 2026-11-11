package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// TestRunToWebJSONCarriesAgentMissionAndEnqueueTime pins the three additive
// RunRow fields the web Fleet screen renders (agent, Mission, when staged).
// Trigger: the web queue row showed phase/project/task only, so a phone could
// not tell which engine or Mission a run belonged to. Zero values stay
// omitted (empty strings), never a zero-time sentinel.
func TestRunToWebJSONCarriesAgentMissionAndEnqueueTime(t *testing.T) {
	at := time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC)
	run := &agents.AgentRun{
		RunID: "r1", Project: "alpha", Task: "t", Phase: agents.Queued,
		Agent: "codex", MissionRef: "alpha@m-12345678", EnqueuedAt: at,
	}
	got := runToWebJSON(run, "", "")
	if got.Agent != "codex" || got.MissionRef != "alpha@m-12345678" || got.EnqueuedAt != "2026-11-10T08:30:00Z" {
		t.Fatalf("fields = %q %q %q", got.Agent, got.MissionRef, got.EnqueuedAt)
	}
	bare := runToWebJSON(&agents.AgentRun{RunID: "r2", Project: "alpha", Phase: agents.Queued}, "", "")
	if bare.Agent != "" || bare.MissionRef != "" || bare.EnqueuedAt != "" {
		t.Fatalf("unset fields must stay empty: %+v", bare)
	}
}
