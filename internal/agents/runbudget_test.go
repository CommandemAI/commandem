package agents

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunBudgetReserveSettleAcrossTurns(t *testing.T) {
	var persisted float64
	b := NewRunBudget(1, 0, 0, func(s float64, _ int) { persisted = s })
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
	b2 := NewRunBudget(1, 0, 0, nil)
	if err := b2.Settle(1.5, nil); err != nil {
		t.Fatalf("success must stay success: %v", err)
	}
}

func TestRunBudgetNeverExceedsTheBackstopAndCountsUnreported(t *testing.T) {
	b := NewRunBudget(100, 0, 0, nil)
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
	b := NewRunBudget(1, 0, 0, nil)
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

// Fail closed: once any turn's cost is unknown, no further turn starts, and
// the error says the spend could not be tracked and how much is known.
func TestRunBudgetFailsClosedOnUnknownCost(t *testing.T) {
	var gotSpent float64
	var gotUnreported int
	b := NewRunBudget(1, 0, 0, func(s float64, u int) { gotSpent, gotUnreported = s, u })
	_ = b.Settle(0.3, nil)
	_ = b.Settle(0, nil) // a turn that reported nothing
	if gotUnreported != 1 || gotSpent != 0.3 {
		t.Fatalf("persisted %v %v", gotSpent, gotUnreported)
	}
	_, err := b.Reserve()
	if !errors.Is(err, ErrRunBudget) || !strings.Contains(err.Error(), "could not be tracked") || !strings.Contains(err.Error(), "$0.30") {
		t.Fatalf("must refuse the next turn and say why: %v", err)
	}
	// A turn that died before its result event (stall kill, timeout, start
	// failure) reports no cost either, with an error.
	d := NewRunBudget(1, 0, 0, nil)
	_ = d.Settle(0, errors.New("killed: no output"))
	if _, err := d.Reserve(); !errors.Is(err, ErrRunBudget) {
		t.Fatalf("a turn killed before its result must stop the run: %v", err)
	}
	// A resumed run that already knew of an unreported turn stays closed.
	if _, err := NewRunBudget(1, 0.1, 1, nil).Reserve(); !errors.Is(err, ErrRunBudget) {
		t.Fatalf("resume must stay closed: %v", err)
	}
}

type quotaish struct{}

func (quotaish) Error() string { return "quota" }

// The original error stays inspectable through the budget wrap.
func TestRunBudgetSettleKeepsTheOriginalErrorInspectable(t *testing.T) {
	orig := quotaish{}
	err := NewRunBudget(0.5, 0, 0, nil).Settle(0.9, orig)
	var q quotaish
	if !errors.Is(err, ErrRunBudget) || !errors.As(err, &q) {
		t.Fatalf("both the budget stop and the original must be visible: %v", err)
	}
}
