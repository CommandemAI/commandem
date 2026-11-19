package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestEvidenceDecisionsForRunWindow(t *testing.T) {
	start := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	run := agents.AgentRun{Project: "Commandem", StartedAt: start, EndedAt: start.Add(5 * time.Minute)}
	all := []evidenceDecision{
		{TS: start.Add(time.Minute).Format(time.RFC3339), Project: "Commandem", Decision: "allow"},
		{TS: start.Add(time.Minute).Format(time.RFC3339), Project: "Other", Decision: "deny"},
		{TS: start.Add(10 * time.Minute).Format(time.RFC3339), Project: "Commandem", Decision: "deny"},
		{TS: "bad", Project: "Commandem", Decision: "deny"},
	}
	got := evidenceDecisionsFor(run, all)
	if len(got) != 1 || got[0].Decision != "allow" {
		t.Fatalf("decisions = %+v", got)
	}
}

func TestEvidenceBundleCarriesProfileAttribution(t *testing.T) {
	b, err := json.Marshal(runEvidenceBundle{
		Run:     agents.AgentRun{RunID: "run-1", Account: "work"},
		Receipt: &agents.Receipt{RunID: "run-1", Account: "work"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), `"account":"work"`); got != 2 {
		t.Fatalf("account attribution occurrences = %d, want run and receipt: %s", got, b)
	}
}
