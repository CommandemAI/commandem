package main

import (
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/registry"
)

func phaseTitles(ps []registry.Phase) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Title)
	}
	return b.String()
}

func TestMovePhase(t *testing.T) {
	mk := func(s string) []registry.Phase {
		out := make([]registry.Phase, len(s))
		for i := range s {
			out[i] = registry.Phase{Title: string(s[i])}
		}
		return out
	}
	cases := []struct {
		start    string
		from, to int
		want     string
	}{
		{"ABCD", 0, 2, "BCAD"}, // first -> 3rd
		{"ABCD", 2, 0, "CABD"}, // 3rd -> first
		{"ABC", 0, 2, "BCA"},
		{"ABC", 2, 0, "CAB"},
		{"ABC", 1, 1, "ABC"}, // no-op
	}
	for _, c := range cases {
		if got := phaseTitles(movePhase(mk(c.start), c.from, c.to)); got != c.want {
			t.Errorf("movePhase(%s, %d, %d) = %s, want %s", c.start, c.from, c.to, got, c.want)
		}
	}
}

func TestNormStatus(t *testing.T) {
	cases := []struct{ in, fallback, want string }{
		{"NOW", "next", "now"},
		{" done ", "next", "done"},
		{"next", "later", "next"},
		{"later", "now", "later"},
		{"bogus", "next", "next"},
		{"", "later", "later"},
	}
	for _, c := range cases {
		if got := normStatus(c.in, c.fallback); got != c.want {
			t.Errorf("normStatus(%q, %q) = %q, want %q", c.in, c.fallback, got, c.want)
		}
	}
}

func TestStatusMark(t *testing.T) {
	if !strings.HasPrefix(statusMark("done"), "[x]") {
		t.Errorf("done: %q", statusMark("done"))
	}
	if !strings.Contains(statusMark("now"), "NOW") {
		t.Errorf("now: %q", statusMark("now"))
	}
	if !strings.HasPrefix(statusMark("next"), "[ ]") {
		t.Errorf("next: %q", statusMark("next"))
	}
	if !strings.Contains(statusMark("bogus"), "later") {
		t.Errorf("fallback: %q", statusMark("bogus"))
	}
}
