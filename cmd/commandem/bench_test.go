package main

import "testing"

// BenchmarkNewRootCmd measures the in-process cold-start cost we control: building
// the full ~80-subcommand cobra tree with every per-verb flag. execute() calls
// newRootCmd() once per invocation, so this is the dominant Go-side component of
// cold start (the rest -- process spawn + Go runtime init -- a benchmark can't
// capture). Locked here so a regression (a heavy package-level init, an expensive
// per-verb setup) is visible against the ~5ms measured end-to-end cold start.
func BenchmarkNewRootCmd(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = newRootCmd()
	}
}
