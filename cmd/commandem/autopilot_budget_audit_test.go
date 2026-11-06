package main

import (
	"os"
	"testing"
)

func TestAuditAutopilotPassesRemainingBudgetToProvider(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	bin, log := budgetFakeClaude(t, "0.4")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	code, out, diag := roleVerb(t, "autopilot", "role-fixture", "bounded fixture", "--yes", "--seed=false", "--max-turns", "2", "--max-budget-usd", "1")
	got := budgetArgs(t, log)
	if len(got) != 2 || got[0] != "1.0000" || got[1] != "0.6000" {
		t.Fatalf("provider budgets=%v exit=%d: %s %s", got, code, out, diag)
	}
	if code != 4 {
		t.Errorf("two unfinished turns exit=%d", code)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal("owned executable disappeared")
	}
}

func TestAuditAutopilotUnknownSpendStopsBeforeAnotherProvider(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	bin, log := budgetFakeClaude(t, "0")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	code, out, diag := roleVerb(t, "autopilot", "role-fixture", "bounded fixture", "--yes", "--seed=false", "--max-turns", "3", "--max-budget-usd", "1")
	if got := budgetArgs(t, log); len(got) != 1 {
		t.Fatalf("unknown spend started %d providers: %s %s", len(got), out, diag)
	}
	if code != 3 {
		t.Errorf("unknown spend budget exit=%d: %s %s", code, out, diag)
	}
}
