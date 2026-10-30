//go:build !windows

package lowpri

import "testing"

func TestUnixNiceValue(t *testing.T) {
	for _, tc := range []struct {
		goos      string
		raw, want int
	}{
		{"linux", 1, 19}, {"linux", 20, 0}, {"linux", 40, -20},
		{"darwin", 20, 20}, {"darwin", 19, 19}, {"darwin", -10, -10},
		{"freebsd", 19, 19},
	} {
		if got := unixNiceValue(tc.goos, tc.raw); got != tc.want {
			t.Errorf("%s raw=%d: got %d want %d", tc.goos, tc.raw, got, tc.want)
		}
	}
}
