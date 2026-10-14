package fleet

import (
	"testing"
	"time"
)

func testHome(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

// TestRecordReachabilityTracksConsecutiveFailures pins the counter a stale
// node is detected from: repeated failures accumulate, and a single success
// resets to zero (a node coming back up is no longer "stale" even if it had
// a long failure streak before).
func TestRecordReachabilityTracksConsecutiveFailures(t *testing.T) {
	testHome(t)
	for i := 1; i <= 3; i++ {
		h := RecordReachability("outpost-rehearsal", false)
		if h.ConsecutiveFailures != i {
			t.Fatalf("after %d failure(s), ConsecutiveFailures = %d, want %d", i, h.ConsecutiveFailures, i)
		}
		if h.LastFailAt.IsZero() {
			t.Fatalf("LastFailAt not stamped on a failure")
		}
	}
	h := RecordReachability("outpost-rehearsal", true)
	if h.ConsecutiveFailures != 0 {
		t.Fatalf("a success must reset ConsecutiveFailures to 0, got %d", h.ConsecutiveFailures)
	}
	if h.LastOKAt.IsZero() {
		t.Fatalf("LastOKAt not stamped on a success")
	}
}

// TestRecordReachabilityPersistsAcrossProcesses proves the durability this
// exists for: health survives a fresh load() (simulating a NEW process
// invocation), not just within one in-memory run.
func TestRecordReachabilityPersistsAcrossProcesses(t *testing.T) {
	testHome(t)
	RecordReachability("n1", false)
	RecordReachability("n1", false)

	// Simulate a second process: Health reads straight off disk.
	h := Health("n1")
	if h.ConsecutiveFailures != 2 {
		t.Fatalf("Health after reload = %d consecutive failures, want 2", h.ConsecutiveFailures)
	}
}

// TestShouldWarnStderrOncePerWindow pins the demotion this exists for
// (Mission 800, 2026-10-14): a node unreachable on repeated CALLS used to
// print the same stderr note every single time. The first call for a node
// always warns; a second call within the window must not; after the
// window elapses, it may warn again.
func TestShouldWarnStderrOncePerWindow(t *testing.T) {
	testHome(t)
	if !ShouldWarnStderr("outpost-rehearsal", time.Hour) {
		t.Fatal("the FIRST call for a never-warned node must warn")
	}
	if ShouldWarnStderr("outpost-rehearsal", time.Hour) {
		t.Fatal("a second call within the window must stay silent")
	}
	// A vanishingly small window has effectively already elapsed.
	if !ShouldWarnStderr("outpost-rehearsal", time.Nanosecond) {
		t.Fatal("once the window has elapsed, the node must be eligible to warn again")
	}
}

// TestShouldWarnStderrIsPerNode proves the window is scoped per node name,
// not global -- a chatty node's silence must never suppress a DIFFERENT
// node's first-ever warning.
func TestShouldWarnStderrIsPerNode(t *testing.T) {
	testHome(t)
	if !ShouldWarnStderr("node-a", time.Hour) {
		t.Fatal("node-a's first call must warn")
	}
	if !ShouldWarnStderr("node-b", time.Hour) {
		t.Fatal("node-b's first call must warn regardless of node-a's state")
	}
}

// TestStaleNodesFloor pins the threshold (StaleFailureFloor): a node under
// the floor is not yet a finding, one at or above it is, and a node never
// recorded at all is never stale (no false positive on a freshly-added
// node that hasn't been pulled yet).
func TestStaleNodesFloor(t *testing.T) {
	testHome(t)
	nodes := []Node{{Name: "flaky"}, {Name: "dead"}, {Name: "never-pulled"}}

	for i := 0; i < StaleFailureFloor-1; i++ {
		RecordReachability("flaky", false)
	}
	for i := 0; i < StaleFailureFloor; i++ {
		RecordReachability("dead", false)
	}

	stale := StaleNodes(nodes)
	got := map[string]bool{}
	for _, n := range stale {
		got[n] = true
	}
	if got["flaky"] {
		t.Fatalf("a node below StaleFailureFloor must not be reported stale: %v", stale)
	}
	if !got["dead"] {
		t.Fatalf("a node at StaleFailureFloor must be reported stale: %v", stale)
	}
	if got["never-pulled"] {
		t.Fatalf("a node with no recorded pulls must never be reported stale: %v", stale)
	}
}
