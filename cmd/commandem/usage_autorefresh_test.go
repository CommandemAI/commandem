package main

import (
	"testing"
	"time"
)

func TestShouldAutoRefreshUsage(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-10 * time.Minute).Format(time.RFC3339)   // within stale window
	stale := now.Add(-3 * time.Hour).Format(time.RFC3339)      // past stale window
	recent := now.Add(-5 * time.Minute).Format(time.RFC3339)   // within cooldown
	oldAttempt := now.Add(-2 * time.Hour).Format(time.RFC3339) // past cooldown

	cases := []struct {
		name        string
		enabled     bool
		captured    string
		lastAttempt string
		want        bool
	}{
		{"disabled never refreshes", false, "", "", false},
		{"enabled + no cache + no attempt -> refresh", true, "", "", true},
		{"enabled + fresh cache -> no", true, fresh, "", false},
		{"enabled + stale cache + no attempt -> refresh", true, stale, "", true},
		{"enabled + stale cache + recent attempt -> no (cooldown)", true, stale, recent, false},
		{"enabled + stale cache + old attempt -> refresh", true, stale, oldAttempt, true},
		{"garbage capturedAt is treated as stale", true, "not-a-time", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shouldAutoRefreshUsage(c.enabled, c.captured, c.lastAttempt, now); got != c.want {
				t.Errorf("shouldAutoRefreshUsage(%v,%q,%q) = %v, want %v",
					c.enabled, c.captured, c.lastAttempt, got, c.want)
			}
		})
	}
}
