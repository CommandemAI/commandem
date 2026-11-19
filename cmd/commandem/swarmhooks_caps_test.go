package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestFleetWorkerHooksReadCapsOverride(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	id := ""
	h := fleetWorkerHooks("project", func() string { return id }, nil)
	if h.Caps == nil {
		t.Fatal("missing Caps hook")
	}
	for _, runID := range []string{"", "unknown"} {
		id = runID
		if _, _, ok := h.Caps(); ok {
			t.Fatalf("override for %q", id)
		}
	}
	id = "run-1"
	for _, want := range []agents.CapsOverride{{MaxTurns: 40, MaxBudgetUSD: 5}, {MaxTurns: 2, MaxBudgetUSD: .5}} {
		if err := agents.WriteCapsOverride(id, want); err != nil {
			t.Fatal(err)
		}
		turns, budget, ok := h.Caps()
		if !ok || turns != want.MaxTurns || budget != want.MaxBudgetUSD {
			t.Fatalf("got %d %g %v", turns, budget, ok)
		}
	}
	if _, _, ok := fleetWorkerHooks("project", nil, nil).Caps(); ok {
		t.Fatal("nil run id has override")
	}
}
