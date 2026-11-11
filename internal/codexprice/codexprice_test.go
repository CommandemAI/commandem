package codexprice

import (
	"math"
	"strings"
	"testing"
)

func c(v int64) *int64 { return &v }

func near(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 1e-9 {
		t.Fatalf("want %.4f got %v", want, got)
	}
}

// 1M input of which 900k cached, 100k output on gpt-6.1-sol:
// 0.1M fresh*2.00 + 0.9M cached*0.10 + 0.1M out*10 = 0.2+0.09+1.0.
func TestEstimateUsesCachedRateWhenSplitKnown(t *testing.T) {
	e := Estimate("codex", "gpt-6.1-sol", "", 1_000_000, c(900_000), 100_000)
	near(t, e.USD, 1.29)
	if e.State != StateEstimated {
		t.Fatal(e)
	}
}

// The recorded input_tokens INCLUDES cached; fresh is input - cached exactly once.
func TestEstimateSubtractsCachedExactlyOnce(t *testing.T) {
	e := Estimate("codex", "gpt-6.1-sol", "", 800_000, c(800_000), 0)
	near(t, e.USD, 0.08) // all cached: no fresh input left
	e = Estimate("codex", "gpt-6.1-sol", "", 800_000, c(0), 0)
	near(t, e.USD, 1.6) // a recorded zero is a known split, not unknown
}

// No split recorded: there is no uncached upper bound any more.
func TestNoSplitMeansNoEstimate(t *testing.T) {
	e := Estimate("codex", "gpt-6.1-sol", "", 1_000_000, nil, 100_000)
	if e.USD != nil || e.State != StateNoSplit {
		t.Fatalf("%+v", e)
	}
	if got := e.Label(); got != "no estimate (cache split not recorded)" {
		t.Fatal(got)
	}
}

func TestInconsistentSplitIsNotPriced(t *testing.T) {
	if e := Estimate("codex", "gpt-6.1-sol", "", 100, c(200), 0); e.USD != nil || e.State != StateNoSplit {
		t.Fatalf("cached > input must not be priced: %+v", e)
	}
}

func TestActualModelWinsAndBasisSaysWhich(t *testing.T) {
	e := Estimate("codex", "gpt-6-sol", "gpt-6.1-sol", 1_000_000, c(0), 0)
	near(t, e.USD, 2.0)
	if !strings.Contains(e.Basis, "ACTUAL model gpt-6.1-sol") {
		t.Fatal(e.Basis)
	}
	e = Estimate("codex", "gpt-6-sol", "", 1_000_000, c(0), 0)
	near(t, e.USD, 2.0)
	if !strings.Contains(e.Basis, "REQUESTED model gpt-6-sol") || !strings.Contains(e.Basis, "not charged twice") {
		t.Fatal(e.Basis)
	}
}

func TestNeverZeroForUnknown(t *testing.T) {
	for _, tc := range []struct {
		agent, model string
		in           int64
		cached       *int64
		out          int64
		state        string
	}{
		{"codex", "gpt-unlisted", 10, c(0), 10, StateUnknownModel},
		{"codex", "", 10, c(0), 10, StateUnknownModel},
		{"codex", "gpt-6-sol", 0, nil, 0, StateNoTokens},
		{"claude", "gpt-6-sol", 10, c(0), 10, ""},
	} {
		e := Estimate(tc.agent, tc.model, "", tc.in, tc.cached, tc.out)
		if e.USD != nil || e.State != tc.state {
			t.Fatalf("%+v -> %+v", tc, e)
		}
	}
}

func TestTableEntriesCarrySources(t *testing.T) {
	if len(Table) == 0 {
		t.Fatal("empty table")
	}
	for id, p := range Table {
		if p.SourceURL == "" || p.AsOf == "" || p.InputPerM <= 0 || p.OutputPerM <= 0 || p.CachedInputPerM <= 0 {
			t.Fatalf("%s incomplete: %+v", id, p)
		}
	}
}

func TestLabel(t *testing.T) {
	if got := Estimate("codex", "gpt-6-sol", "", 1_000_000, c(0), 0).Label(); got != "about $2.00 at list price (estimate)" {
		t.Fatal(got)
	}
	if got := Estimate("codex", "x", "", 5, c(0), 5).Label(); got != "no estimate (model price unknown)" {
		t.Fatal(got)
	}
	if got := Estimate("codex", "gpt-6-sol", "", 0, nil, 0).Label(); got != "no estimate (no tokens reported)" {
		t.Fatal(got)
	}
}
