package capbroker

import (
	"os"
	"runtime"
	"testing"
)

// inLineage binds a caller to its run supervisor (design attack #12), replacing
// the mis-wired pgid-equality check the 2026-09-11 audit found broken.
func TestInLineage(t *testing.T) {
	// Self is trivially in its own lineage -- portable, no proc read.
	if !inLineage(4242, 4242) {
		t.Fatal("a pid must be in its own lineage")
	}
	// The real parent-chain walk is darwin-only (peerPPID); off-darwin it skips.
	if runtime.GOOS != "darwin" {
		return
	}
	if !inLineage(os.Getpid(), os.Getppid()) {
		t.Error("the test process's parent must be in its lineage")
	}
	// A pid that is not an ancestor must be rejected (the concurrent-run case).
	if inLineage(os.Getpid(), 999999) {
		t.Error("a non-ancestor pid must not be reported in lineage")
	}
}

// parseProcPPID must handle a comm (field 2) that contains spaces AND ')' --
// the whole reason to parse from the LAST ')'. Feeds the Linux caller-binding.
func TestParseProcPPID(t *testing.T) {
	cases := []struct {
		stat string
		want int
		ok   bool
	}{
		{"1234 (bash) S 1000 1234 1234 0 -1", 1000, true},
		{"4321 (weird )(: name) S 42 4321", 42, true}, // parens+space in comm
		{"77 ((:-) sad) R 9 77 77", 9, true},          // leading '(' in comm
		{"garbage-no-paren", 0, false},
		{"88 (x) S", 0, false}, // too few fields after ')'
	}
	for _, c := range cases {
		got, ok := parseProcPPID(c.stat)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parseProcPPID(%q) = (%d,%v), want (%d,%v)", c.stat, got, ok, c.want, c.ok)
		}
	}
}
