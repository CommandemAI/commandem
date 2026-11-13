package e2e

import (
	"fmt"
	"testing"
	"time"
)

// The real cached-CLI timing gate calls this policy. Test cases below use
// controlled duration values only; they make no product-latency claim.
func usageFleetCachedLatencyViolation(samples []time.Duration) error {
	if len(samples) == 0 {
		return fmt.Errorf("cached latency samples are missing")
	}
	for i, elapsed := range samples {
		if elapsed <= 0 {
			return fmt.Errorf("cached call %d has invalid elapsed time", i+1)
		}
		if elapsed > time.Second {
			return fmt.Errorf("cached call %d took %s; every call must stay under 1 s", i+1, elapsed)
		}
	}
	return nil
}

func TestUsageFleetCachedLatencyGateRefusesAnySlowCall(t *testing.T) {
	for _, tc := range []struct {
		name      string
		samples   []time.Duration
		wantError bool
	}{
		{"healthy", []time.Duration{30 * time.Millisecond, 20 * time.Millisecond, 10 * time.Millisecond}, false},
		{"cold-first-call-slow", []time.Duration{1100 * time.Millisecond, 20 * time.Millisecond, 10 * time.Millisecond}, true},
		{"last-call-slow", []time.Duration{20 * time.Millisecond, 10 * time.Millisecond, 1100 * time.Millisecond}, true},
		{"middle-call-slow", []time.Duration{20 * time.Millisecond, 1100 * time.Millisecond, 10 * time.Millisecond}, true},
		{"all-calls-slow", []time.Duration{1100 * time.Millisecond, 1200 * time.Millisecond, 1300 * time.Millisecond}, true},
		{"exact-existing-bound", []time.Duration{time.Second, time.Second, time.Second}, false},
		{"missing", nil, true},
		{"unmeasured", []time.Duration{0, 10 * time.Millisecond}, true},
		{"negative", []time.Duration{-time.Nanosecond, 10 * time.Millisecond}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := usageFleetCachedLatencyViolation(tc.samples)
			if (err != nil) != tc.wantError {
				t.Errorf("CACHED_LATENCY_GATE_CONTROL case=%s synthetic_durations=%v error=%v want_error=%t", tc.name, tc.samples, err, tc.wantError)
			}
		})
	}
}
