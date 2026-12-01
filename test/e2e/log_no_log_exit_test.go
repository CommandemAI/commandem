package e2e

import (
	"strings"
	"testing"
)

// `commandem log` on a project with no resolvable log exits 3 (a structured
// "no log" outcome the app maps to its empty state) with stdout clean. Any
// other failure keeps exit 1, so the app never matches stderr prose.
func TestLogNoLogResolvableExitsThree(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("nologproj")
	out, errb, code := c.run("log", "nologproj")
	if code != 3 {
		t.Fatalf("log exited %d, want 3\nstderr: %s", code, errb)
	}
	if out != "" {
		t.Errorf("stdout must stay clean, got %q", out)
	}
	if !strings.Contains(errb, "commandem: no log resolvable") {
		t.Errorf("stderr should still explain for CLI users: %q", errb)
	}
}
