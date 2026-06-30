package gemini

import (
	"bytes"
	"testing"
)

// FuzzParseReader drives the gemini event-sourced session JSONL fold (an EXTERNAL
// gemini on-disk format) with arbitrary bytes: truncated streams, garbage lines,
// and malformed "$set" snapshots must degrade to a partial/empty session, never
// panic. Invariant on success: a usable session always has a non-empty ID + Title
// (the graph keys on ID; an empty title would render blank).
//
//	go test ./internal/sources/gemini -run x -fuzz FuzzParseReader
func FuzzParseReader(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("\n{bad json\n"))
	f.Add([]byte(`{"sessionId":"s1"}` + "\n"))
	// A complete minimal session (id + one user turn) -> usable.
	f.Add([]byte(
		`{"sessionId":"s1"}` + "\n" +
			`{"$set":{"messages":[{"type":"user","timestamp":"2026-06-01T10:00:00Z","content":[{"text":"hello there"}]}]}}` + "\n"))
	// $set with messages but no sessionId line -> forces idFallback.
	f.Add([]byte(`{"$set":{"messages":[{"type":"model","content":[{"text":"hi"}]},{"type":"user","content":[{"text":"q"}]}]}}` + "\n"))
	// system-only messages -> no real turns -> not usable.
	f.Add([]byte(`{"$set":{"messages":[{"type":"system","content":[{"text":"ctx"}]}]}}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		sd, ok := parseReader(bytes.NewReader(data), "fallback-id")
		if ok {
			if sd.ID == "" {
				t.Fatalf("usable session has empty ID")
			}
			if sd.Title == "" {
				t.Fatalf("usable session has empty Title")
			}
		}
	})
}
