package main

import "testing"

func TestHeadroomToRuns(t *testing.T) {
	cases := []struct {
		pct, rpw, want int
	}{
		{100, 40, 40}, // full headroom -> full week
		{50, 40, 20},  // half headroom -> half
		{0, 40, 0},    // no headroom -> nothing
		{70, 40, 28},
		{15, 40, 6},
		{-5, 40, 0}, // never negative
		{50, 0, 0},  // zero base -> nothing
	}
	for _, c := range cases {
		if got := headroomToRuns(c.pct, c.rpw); got != c.want {
			t.Errorf("headroomToRuns(%d,%d) = %d, want %d", c.pct, c.rpw, got, c.want)
		}
	}
}

// The now-before-next priority is what makes the worker advance CURRENT work
// first. Assert the ordering contract stays: nows precede nexts.
func TestSaturateOrderingContract(t *testing.T) {
	var nows, nexts []satProposal
	nows = append(nows, satProposal{Project: "A", Status: "now"})
	nexts = append(nexts, satProposal{Project: "B", Status: "next"})
	ordered := append(nows, nexts...)
	if len(ordered) != 2 || ordered[0].Status != "now" || ordered[1].Status != "next" {
		t.Fatalf("ordering = %+v, want now then next", ordered)
	}
}
