package sessiontrace

import (
	"bytes"
	"testing"
)

// FuzzParseReader drives the claude transcript -> Trace fold (an EXTERNAL claude
// on-disk format) with arbitrary bytes: garbage lines, malformed content blocks,
// orphan tool_results (a result whose tool_use_id was never seen), and truncated
// streams must degrade to a partial Trace, never panic. Invariants: the paired
// counters stay self-consistent (errors never exceed tool calls; the events slice
// honors its maxEvents cap; ToolCounts is non-nil).
//
//	go test ./internal/sessiontrace -run x -fuzz FuzzParseReader
func FuzzParseReader(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("{not json\n\n"))
	f.Add([]byte(`{"type":"ai-title","title":"My session"}` + "\n"))
	f.Add([]byte(`{"type":"user","message":{"content":"hello there"}}` + "\n"))
	// A tool_use paired with its tool_result (the normal duration-pairing path).
	f.Add([]byte(
		`{"type":"assistant","timestamp":"2026-06-01T10:00:00Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}` + "\n" +
			`{"type":"user","timestamp":"2026-06-01T10:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true}]}}` + "\n"))
	// An orphan tool_result (no matching tool_use) must be ignored, not indexed.
	f.Add([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"ghost","is_error":true}]}}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tr, _ := parseReader(bytes.NewReader(data), "fuzz-id")
		if tr.ToolCounts == nil {
			t.Fatal("ToolCounts must be non-nil (callers index it)")
		}
		if tr.Errors > tr.ToolCalls {
			t.Fatalf("errors %d exceed tool calls %d", tr.Errors, tr.ToolCalls)
		}
		if len(tr.Events) > maxEvents {
			t.Fatalf("events %d exceed cap %d", len(tr.Events), maxEvents)
		}
	})
}
