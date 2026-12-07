package main

import (
	"strings"
	"testing"
)

// Demo 2026-12-06: Review showed "Pull requests: Could not read" on a machine
// with no gh. A missing gh must be named plainly, not read as a failed lookup.
func TestReviewsNamesAMissingGHCLI(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("PATH", t.TempDir()) // no gh on PATH
	for _, args := range [][]string{{"reviews", "--json"}, {"reviews"}} {
		code, out, diag := roleVerb(t, args...)
		if code == 0 {
			t.Errorf("%v: missing gh reported success: %s %s", args, out, diag)
		}
		if !strings.Contains(diag, "GitHub CLI (gh) is not installed") {
			t.Errorf("%v: stderr = %q, want it to say the GitHub CLI (gh) is not installed", args, diag)
		}
		if !strings.Contains(diag, "brew install gh") {
			t.Errorf("%v: stderr = %q, want the install command", args, diag)
		}
		if strings.Contains(out, "No PRs") {
			t.Errorf("%v: missing gh claims no PRs: %q", args, out)
		}
	}
}
