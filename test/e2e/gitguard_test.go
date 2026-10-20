package e2e

import (
	"strings"
	"testing"
)

// The gitguard sentinel (the 2026-08-13 git-metadata corruption postmortem's
// watch half): `--once` must enumerate the watched metadata files -- the
// shared config and index -- for a registered git repo, and refuse cleanly
// with nothing to watch.
func TestGitguardOnceBaseline(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("guardproj")

	out, errb, code := c.run("gitguard", "guardproj", "--once")
	if code != 0 {
		t.Fatalf("gitguard --once exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	for _, want := range []string{"watching", "baseline repo=guardproj kind=config", "kind=index"} {
		if !strings.Contains(out, want) {
			t.Errorf("gitguard --once output missing %q:\n%s", want, out)
		}
	}
}

func TestGitguardEmptyRegistryRefuses(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	_, errb, code := c.run("gitguard", "--once")
	if code == 0 {
		t.Fatal("gitguard with an empty registry exited 0; want a clear refusal")
	}
	if !strings.Contains(errb, "no ") {
		t.Errorf("refusal not explained on stderr: %s", errb)
	}
}
