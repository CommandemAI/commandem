package diag

import (
	"math/rand"
	"testing"
	"time"
)

const mib = 1 << 20

func series(n int, f func(i int) int64) []Sample {
	t0 := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	out := make([]Sample, n)
	for i := range out {
		out[i] = Sample{
			TS:             t0.Add(time.Duration(i) * 5 * time.Minute).Format(time.RFC3339),
			UptimeSec:      float64(i * 300),
			FootprintBytes: f(i),
		}
	}
	return out
}

func TestRisingSeriesIsFlagged(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	// +20 MiB per 5 minutes (240 MiB/h) with +-15 MiB noise.
	s := series(24, func(i int) int64 { return 500*mib + int64(i)*20*mib + int64(rng.Intn(30)-15)*mib })
	tr := Analyze(s, Options{})
	if !tr.Rising {
		t.Fatalf("rising series not flagged: %+v", tr)
	}
	if tr.SlopePerHour < 100*mib {
		t.Fatalf("slope too small: %+v", tr)
	}
}

func TestFlatNoisySeriesIsNotFlagged(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	s := series(48, func(i int) int64 { return 600*mib + int64(rng.Intn(80)-40)*mib })
	if tr := Analyze(s, Options{}); tr.Rising {
		t.Fatalf("flat noisy series flagged: %+v", tr)
	}
}

func TestSawtoothThatReturnsIsNotFlagged(t *testing.T) {
	// Grows then drops back: a cache filling and being purged, not a leak.
	s := series(36, func(i int) int64 { return 500*mib + int64(i%12)*30*mib })
	if tr := Analyze(s, Options{}); tr.Rising {
		t.Fatalf("sawtooth flagged: %+v", tr)
	}
}

func TestTooFewSamplesNeverFlags(t *testing.T) {
	s := series(5, func(i int) int64 { return int64(i) * 500 * mib })
	tr := Analyze(s, Options{})
	if tr.Rising || tr.Reason == "" {
		t.Fatalf("want not rising with a reason: %+v", tr)
	}
}

func TestFallsBackToResidentWhenNoFootprint(t *testing.T) {
	s := series(24, func(i int) int64 { return 0 })
	for i := range s {
		s[i].ResidentBytes = 500*mib + int64(i)*20*mib
	}
	if tr := Analyze(s, Options{}); !tr.Rising {
		t.Fatalf("resident-only rising series not flagged: %+v", tr)
	}
}
