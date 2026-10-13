package autopilot

import (
	"context"
	"strings"
	"testing"
)

func TestLoopHonorsRaisedBudget(t *testing.T) {
	// Authorized at 5, lowered to 1 by an override, then raised back: a raise
	// is honored up to the authorized cap (never past it; see
	// TestLoopIgnoresOverrideAboveAuthorizedCaps).
	for _, reject := range []bool{false, true} {
		for _, raised := range []bool{false, true} {
			n, polls, changes := 0, 0, 0
			h := Hooks{Log: func(s string) {
				if strings.HasPrefix(s, "caps changed:") {
					changes++
				}
			}}
			if reject {
				h.Verify = func() (bool, string) { return false, "try again" }
			}
			boundary := 1
			if reject {
				boundary = 2
			}
			h.Caps = func() (int, float64, bool) {
				polls++
				if raised && n >= boundary {
					return 0, 5, true
				}
				return 0, 1, true
			}
			out := Run(context.Background(), Config{MaxTurns: 4, MaxBudgetUSD: 5}, func(context.Context, string, string) (string, string, float64, error) {
				n++
				if reject {
					return Sentinel, "session", .6, nil
				}
				return "working", "session", .6, nil
			}, h)
			wantTurns, wantReason, wantChanges := 2, "budget", 1
			if raised {
				wantTurns, wantReason, wantChanges = 4, "max-turns", 2
			}
			if out.Turns != wantTurns || out.Reason != wantReason {
				t.Fatalf("raised=%v reject=%v: %+v", raised, reject, out)
			}
			if (raised && polls < 4) || changes != wantChanges { // polled at least once per turn; each distinct change logged once
				t.Fatalf("raised=%v reject=%v: polls=%d changes=%d", raised, reject, polls, changes)
			}
		}
	}
}

func TestLoopHonorsLoweredBudgetAtBoundary(t *testing.T) {
	for _, budget := range []float64{.5, .6} {
		for _, reject := range []bool{false, true} {
			n := 0
			h := Hooks{Caps: func() (int, float64, bool) { return 0, budget, n == 1 }}
			if reject {
				h.Verify = func() (bool, string) { return false, "try again" }
			}
			out := Run(context.Background(), Config{MaxTurns: 5, MaxBudgetUSD: 10}, func(context.Context, string, string) (string, string, float64, error) {
				n++
				if reject {
					return Sentinel, "", .6, nil
				}
				return "working", "", .6, nil
			}, h)
			if out.Reason != "budget" || out.Turns != 1 || out.CostUSD != .6 {
				t.Fatalf("%+v", out)
			}
		}
	}
}

func TestLoopHonorsLoweredTurns(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		initial, override, want int
	}{
		{"lower", 5, 1, 1}, {"raise above the authorized cap is ignored", 1, 3, 1}, {"zero leaves cap", 2, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := 0
			out := Run(context.Background(), Config{MaxTurns: tc.initial}, func(context.Context, string, string) (string, string, float64, error) {
				n++
				return "working", "", 0, nil
			}, Hooks{Caps: func() (int, float64, bool) { return tc.override, 0, n >= 1 }})
			if out.Reason != "max-turns" || out.Turns != tc.want {
				t.Fatalf("%+v", out)
			}
		})
	}
}

// TestLoopHonorsBudgetRaisedDuringCrossingTurn is the audit case the boundary
// tests above miss: the owner raises the budget WHILE the turn that crosses the
// old cap is in flight. The post-turn budget check must see the raise, or the
// run stops (owner request) even though the owner already granted more.
func TestLoopHonorsBudgetRaisedDuringCrossingTurn(t *testing.T) {
	n, raised := 0, false
	h := Hooks{Caps: func() (int, float64, bool) {
		if raised {
			return 0, 5, true // restored to the authorized cap
		}
		return 0, 1, true // lowered by an override
	}}
	out := Run(context.Background(), Config{MaxTurns: 4, MaxBudgetUSD: 5}, func(context.Context, string, string) (string, string, float64, error) {
		n++
		if n == 2 {
			raised = true // staged mid-turn; this turn takes spend to 1.2
		}
		return "working", "session", .6, nil
	}, h)
	if out.Turns != 4 || out.Reason != "max-turns" {
		t.Fatalf("raise staged during the crossing turn was ignored: %+v", out)
	}
}

// TestLoopIgnoresOverrideAboveAuthorizedCaps: the override file is
// agent-writable, so a value above the caps the run was authorized with is
// clamped to them (and disclosed once), never honored.
func TestLoopIgnoresOverrideAboveAuthorizedCaps(t *testing.T) {
	var logs []string
	n := 0
	out := Run(context.Background(), Config{MaxTurns: 3, MaxBudgetUSD: 1}, func(context.Context, string, string) (string, string, float64, error) {
		n++
		return "working", "session", .4, nil
	}, Hooks{
		Caps: func() (int, float64, bool) { return 100000, 1e9, true },
		Log:  func(s string) { logs = append(logs, s) },
	})
	if out.Turns != 3 || out.Reason != "budget" && out.Reason != "max-turns" || out.CostUSD > 1.2+1e-9 {
		t.Fatalf("override above the authorized caps was honored: %+v", out)
	}
	ignored := 0
	for _, l := range logs {
		if strings.HasPrefix(l, "caps override ignored above the authorized caps") {
			ignored++
		}
		if strings.HasPrefix(l, "caps changed:") {
			t.Fatalf("an above-ceiling override changed the caps: %q", l)
		}
	}
	if ignored != 1 {
		t.Fatalf("ignored notice logged %d times, want once: %q", ignored, logs)
	}
	// An uncapped budget (0) accepts any positive override: that is a lower.
	n = 0
	out = Run(context.Background(), Config{MaxTurns: 5}, func(context.Context, string, string) (string, string, float64, error) {
		n++
		return "working", "session", .6, nil
	}, Hooks{Caps: func() (int, float64, bool) { return 0, 1, true }})
	if out.Reason != "budget" || out.Turns != 2 {
		t.Fatalf("a budget on an uncapped run is a lower: %+v", out)
	}
}
