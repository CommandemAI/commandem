package e2e

import (
	"strings"
	"testing"
)

// `brief` writes CLAUDE.md in EVERY registered project. Every other
// pattern-taking verb in this surface reads a leading positional as the project
// to scope to, so `commandem brief <project>` reads as scoped -- and cobra's
// default (ArbitraryArgs) silently DISCARDED it, running the full fleet sweep.
// Found 2026-09-06 by typing exactly that and watching the dry run list all 46
// projects. On the surface's widest writer, a silently-ignored scoping argument
// is the worst possible default, so it is refused.
func TestBriefRefusesAStrayPatternInsteadOfSweepingTheFleet(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("briefproj")

	out, errb, code := c.run("brief", "briefproj")
	if code == 0 {
		t.Fatalf("brief <pattern> must NOT succeed -- it would silently sweep every project\nstdout: %s", out)
	}
	both := out + errb
	// The refusal has to be a REDIRECT, not a dead end: it must name the real
	// scoping flag and echo back the argument being rejected.
	for _, want := range []string{"takes no <pattern>", "--group", "briefproj"} {
		if !strings.Contains(both, want) {
			t.Errorf("refusal missing %q:\nstdout: %s\nstderr: %s", want, out, errb)
		}
	}
}

// The legitimate fleet-wide form must keep working, and must stay a DRY RUN --
// a verb that writes 46 repos never acts without --apply.
func TestBriefBareStillDryRunsTheFleet(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("briefproj")

	out, errb, code := c.run("brief")
	if code != 0 {
		t.Fatalf("bare brief exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if strings.Contains(out, "wrote ") {
		t.Errorf("bare brief must be a dry run, not a write:\n%s", out)
	}
}
