package main

import "testing"

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.1.165", "2.1.50", 1},
		{"2.1.50", "2.1.165", -1},
		{"2.1.165", "2.1.165", 0},
		{"2.2.0", "2.1.999", 1},
		{"3.0.0", "2.9.9", 1},
		{"2.1", "2.1.0", 0},     // missing segment == 0
		{"2.1.5", "2.1.5.0", 0}, // trailing zero segment
		{"1.0.0", "10.0.0", -1}, // numeric, not lexical
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
