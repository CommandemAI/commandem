package probes

import "testing"

func TestCountUsesTheRightForm(t *testing.T) {
	for n, want := range map[int]string{0: "0 probes", 1: "1 probe", 2: "2 probes", 11: "11 probes"} {
		if got := Count(n); got != want {
			t.Errorf("Count(%d) = %q, want %q", n, got, want)
		}
	}
}
