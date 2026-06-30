package agents

import (
	"testing"
)

// FuzzFlipsFromBytes hammers the ratelimit.jsonl fold with arbitrary bytes: a
// corrupt telemetry file must degrade to fewer windows, never panic, and the
// result must stay sorted newest-first (the consumer relies on out[0] being the
// current window).
//
//	go test ./internal/agents -run x -fuzz FuzzFlipsFromBytes
func FuzzFlipsFromBytes(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("\n\n"))
	f.Add([]byte("not json\n{partial"))
	f.Add([]byte(`{"ts":"2026-06-01T10:00:00Z","resets_at":"2026-06-01T15:00:00Z","rate_type":"five_hour","overage":true}` + "\n"))
	// Two flips in one window (earliest should win) + a second window + an
	// unknown rate type that must be dropped.
	f.Add([]byte(
		`{"ts":"2026-06-01T12:00:00Z","resets_at":"2026-06-01T15:00:00Z","rate_type":"five_hour","overage":true}` + "\n" +
			`{"ts":"2026-06-01T11:00:00Z","resets_at":"2026-06-01T15:00:00Z","rate_type":"five_hour","overage":true}` + "\n" +
			`{"ts":"2026-06-08T09:00:00Z","resets_at":"2026-06-08T09:00:00Z","rate_type":"seven_day","overage":true}` + "\n" +
			`{"ts":"2026-06-01T10:00:00Z","resets_at":"2026-06-01T20:00:00Z","rate_type":"unknown","overage":true}` + "\n"))
	f.Add([]byte(`{"ts":"bad-ts","resets_at":"also-bad","rate_type":"five_hour","overage":true}` + "\n"))
	f.Add([]byte(`{"resets_at":"2026-06-01T15:00:00Z","rate_type":"five_hour","overage":false}` + "\n")) // not overage
	f.Fuzz(func(t *testing.T, data []byte) {
		out := flipsFromBytes(data)
		// Must be sorted strictly newest-first by ResetsAt.
		for i := 1; i < len(out); i++ {
			if out[i].ResetsAt.After(out[i-1].ResetsAt) {
				t.Fatalf("not sorted newest-first at %d: %v after %v",
					i, out[i].ResetsAt, out[i-1].ResetsAt)
			}
		}
		// Start must precede ResetsAt for every window (derived as resets-dur).
		for _, w := range out {
			if !w.Start.Before(w.ResetsAt) {
				t.Fatalf("window Start %v not before ResetsAt %v", w.Start, w.ResetsAt)
			}
		}
	})
}
