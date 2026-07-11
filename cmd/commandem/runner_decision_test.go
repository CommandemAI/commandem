package main

import "testing"

// B3: the kill-switch startup safety property, pinned. The most important
// case is (launchd + stop pending) -> decline and DON'T clear, so an
// automatic launchd start can never silently undo a deliberate
// `commandem kill`.
func TestRunnerStartDecision(t *testing.T) {
	cases := []struct {
		name              string
		fromLaunchd       bool
		stopRequested     bool
		wantProceed       bool
		wantClearSentinel bool
	}{
		{"launchd + stop pending: decline, never clear", true, true, false, false},
		{"launchd + no stop: proceed, never clear", true, false, true, false},
		{"manual + stop: proceed AND clear (explicit intent)", false, true, true, true},
		{"manual + no stop: proceed AND clear", false, false, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proceed, clear := runnerStartDecision(tc.fromLaunchd, tc.stopRequested)
			if proceed != tc.wantProceed || clear != tc.wantClearSentinel {
				t.Errorf("runnerStartDecision(launchd=%v, stop=%v) = (proceed=%v, clear=%v), want (%v, %v)",
					tc.fromLaunchd, tc.stopRequested, proceed, clear, tc.wantProceed, tc.wantClearSentinel)
			}
		})
	}
}
