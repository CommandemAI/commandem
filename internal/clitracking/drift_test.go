package clitracking

import (
	"testing"
	"time"
)

func TestReleaseLagRequiresObservedEvidence(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var lag ReleaseLag
	for i, latest := range []string{"1.0.50", "1.0.50", "1.0.51", "1.0.52"} {
		lag = lag.Observe(start.AddDate(0, 0, i), "1.0.1", latest, "latest")
		if got := lag.Behind(start.AddDate(0, 0, i), 0); got != (i == 3) {
			t.Fatalf("after observation %d, alert=%v, evidence=%+v", i, got, lag)
		}
	}
	lag = lag.Observe(start, "1.0.2", "1.0.52", "latest")
	if lag.Behind(start.AddDate(0, 0, 14), 3) || !lag.Behind(start.AddDate(0, 0, 15), 3) {
		t.Fatal("age requires more than fourteen days")
	}
	if lag.Observe(start, "", "1.0.52", "latest").Behind(start.AddDate(0, 0, 15), 3) {
		t.Fatal("unknown installed version qualified")
	}
}
