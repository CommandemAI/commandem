package store

import (
	"bytes"
	"testing"
)

// FuzzSplitLines asserts the shared JSONL splitter is total and well-formed:
// arbitrary bytes never panic, no returned segment contains a newline, and every
// segment is non-empty (empty lines are dropped by contract). SplitLines backs
// every .jsonl reader (ratelimit / quota / receipts / history), so a panic here
// would take down telemetry reads on a corrupt file.
//
//	go test ./internal/store -run x -fuzz FuzzSplitLines
func FuzzSplitLines(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("\n"))
	f.Add([]byte("\n\n\n"))
	f.Add([]byte("a\nb\nc"))
	f.Add([]byte("a\n\nb\n"))
	f.Add([]byte("no trailing newline"))
	f.Add([]byte("{\"a\":1}\n{\"b\":2}\n"))
	f.Add([]byte("\x00\xff\nmid\x00line\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		lines := SplitLines(in)
		for i, l := range lines {
			if len(l) == 0 {
				t.Fatalf("line %d is empty (empty lines must be dropped)", i)
			}
			if bytes.IndexByte(l, '\n') >= 0 {
				t.Fatalf("line %d contains a newline: %q", i, l)
			}
		}
		// Re-joining with '\n' and re-splitting must be a fixed point: the
		// splitter is idempotent over its own output shape.
		rejoined := bytes.Join(lines, []byte("\n"))
		again := SplitLines(rejoined)
		if len(again) != len(lines) {
			t.Fatalf("not idempotent: %d -> %d lines", len(lines), len(again))
		}
	})
}
