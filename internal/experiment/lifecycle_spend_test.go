package experiment

import (
	"math"
	"testing"
)

func TestLifecycleMeasurementSpendProvenance(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		reported              *float64
		input, output         int64
		inputRate, outputRate *float64
		want                  *float64
		source                string
	}{
		{"reported-over-estimate", lifecycleTestMoney(2), 1_000_000, 1_000_000, lifecycleTestMoney(10), lifecycleTestMoney(20), lifecycleTestMoney(2), "reported"},
		{"reported-zero", lifecycleTestMoney(0), 123, 456, nil, nil, lifecycleTestMoney(0), "reported"},
		{"explicit-estimate", nil, 1_000_000, 2_000_000, lifecycleTestMoney(1), lifecycleTestMoney(2), lifecycleTestMoney(5), "estimate"},
		{"explicit-zero-rate", nil, 100, 200, lifecycleTestMoney(0), lifecycleTestMoney(0), lifecycleTestMoney(0), "estimate"},
		{"unpriced-tokens", nil, 100, 200, nil, nil, nil, ""},
		{"partially-unpriced", nil, 100, 200, lifecycleTestMoney(1), nil, nil, ""},
		{"unknown-no-tokens", nil, 0, 0, nil, nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			amount, source, err := LifecycleMeasurementSpend(tc.reported, tc.input, tc.output, tc.inputRate, tc.outputRate)
			if err != nil || source != tc.source || (amount == nil) != (tc.want == nil) {
				t.Fatalf("spend provenance amount=%v source=%q err=%v", amount, source, err)
			}
			if amount != nil && *amount != *tc.want {
				t.Fatalf("amount=%v want=%v", *amount, *tc.want)
			}
		})
	}
}

func TestLifecycleMeasurementSpendRejectsInvalidInputs(t *testing.T) {
	for _, value := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, position := range []string{"reported", "input-rate", "output-rate"} {
			var reported, inputRate, outputRate *float64
			switch position {
			case "reported":
				reported = lifecycleTestMoney(value)
			case "input-rate":
				inputRate = lifecycleTestMoney(value)
			case "output-rate":
				outputRate = lifecycleTestMoney(value)
			}
			if _, _, err := LifecycleMeasurementSpend(reported, 1, 1, inputRate, outputRate); err == nil {
				t.Errorf("invalid %s accepted", position)
			}
		}
	}
	if _, _, err := LifecycleMeasurementSpend(nil, -1, 0, nil, nil); err == nil {
		t.Error("negative input tokens accepted")
	}
	if _, _, err := LifecycleMeasurementSpend(nil, 0, -1, nil, nil); err == nil {
		t.Error("negative output tokens accepted")
	}
	if _, _, err := LifecycleMeasurementSpend(nil, int64(1<<63-1), int64(1<<63-1), lifecycleTestMoney(math.MaxFloat64), lifecycleTestMoney(math.MaxFloat64)); err == nil {
		t.Error("nonfinite computed estimate accepted")
	}
}
