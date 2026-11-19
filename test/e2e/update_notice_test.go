package e2e

import (
	"strings"
	"testing"
)

// `commandem update` no longer runs `go install` (the module path is not the
// public repo's path). It prints where updates come from and exits cleanly,
// with nothing on stderr and no toolchain needed.
func TestUpdatePointsAtAppUpdaterAndReleases(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.runEnv([]string{"PATH=/nonexistent"}, "update")
	if code != 0 || stderr != "" {
		t.Fatalf("update: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"built-in updater", "https://github.com/CommandemAI/commandem/releases"} {
		if !strings.Contains(out, want) {
			t.Errorf("update output missing %q: %q", want, out)
		}
	}
}
