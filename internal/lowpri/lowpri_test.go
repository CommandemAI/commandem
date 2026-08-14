package lowpri

import (
	"os"
	"testing"
)

// The opt-out is the only path testable IN-PROCESS: setpriority is one-way
// for an unprivileged process (nice can rise, never fall back), so calling
// the real demotion here would slow the whole remaining test run. The
// demotion itself is covered behaviorally in test/e2e (subprocess-isolated,
// TestBatchVerbsSelfDemote).
func TestDemoteHonorsOptOut(t *testing.T) {
	before := DemotedForTesting()
	os.Setenv("COMMANDEM_NO_DEMOTE", "1")
	defer os.Unsetenv("COMMANDEM_NO_DEMOTE")
	Demote("test sweep")
	if got := DemotedForTesting(); got != before {
		t.Fatalf("Demote under COMMANDEM_NO_DEMOTE=1 changed nice %d -> %d", before, got)
	}
}
