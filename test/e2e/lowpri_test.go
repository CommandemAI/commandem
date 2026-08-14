package e2e

import (
	"strings"
	"testing"
)

// The batch-verb self-demotion (internal/lowpri; the 2026-08-14 saturation
// wedge: a default-priority health sweep pegged 16 cores and starved the
// GUI). A multi-project batch verb must disclose the demotion on stderr;
// COMMANDEM_NO_DEMOTE=1 must silence it. Subprocess-isolated here because
// an unprivileged process cannot lower its nice back -- the demotion must
// never run inside the test binary itself.
func TestBatchVerbsSelfDemote(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("lowpri-a")
	c.gitRepo("lowpri-b")

	// brief (dry-run, multi-project) crosses the demotion threshold.
	_, errb, code := c.run("brief")
	if code != 0 {
		t.Fatalf("brief exited %d\nstderr: %s", code, errb)
	}
	if !strings.Contains(errb, "background priority") {
		t.Errorf("multi-project brief did not disclose self-demotion on stderr:\n%s", errb)
	}

	_, errb, code = c.runEnv([]string{"COMMANDEM_NO_DEMOTE=1"}, "brief")
	if code != 0 {
		t.Fatalf("brief (no-demote) exited %d\nstderr: %s", code, errb)
	}
	if strings.Contains(errb, "background priority") {
		t.Errorf("COMMANDEM_NO_DEMOTE=1 did not suppress the demotion:\n%s", errb)
	}
}
