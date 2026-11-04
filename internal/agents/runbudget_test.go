package agents

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunBudgetReserveSettleAcrossTurns(t *testing.T) {
	var persisted float64
	b := NewRunBudget(1, 0, func(s float64) { persisted = s })
	rem, err := b.Reserve()
	if err != nil || rem != 1 {
		t.Fatalf("first reserve %v %v", rem, err)
	}
	if err := b.Settle(0.4, nil); err != nil {
		t.Fatal(err)
	}
	rem, _ = b.Reserve()
	if rem < 0.599 || rem > 0.601 || persisted != 0.4 {
		t.Fatalf("remaining %v persisted %v", rem, persisted)
	}
	// A failing turn that takes the total past the cap is a budget stop.
	err = b.Settle(0.7, errors.New("claude failed"))
	if !errors.Is(err, ErrRunBudget) || !strings.Contains(err.Error(), "claude failed") {
		t.Fatalf("settle: %v", err)
	}
	if _, err := b.Reserve(); !errors.Is(err, ErrRunBudget) {
		t.Fatalf("exhausted run must start no further turn: %v", err)
	}
	// A turn that succeeded past the cap is not rewritten into a failure.
	b2 := NewRunBudget(1, 0, nil)
	if err := b2.Settle(1.5, nil); err != nil {
		t.Fatalf("success must stay success: %v", err)
	}
}

func TestRunBudgetNeverExceedsTheBackstopAndCountsUnreported(t *testing.T) {
	b := NewRunBudget(100, 0, nil)
	if rem, _ := b.Reserve(); rem != 5 {
		t.Fatalf("a turn must never be handed more than the backstop, got %v", rem)
	}
	_ = b.Settle(0, nil)
	if b.Unreported() != 1 {
		t.Fatal("a turn with no reported cost is unenforceable and must be counted")
	}
}

func TestRunBudgetCarriedByContextAndArgRewrite(t *testing.T) {
	if RunBudgetFrom(context.Background()) != nil {
		t.Fatal("no ledger by default")
	}
	b := NewRunBudget(1, 0, nil)
	if RunBudgetFrom(WithRunBudget(context.Background(), b)) != b {
		t.Fatal("ledger lost")
	}
	args := claudeArgs(t.TempDir(), "task", "plan", "", "", false, nil)
	setMaxBudgetArg(args, 0.25)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--max-budget-usd 0.2500") || strings.Contains(joined, "--max-budget-usd 5") {
		t.Fatalf("rewrite: %s", joined)
	}
}
