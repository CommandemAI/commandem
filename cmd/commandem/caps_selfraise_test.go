package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestAgentWrittenCapsOverrideCannotRaise pins audit finding 1: a
// bypass-mode agent can write <support>/caps/<run>.json with ordinary write
// tools. Written that way (no commandem verb involved), a raise must not lift
// the run past the caps it was authorized with.
func TestAgentWrittenCapsOverrideCannotRaise(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	const run = "run-selfraise"
	p := filepath.Join(support.Path("caps"), run+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"max_turns":100000,"max_budget_usd":1000000000,"updated_at":"2026-10-13T00:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := agents.ReadCapsOverride(run); !ok {
		t.Fatal("fixture override not readable")
	}
	turns := 0
	out := autopilot.Run(context.Background(), autopilot.Config{Goal: "g", MaxTurns: 2, MaxBudgetUSD: 1},
		func(context.Context, string, string) (string, string, float64, error) {
			turns++
			return "working", "s", .3, nil
		},
		fleetWorkerHooks("p", func() string { return run }, nil))
	if out.Turns != 2 || out.Reason != "max-turns" {
		t.Fatalf("agent-written override lifted the caps: %+v", out)
	}
}

// TestFinishFleetRunRemovesCapsOverride pins audit finding 4.
func TestFinishFleetRunRemovesCapsOverride(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	r := &agents.AgentRun{RunID: "run-caps-cleanup", Project: "p", Phase: agents.Executing}
	if err := st.PutRun(r); err != nil {
		t.Fatal(err)
	}
	if err := agents.WriteCapsOverride(r.RunID, agents.CapsOverride{MaxTurns: 3}); err != nil {
		t.Fatal(err)
	}
	finishFleetRun(st, r, orchestrate.SubResult{Reason: "verified"})
	if _, ok, _ := agents.ReadCapsOverride(r.RunID); ok {
		t.Fatal("caps override survived the run's end")
	}
}
