package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestReviewedRelayHookPreservesTaskOnlyWhenNoExactReviewExists(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	run := &agents.AgentRun{RunID: "no-review"}
	hooks := reviewedRelayHooksForRun(run)
	prepared, err := hooks.Prepare(agents.FailoverTransition{RelayID: "relay-1"},
		roleRow{Agent: "claude", Account: "primary"}, roleRow{Agent: "codex", Account: "spare"})
	if err != nil || prepared != nil {
		t.Fatalf("missing optional review prepared=%+v err=%v", prepared, err)
	}
}
