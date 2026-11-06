package agents

import (
	"context"
	"errors"
	"testing"
)

func TestAuditQuotaRefusalZeroCostDoesNotPoisonLedger(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		unknown      int
		spent        float64
	}{
		{"reported_zero", `{"type":"result","is_error":false,"result":"","total_cost_usd":0}`, 0, 0},
		{"missing_cost", `{"type":"result","is_error":false,"result":""}`, 1, 0},
		{"spent_before_quota", `{"type":"result","is_error":false,"result":"","total_cost_usd":0.25}`, 0, 0.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			blocked := `{"type":"rate_limit_event","rate_limit_info":{"status":"blocked","rateLimitType":"seven_day","resetsAt":1790000000}}`
			t.Setenv("COMMANDEM_CLAUDE_BIN", fakeAgentBin(t, "claude-fixture", blocked, tc.result))
			budget := NewRunBudget(1, 0, 0, nil)
			_, _, cost, err := RunTurn(WithRunBudget(context.Background(), budget), t.TempDir(), "task", "plan", "", "", "", 0, false, nil)
			var q *QuotaExhaustedError
			if !errors.As(err, &q) || cost != tc.spent {
				t.Fatalf("premise failed: refusal cost=%v err=%v", cost, err)
			}
			t.Logf("confirmed refused turn returns cost=%v; explicit cost distinguishes zero from absent", cost)
			if budget.Unreported() != tc.unknown || budget.Spent() != tc.spent {
				t.Fatalf("quota poisoned ledger: spent=%v unreported=%d", budget.Spent(), budget.Unreported())
			}
			rem, err := budget.Reserve()
			if tc.unknown > 0 {
				if !errors.Is(err, ErrRunBudget) {
					t.Fatal("unknown cost must fail closed")
				}
			} else if err != nil || rem != 1-tc.spent {
				t.Fatalf("retry cannot resume: remaining=%v err=%v", rem, err)
			}
		})
	}
}
