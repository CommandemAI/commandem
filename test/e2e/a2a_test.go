package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// `commandem a2a send/log` (phase 388): staging a Tier-1 peer message writes a
// record + an audited ledger entry, and the bus is CLOSED so nothing is
// delivered from the CLI. Blackbox on the real binary.
func TestA2AStagesAndAudits(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("peerproj")

	out, errb, code := c.run("a2a", "send", "peerproj", "consider the shared parser")
	if code != 0 {
		t.Fatalf("a2a send exited %d\nstderr: %s", code, errb)
	}
	if !strings.Contains(out, "staged Tier-1 advisory for peerproj") || !strings.Contains(out, "DISABLED") {
		t.Errorf("send output wrong (want staged + DISABLED default):\n%s", out)
	}
	// The ledger records the staging (governance rail).
	logOut, _, code := c.run("a2a", "log")
	if code != 0 || !strings.Contains(logOut, "staged") || !strings.Contains(logOut, "peerproj") {
		t.Errorf("a2a log missing the staged entry:\n%s", logOut)
	}
	// A record file exists under the a2a store; nothing was delivered.
	dir := filepath.Join(c.home, "Library", "Application Support", "commandem", "a2a")
	if entries, _ := filepathGlobJSON(dir); len(entries) != 1 {
		t.Errorf("want 1 staged record on disk, got %d", len(entries))
	}

	// Contract errors: no subcommand -> 2; send with no message -> 2.
	if _, _, code := c.run("a2a"); code != 2 {
		t.Errorf("bare a2a exited %d, want 2", code)
	}
	if _, _, code := c.run("a2a", "send", "peerproj"); code != 2 {
		t.Errorf("a2a send with no message exited %d, want 2", code)
	}
}

func filepathGlobJSON(dir string) ([]string, error) {
	return filepath.Glob(filepath.Join(dir, "*.json"))
}
