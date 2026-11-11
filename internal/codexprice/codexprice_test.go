package codexprice

import (
	"math"
	"strings"
	"testing"
)

func TestEstimateKnownModel(t *testing.T) {
	e := Estimate("codex", "gpt-6.1-sol", 1_000_000, 100_000)
	if e.USD == nil || math.Abs(*e.USD-3.0) > 1e-9 {
		t.Fatalf("want $3.00 (2.00 in + 1.00 out), got %+v", e)
	}
	if e.State != StateEstimated || e.Basis == "" {
		t.Fatalf("basis/state missing: %+v", e)
	}
}

func TestEstimateNeverZeroForUnknown(t *testing.T) {
	for _, c := range []struct {
		agent, model string
		in, out      int64
		state        string
	}{
		{"codex", "gpt-unlisted", 10, 10, StateUnknownModel},
		{"codex", "", 10, 10, StateUnknownModel},
		{"codex", "gpt-6-sol", 0, 0, StateNoTokens},
		{"claude", "gpt-6-sol", 10, 10, ""},
	} {
		e := Estimate(c.agent, c.model, c.in, c.out)
		if e.USD != nil || e.State != c.state {
			t.Fatalf("%+v -> %+v, want nil USD and state %s", c, e, c.state)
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
	e := Estimate("codex", "gpt-6-sol", 1_000_000, 0)
	if got := e.Label(); got != "about $2.00 at list price (estimate)" {
		t.Fatal(got)
	}
	if got := Estimate("codex", "x", 5, 5).Label(); got != "no estimate (model price unknown)" {
		t.Fatal(got)
	}
	if got := Estimate("codex", "gpt-6-sol", 0, 0).Label(); got != "no estimate (no tokens reported)" {
		t.Fatal(got)
	}
}

// The archive parser already stores fresh input as input minus cached; the
// estimate must not subtract cached a second time.
func TestEstimateUsageDoesNotSubtractCachedAgain(t *testing.T) {
	e := EstimateUsage("gpt-6.1-sol", 800_000, 200_000, 0, 0)
	want := 0.8*2.00 + 0.2*0.10
	if e.USD == nil || math.Abs(*e.USD-want) > 1e-9 {
		t.Fatalf("want %.4f got %+v", want, e)
	}
}

// Reasoning tokens are a subset of output_tokens: output is charged once.
func TestReasoningNotChargedTwice(t *testing.T) {
	e := EstimateUsage("gpt-6.1-sol", 0, 0, 0, 100_000) // 100k output incl. any reasoning
	if e.USD == nil || math.Abs(*e.USD-1.0) > 1e-9 {
		t.Fatalf("%+v", e)
	}
	r := Estimate("codex", "gpt-6.1-sol", 0, 100_000)
	if r.USD == nil || math.Abs(*r.USD-1.0) > 1e-9 {
		t.Fatalf("%+v", r)
	}
}

func TestBasisNamesRequestedModelAndUpperBound(t *testing.T) {
	b := Estimate("codex", "gpt-6-sol", 10, 10).Basis
	for _, w := range []string{"REQUESTED model", "upper bound", "not charged twice"} {
		if !strings.Contains(b, w) {
			t.Fatalf("basis lacks %q: %s", w, b)
		}
	}
}
