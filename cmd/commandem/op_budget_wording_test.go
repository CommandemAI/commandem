package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/operation"
)

// The operation-wide budget is a planning figure: nothing sums lane spend into
// it or halts dispatch at it. The authorization prompt, shown to the owner at
// the one authorization event, must not read as a spending ceiling, and an
// unset budget (0) must not read as "up to $0.00".
func TestOpAuthorizationPromptDoesNotPresentBudgetAsEnforcedCap(t *testing.T) {
	for _, tc := range []struct {
		name   string
		budget float64
		want   string
	}{
		{"declared", 7.5, "planning budget $7.50, an estimate and not an enforced cap; per-run caps still apply to each lane"},
		{"unset", 0, "no operation budget declared; per-run caps still apply to each lane"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := opRouteAuthFixtureNew(t)
			op := f.draft(t, "claude", "sonnet", "default", true, false)
			if err := operation.Open().Update(op.ID, func(o *operation.Operation) error { o.TotalBudgetUSD = tc.budget; return nil }); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			opRouteAdmissionExecute(t, strings.NewReader("n\n"), &out, "op", "start", op.ID)
			got := out.String()
			if !strings.Contains(got, "Authorize "+op.ID) {
				t.Fatalf("SETUP_INVALID: no authorization prompt:\n%s", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("prompt lacks %q:\n%s", tc.want, got)
			}
			if strings.Contains(got, "up to $") {
				t.Errorf("prompt still presents the budget as a ceiling:\n%s", got)
			}
		})
	}
}

func TestOpPlanBudgetFlagHelpSaysNotEnforced(t *testing.T) {
	var out bytes.Buffer
	opRouteAdmissionExecute(t, strings.NewReader(""), &out, "op", "--help")
	got := out.String()
	if !strings.Contains(got, "NOT an enforced cap") || strings.Contains(got, "operation-wide USD cap (0 = none)") {
		t.Errorf("--budget help still reads as a hard cap:\n%s", got)
	}
}
