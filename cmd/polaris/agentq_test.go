package main

import (
	"testing"
	"time"
)

func TestShortAge(t *testing.T) {
	cases := map[time.Duration]string{
		3 * time.Second:  "3s",
		45 * time.Second: "45s",
		5 * time.Minute:  "5m",
		90 * time.Minute: "1h",
		3 * time.Hour:    "3h",
	}
	for d, want := range cases {
		if got := shortAge(d); got != want {
			t.Errorf("shortAge(%v) = %q, want %q", d, got, want)
		}
	}
}

// liveActivity degrades to empty on an unknown/empty dir (no panic, no
// spurious output).
func TestLiveActivityEmptyDir(t *testing.T) {
	if got := liveActivity(""); got != "" {
		t.Errorf("liveActivity(\"\") = %q, want empty", got)
	}
	if got := liveActivity("/nonexistent/does/not/exist"); got != "" {
		t.Errorf("liveActivity(missing) = %q, want empty", got)
	}
}
