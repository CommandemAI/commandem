package main

import (
	"context"
	"testing"
)

func TestAuditAutopilotBudgetKeepsObservedRetrySpendAcrossLoopContexts(t *testing.T) {
	dir := roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	prepare := autopilotBudgetContexts()
	ctx := prepare(context.Background(), 1, 0)
	turn := roleWorkerTurn(roleRow{Agent: "claude", Model: "sonnet", Account: "default"}, "role-fixture", dir, "", 0, false, nil)
	// Two actual provider invocations share one outer-loop context (the same
	// ledger used by quota/failover retries). The loop reports only its last
	// returned cost; its later context must retain both observed charges.
	for i := 0; i < 2; i++ {
		if _, _, _, err := turn(ctx, "owned fixture", ""); err != nil {
			t.Fatal(err)
		}
	}
	next := prepare(context.Background(), 1, .2)
	if _, _, _, err := turn(next, "owned next turn", ""); err != nil {
		t.Fatal(err)
	}
	got := budgetArgs(t, log)
	if len(got) != 3 || got[0] != "1.0000" || got[1] != "0.8000" || got[2] != "0.6000" {
		t.Fatalf("observed retry spend lost across contexts: %v", got)
	}
}
