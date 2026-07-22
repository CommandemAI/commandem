package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// rowFromTokens maps the tokens engine row into the frozen costRow shape.
// input_tokens must fold cache (total minus output) to preserve the field's
// long-standing "context billed" meaning; est_cost_usd carries through the
// cache-aware cost. (Pricing correctness itself is covered by
// internal/tokens/tokens_test.go.)
func TestRowFromTokens(t *testing.T) {
	r := tokens.Row{
		Label:    "demo",
		Sessions: 2,
		Usage:    tokens.Usage{Input: 1000, Output: 300, CacheCreate: 200, CacheRead: 5000},
		CostUSD:  1.23,
	}
	got := rowFromTokens(r)
	if got.Name != "demo" || got.Sessions != 2 {
		t.Errorf("name/sessions = %q/%d, want demo/2", got.Name, got.Sessions)
	}
	// input_tokens folds cache: total(6500) - output(300) = 6200.
	if got.InputTokens != 6200 {
		t.Errorf("InputTokens = %d, want 6200 (folds cache)", got.InputTokens)
	}
	if got.OutputTokens != 300 {
		t.Errorf("OutputTokens = %d, want 300", got.OutputTokens)
	}
	if got.EstCostUSD != 1.23 {
		t.Errorf("EstCostUSD = %v, want 1.23", got.EstCostUSD)
	}
}

func TestParsePeriodForCost(t *testing.T) {
	// parsePeriod is defined in time.go; verify it handles the
	// formats cost.go passes.
	tests := []string{"7d", "30d", "168h", "1h"}
	for _, s := range tests {
		ts, err := parsePeriod(s)
		if err != nil {
			t.Errorf("parsePeriod(%q) error: %v", s, err)
			continue
		}
		if ts.IsZero() {
			t.Errorf("parsePeriod(%q) returned zero time", s)
		}
	}
}
