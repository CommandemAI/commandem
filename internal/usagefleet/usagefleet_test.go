package usagefleet

import "testing"

func TestLimitStateThresholds(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		pct  *float64
		want string
	}{{nil, LimitUnknown}, {pct(0), LimitOK}, {pct(89.9), LimitOK}, {pct(90), LimitNear}, {pct(94.9), LimitNear}, {pct(95), LimitAt}, {pct(100), LimitAt}} {
		if got := LimitState(Row{UsedPct: tc.pct}); got != tc.want {
			t.Errorf("LimitState(%v) = %s, want %s", tc.pct, got, tc.want)
		}
	}
}
