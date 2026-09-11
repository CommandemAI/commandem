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
