package main

import "testing"

// TestMaxFanoutCeiling: the configurable "scale the bounded fan-out" knob
// (swarm-A) defaults to defaultMaxFanout, honors COMMANDEM_MAX_FANOUT, and is
// ALWAYS clamped to [1, absoluteMaxFanout] -- it scales but never becomes an
// unbounded swarm.
func TestMaxFanoutCeiling(t *testing.T) {
	cases := []struct {
		env  string
		want int
	}{
		{"", defaultMaxFanout},        // unset -> default
		{"10", 10},                    // raised, within cap
		{"1", 1},                      // minimum
		{"999", absoluteMaxFanout},    // clamped to the hard cap (no unbounded swarm)
		{"0", defaultMaxFanout},       // invalid (non-positive) -> default
		{"-3", defaultMaxFanout},      // invalid -> default
		{"garbage", defaultMaxFanout}, // unparseable -> default
	}
	for _, c := range cases {
		t.Setenv("COMMANDEM_MAX_FANOUT", c.env)
		if got := maxFanoutCeiling(); got != c.want {
			t.Errorf("COMMANDEM_MAX_FANOUT=%q -> ceiling %d, want %d", c.env, got, c.want)
		}
	}
	// The hard cap is never exceeded regardless of input.
	t.Setenv("COMMANDEM_MAX_FANOUT", "1000000")
	if got := maxFanoutCeiling(); got > absoluteMaxFanout {
		t.Errorf("ceiling %d exceeded the absolute cap %d -- bound broken", got, absoluteMaxFanout)
	}
}
