package buildtimeout

import (
	"testing"
	"time"
)

func TestScale(t *testing.T) {
	floor := 90 * time.Second
	for _, tc := range []struct {
		name string
		lpc  float64
		want time.Duration
	}{
		{"idle", 0, floor},
		{"unreadable_zero", 0, floor},
		{"negative_defensive", -1, floor},
		{"exactly_one_core_busy", 1, floor},
		{"just_over_one", 1.01, time.Duration(float64(floor) * 1.01)},
		// The reported incident: load/core ~2.8-4.7 on a 16-core machine.
		{"incident_low", 2.8, time.Duration(float64(floor) * 2.8)},
		{"incident_high", 4.7, time.Duration(float64(floor) * 4.7)},
		// A genuine hang (or runaway contention) must still be bounded:
		// capMultiple=10 caps at 900s regardless of how extreme lpc is.
		{"cap_at_boundary", capMultiple, floor * capMultiple},
		{"cap_above_boundary", capMultiple + 5, floor * capMultiple},
		{"cap_extreme", 1000, floor * capMultiple},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Scale(floor, tc.lpc)
			if got != tc.want {
				t.Fatalf("Scale(%v, %v) = %v, want %v", floor, tc.lpc, got, tc.want)
			}
			if got > floor*capMultiple {
				t.Fatalf("Scale(%v, %v) = %v exceeds the %vx cap -- a genuine hang would no longer be bounded", floor, tc.lpc, got, capMultiple)
			}
			if got < floor {
				t.Fatalf("Scale(%v, %v) = %v is BELOW floor -- load must never shrink the deadline", floor, tc.lpc, got)
			}
		})
	}
}

func TestTimeoutNeverBelowFloorOnRealMachine(t *testing.T) {
	// Timeout reads the real machine's load; it can be 0 on a platform with
	// no reader, or anything on a real one. Whatever it is, the contract
	// (never below floor, never above the cap) must hold for the real
	// wrapper too, not just the pure Scale function.
	floor := 2 * time.Minute
	got := Timeout(floor)
	if got < floor || got > floor*capMultiple {
		t.Fatalf("Timeout(%v) = %v, want within [%v, %v]", floor, got, floor, floor*capMultiple)
	}
}
