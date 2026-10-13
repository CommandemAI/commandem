package autopilot

import (
	"context"
	"strings"
	"testing"
)

func TestLoopHonorsRaisedBudget(t *testing.T) {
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
			if raised {
				h.Caps = func() (int, float64, bool) {
					polls++
					boundary := 1
					if reject {
						boundary = 2
					}
					if n >= boundary {
						return 0, 5, true
					}
					return 0, 0, false
				}
			}
			out := Run(context.Background(), Config{MaxTurns: 4, MaxBudgetUSD: 1}, func(context.Context, string, string) (string, string, float64, error) {
				n++
				if reject {
					return Sentinel, "session", .6, nil
				}
				return "working", "session", .6, nil
			}, h)
			wantTurns, wantReason := 2, "budget"
			if raised {
				wantTurns, wantReason = 4, "max-turns"
			}
			if out.Turns != wantTurns || out.Reason != wantReason {
				t.Fatalf("raised=%v reject=%v: %+v", raised, reject, out)
			}
			if raised && (polls != 5 || changes != 1) {
				t.Fatalf("polls=%d changes=%d", polls, changes)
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
		{"lower", 5, 1, 1}, {"raise at old cap", 1, 3, 3}, {"zero leaves cap", 2, 0, 2},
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
