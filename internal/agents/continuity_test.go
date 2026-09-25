package agents

import "testing"

// TestContinuityReasonWireValues pins each constant's literal wire string.
// These values may end up in receipts/manifests per tasks 4-5 of mission
// m-b78d462e, so an accidental rename of the string (not just the Go
// identifier) must fail this test.
func TestContinuityReasonWireValues(t *testing.T) {
	cases := []struct {
		reason ContinuityReason
		want   string
	}{
		{ContinuityNone, "none"},
		{ContinuityFork, "fork"},
		{ContinuityAgentSwitch, "agent_switch"},
		{ContinuityModeFlip, "mode_flip"},
	}
	for _, c := range cases {
		if string(c.reason) != c.want {
			t.Errorf("wire value changed: got %q, want %q", string(c.reason), c.want)
		}
	}
}

// TestContinuityReasonValidAndAll guards against silent drift between the
// constant set and AllContinuityReasons()/Valid(): every defined constant must validate,
// an unknown value must not, and AllContinuityReasons() must return exactly the defined set.
func TestContinuityReasonValidAndAll(t *testing.T) {
	all := AllContinuityReasons()
	want := []ContinuityReason{ContinuityNone, ContinuityFork, ContinuityAgentSwitch, ContinuityModeFlip}
	if len(all) != len(want) {
		t.Fatalf("AllContinuityReasons() length = %d, want %d (%+v)", len(all), len(want), all)
	}
	for _, r := range want {
		found := false
		for _, got := range all {
			if got == r {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("AllContinuityReasons() missing %q", r)
		}
		if !r.Valid() {
			t.Errorf("%q.Valid() = false, want true", r)
		}
	}
	if ContinuityReason("bogus").Valid() {
		t.Error(`ContinuityReason("bogus").Valid() = true, want false`)
	}
}
