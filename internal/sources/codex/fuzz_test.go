package codex

import (
	"bytes"
	"testing"
)

// FuzzParseReader drives the codex session JSONL fold (the EXTERNAL codex on-disk
// format) with arbitrary bytes: truncated streams, garbage lines, malformed
// payloads, and oversized content must degrade to a partial/empty session, never
// panic. Invariant on success: a session reported usable always has a non-empty
// ID and Title (the graph keys on ID; an empty title would render blank).
//
//	go test ./internal/sources/codex -run x -fuzz FuzzParseReader
func FuzzParseReader(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("\n\n{not json\n"))
	f.Add([]byte(`{"type":"session_meta","payload":{"id":"abc","cwd":"/x"}}` + "\n"))
	// A complete minimal session (meta + one user turn) -> usable.
	f.Add([]byte(
		`{"timestamp":"2026-06-01T10:00:00Z","type":"session_meta","payload":{"id":"s1","cwd":"/x"}}` + "\n" +
			`{"timestamp":"2026-06-01T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"hello there"}}` + "\n"))
	// Meta with a bad payload + a turn with no meta id (forces idFallback).
	f.Add([]byte(
		`{"type":"session_meta","payload":12345}` + "\n" +
			`{"type":"event_msg","payload":{"type":"agent_message","message":"hi"}}` + "\n"))
	f.Add([]byte(`{"type":"event_msg","payload":{"type":"user_message"}}` + "\n")) // empty message
	f.Fuzz(func(t *testing.T, data []byte) {
		sd, _, ok := parseReader(bytes.NewReader(data), "fallback-id")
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
