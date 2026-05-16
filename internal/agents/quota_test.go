package agents

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEstimateFromSamples(t *testing.T) {
	if e := EstimateFromSamples(nil); e.Samples != 0 {
		t.Errorf("no samples must yield Samples=0, got %+v", e)
	}
	// odd count -> middle element
	e := EstimateFromSamples([]int64{300, 100, 200})
	if e.Samples != 3 || e.MinOut != 100 || e.MedianOut != 200 || e.MaxOut != 300 {
		t.Errorf("odd: %+v", e)
	}
	// even count -> mean of the two middles; order-independent
	e = EstimateFromSamples([]int64{40, 10, 30, 20})
	if e.Samples != 4 || e.MinOut != 10 || e.MedianOut != 25 || e.MaxOut != 40 {
		t.Errorf("even: %+v", e)
	}
}

func TestRateLimitFlipsFrom(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ratelimit.jsonl")
	if got := rateLimitFlipsFrom(p); got != nil {
		t.Errorf("missing log -> nil, got %+v", got)
	}
	if got := rateLimitFlipsFrom(""); got != nil {
		t.Errorf("empty path -> nil")
	}

	lines := []string{
		// Window A (resets 12:00): not-overage, then two overage
		// observations — flip = the EARLIER of the trues (10:30).
		`{"ts":"2026-05-16T08:00:00Z","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T12:00:00Z","overage":false}`,
		`{"ts":"2026-05-16T11:00:00Z","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T12:00:00Z","overage":true}`,
		`{"ts":"2026-05-16T10:30:00Z","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T12:00:00Z","overage":true}`,
		// Window B (resets 18:00): never went to overage -> excluded.
		`{"ts":"2026-05-16T14:00:00Z","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T18:00:00Z","overage":false}`,
		// Window C: overage true but UNKNOWN type -> excluded.
		`{"ts":"2026-05-16T20:00:00Z","status":"allowed","rate_type":"weird","resets_at":"2026-05-16T21:00:00Z","overage":true}`,
		// Window D (resets 23:00): overage -> included; newest reset.
		`{"ts":"2026-05-16T21:30:00Z","status":"allowed","rate_type":"five_hour","resets_at":"2026-05-16T23:00:00Z","overage":true}`,
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	got := rateLimitFlipsFrom(p)
	if len(got) != 2 {
		t.Fatalf("want 2 flip windows (A,D), got %d: %+v", len(got), got)
	}
	// Newest-first: D (resets 23:00) before A (resets 12:00).
	if !got[0].ResetsAt.Equal(mustT(t, "2026-05-16T23:00:00Z")) {
		t.Errorf("got[0] resets = %v, want 23:00", got[0].ResetsAt)
	}
	a := got[1]
	if !a.ResetsAt.Equal(mustT(t, "2026-05-16T12:00:00Z")) {
		t.Errorf("A resets = %v", a.ResetsAt)
	}
	if !a.FlipTS.Equal(mustT(t, "2026-05-16T10:30:00Z")) {
		t.Errorf("A flip = %v, want earliest true 10:30", a.FlipTS)
	}
	if !a.Start.Equal(mustT(t, "2026-05-16T07:00:00Z")) {
		t.Errorf("A start = %v, want resets-5h = 07:00", a.Start)
	}
}

func mustT(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}
