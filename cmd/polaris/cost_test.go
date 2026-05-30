package main

import (
	"math"
	"testing"
)

func TestEstimateCost(t *testing.T) {
	// Zero tokens = zero cost.
	if got := estimateCost(0, 0); got != 0 {
		t.Errorf("estimateCost(0, 0) = %f, want 0", got)
	}

	// 1M input tokens at $3/M + 1M output tokens at $15/M = $18.
	got := estimateCost(1_000_000, 1_000_000)
	want := 18.0
	if math.Abs(got-want) > 0.01 {
		t.Errorf("estimateCost(1M, 1M) = %.2f, want %.2f", got, want)
	}

	// Output-heavy: 0 input + 500K output = $7.50.
	got = estimateCost(0, 500_000)
	want = 7.50
	if math.Abs(got-want) > 0.01 {
		t.Errorf("estimateCost(0, 500K) = %.2f, want %.2f", got, want)
	}

	// Input-heavy: 2M input + 0 output = $6.
	got = estimateCost(2_000_000, 0)
	want = 6.0
	if math.Abs(got-want) > 0.01 {
		t.Errorf("estimateCost(2M, 0) = %.2f, want %.2f", got, want)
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
