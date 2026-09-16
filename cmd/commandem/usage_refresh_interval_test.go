package main

import (
	"testing"
	"time"
)

// The interval pref governs how fresh the exact % is kept. The measured probe
// cost ($0.00057 warm) is what makes a short interval reasonable, so the
// parsing must not silently fall back to the old 90m default on a valid value,
// and must not let a typo become a spend loop.
func TestUsageRefreshEvery(t *testing.T) {
	cases := []struct {
		pref      string
		wantStale time.Duration
	}{
		{"", usageRefreshStale},         // unset -> built-in default
		{"  ", usageRefreshStale},       // blank -> default
		{"nonsense", usageRefreshStale}, // unparseable -> default, never zero
		{"5m", 5 * time.Minute},         // the frequent-poll case
		{"15m", 15 * time.Minute},       //
		{"-5m", usageRefreshStale},      // negative -> default, never a loop
		{"1s", time.Minute},             // floored: a typo cannot spend every second
	}
	for _, c := range cases {
		stale, cooldown := usageRefreshEvery(c.pref)
		if stale != c.wantStale {
			t.Errorf("usageRefreshEvery(%q) stale = %v, want %v", c.pref, stale, c.wantStale)
		}
		if cooldown <= 0 || cooldown > stale {
			t.Errorf("usageRefreshEvery(%q) cooldown = %v, must be in (0, stale]", c.pref, cooldown)
		}
		if stale < time.Minute {
			t.Errorf("usageRefreshEvery(%q) stale = %v, below the 1m floor", c.pref, stale)
		}
	}
}

// A short interval must actually make a refresh due sooner -- the whole point
// of the pref. The old code hard-coded 90m, so this is the regression guard.
func TestShortIntervalMakesRefreshDueSooner(t *testing.T) {
	now := time.Now()
	captured := now.Add(-10 * time.Minute).UTC().Format(time.RFC3339)

	stale, cooldown := usageRefreshEvery("5m")
	if !shouldAutoRefreshUsageEvery(true, captured, "", now, stale, cooldown) {
		t.Error("a 10m-old capture must be due under a 5m interval")
	}
	stale, cooldown = usageRefreshEvery("90m")
	if shouldAutoRefreshUsageEvery(true, captured, "", now, stale, cooldown) {
		t.Error("a 10m-old capture must NOT be due under a 90m interval")
	}
}

// Disabled always wins, whatever the interval says: no silent spend.
func TestDisabledNeverRefreshes(t *testing.T) {
	stale, cooldown := usageRefreshEvery("1m")
	old := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	if shouldAutoRefreshUsageEvery(false, old, "", time.Now(), stale, cooldown) {
		t.Error("auto-refresh must never fire while the pref is off")
	}
}
