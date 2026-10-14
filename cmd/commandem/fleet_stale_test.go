package main

// Red-first tests for the 2026-10-14 stale-fleet-node fix (Mission 800): a
// node unreachable on repeated pulls (e.g. the owner's own
// "outpost-rehearsal") printed the SAME "commandem: N fleet node(s)
// unreachable" stderr line on every single queue/status/web pull forever.
// noteUnreachableNodes now demotes that to once per fleetWarnWindow
// (internal/fleet.ShouldWarnStderr), while every pull still records
// reachability (recordFleetReachability -> internal/fleet.
// RecordReachability) so `doctor` and the `status` banner can still name a
// persistently-dead node via fleet.StaleNodes even while the stderr note
// itself stays silent.

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
)

// captureStderr runs fn with os.Stderr redirected to a pipe and returns
// everything it wrote. Mirrors the capture pattern already used elsewhere
// in this package (e.g. collaboration_recovery_inbox_test.go's
// execRecoveryInbox) for isolating one stream.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	w.Close()
	os.Stderr = old
	return <-done
}

// TestNoteUnreachableNodesDemotesToOncePerWindow: the FIRST call for a
// never-warned node prints the stderr note; an immediate second call for
// the SAME node must stay completely silent.
func TestNoteUnreachableNodesDemotesToOncePerWindow(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	first := captureStderr(t, func() { noteUnreachableNodes([]string{"outpost-rehearsal"}) })
	if !strings.Contains(first, "outpost-rehearsal") || !strings.Contains(first, "unreachable") {
		t.Fatalf("first call must warn, got %q", first)
	}

	second := captureStderr(t, func() { noteUnreachableNodes([]string{"outpost-rehearsal"}) })
	if second != "" {
		t.Fatalf("second call within the window must be silent, got %q", second)
	}
}

// TestNoteUnreachableNodesStillWarnsForAFreshlyDownDifferentNode proves the
// demotion is scoped per node: one node's silence must never suppress a
// DIFFERENT node's first-ever warning in the same call.
func TestNoteUnreachableNodesStillWarnsForAFreshlyDownDifferentNode(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	captureStderr(t, func() { noteUnreachableNodes([]string{"stale-node"}) })

	out := captureStderr(t, func() { noteUnreachableNodes([]string{"stale-node", "freshly-down"}) })
	if strings.Contains(out, "stale-node") {
		t.Fatalf("the already-warned node must stay silent, got %q", out)
	}
	if !strings.Contains(out, "freshly-down") {
		t.Fatalf("the freshly-down node must still warn, got %q", out)
	}
}

// TestFleetStaleBannerLine is the pure decision behind status's interactive
// banner -- unit-tested directly (like workbenchIdleBannerLine) since the
// banner itself is gated behind isTerminal(os.Stdout) and can't be observed
// through execVerb's pipe-based capture.
func TestFleetStaleBannerLine(t *testing.T) {
	if got := fleetStaleBannerLine(nil); got != "" {
		t.Fatalf("no stale nodes must be silent, got %q", got)
	}
	got := fleetStaleBannerLine([]string{"outpost-rehearsal"})
	if !strings.Contains(got, "outpost-rehearsal") || !strings.Contains(got, "commandem fleet rm") {
		t.Fatalf("banner must name the node and the fix, got %q", got)
	}
}

// TestDoctorAndFleetSurfaceStaleFleetNodeHint drives the real `doctor` and
// `fleet` verbs through execVerb: a node recorded unreachable
// StaleFailureFloor times in a row (via fleet.RecordReachability directly,
// so the test needs no real network) is named by `doctor --json`'s
// stale_fleet_nodes array, `doctor`'s text output, and `fleet --json`'s
// per-node `stale` field -- each with the `commandem fleet rm` fix.
func TestDoctorAndFleetSurfaceStaleFleetNodeHint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	if err := fleet.Add(fleet.Node{Name: "outpost-rehearsal", BaseURL: "https://example.invalid:7375", Token: "t"}); err != nil {
		t.Fatalf("fleet.Add: %v", err)
	}
	for i := 0; i < fleet.StaleFailureFloor; i++ {
		fleet.RecordReachability("outpost-rehearsal", false)
	}

	if code, out := execVerb(t, "doctor", "--json"); code != 0 || !strings.Contains(out, `"stale_fleet_nodes"`) ||
		!strings.Contains(out, "outpost-rehearsal") {
		t.Fatalf("doctor --json missing stale_fleet_nodes for outpost-rehearsal (code=%d):\n%s", code, out)
	}
	if _, out := execVerb(t, "doctor"); !strings.Contains(out, "outpost-rehearsal") || !strings.Contains(out, "commandem fleet rm outpost-rehearsal") {
		t.Fatalf("doctor text output missing the stale-node fix:\n%s", out)
	}
}

// TestFleetListJSONReportsStaleField drives `commandem fleet --json`
// (a different pull path from doctor's, fleetList's own fleet.FetchRuns
// call) through the same persisted record, proving BOTH pull paths feed
// and read the one fleet.StaleNodes contract.
func TestFleetListJSONReportsStaleField(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := fleet.Add(fleet.Node{Name: "outpost-rehearsal", BaseURL: "https://example.invalid:7375", Token: "t"}); err != nil {
		t.Fatalf("fleet.Add: %v", err)
	}
	for i := 0; i < fleet.StaleFailureFloor; i++ {
		fleet.RecordReachability("outpost-rehearsal", false)
	}
	_, out := execVerb(t, "fleet", "--json")
	if !strings.Contains(out, `"stale": true`) {
		t.Fatalf("fleet --json did not mark the node stale:\n%s", out)
	}
}

// TestQueueCallsDemoteStderrAcrossRealInvocations is the integration case
// for the stderr demotion through the REAL `commandem queue` path (not a
// direct noteUnreachableNodes call) -- `queueOnce` is one of
// noteUnreachableNodes's actual callers. A registered, genuinely
// unreachable node (an address nothing listens on, so the dial fails fast)
// must warn on the first `queue` call and stay silent on an immediate
// second one, without changing queue's own exit code.
func TestQueueCallsDemoteStderrAcrossRealInvocations(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := fleet.Add(fleet.Node{Name: "dead-node", BaseURL: "http://127.0.0.1:1", Token: "t"}); err != nil {
		t.Fatalf("fleet.Add: %v", err)
	}

	code1, out1 := execVerb(t, "queue", "--json")
	if code1 != 0 {
		t.Fatalf("queue --json (empty queue + a dead node) exited %d: %s", code1, out1)
	}
	if !strings.Contains(out1, "dead-node") || !strings.Contains(out1, "unreachable") {
		t.Fatalf("first queue call did not warn about the dead node:\n%s", out1)
	}

	code2, out2 := execVerb(t, "queue", "--json")
	if code2 != 0 {
		t.Fatalf("second queue --json exited %d: %s", code2, out2)
	}
	if strings.Contains(out2, "unreachable") {
		t.Fatalf("second queue call within the warn window should be silent about it:\n%s", out2)
	}
}
