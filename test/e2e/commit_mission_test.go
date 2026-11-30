package e2e

import (
	"os/exec"
	"strings"
	"testing"
)

// `commandem commit <pat> -m MSG` fills the Mission: trailer the commit-msg
// and pre-push hooks require ("Pushes need a Mission: trailer").
func TestCommitFillsMissionTrailer(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("trl")
	writeF(t, dir+"/a.txt", "a\n")
	if out, err := exec.Command("git", "-C", dir, "add", "a.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}

	// No resolvable Mission: refuse, quote the rule, print the exact fix.
	_, stderr, code := c.run("commit", "trl", "-m", "fix(trl): add a")
	if code == 0 {
		t.Fatalf("expected refusal with no Mission; stderr=%s", stderr)
	}
	for _, want := range []string{"Pushes need a Mission: trailer", "--mission m-<id>"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("refusal missing %q:\n%s", want, stderr)
		}
	}
	if out, _ := exec.Command("git", "-C", dir, "log", "--format=%s").Output(); strings.Contains(string(out), "add a") {
		t.Fatalf("refused commit still landed:\n%s", out)
	}

	// Explicit --mission: dry-run shows the trailer, then commit writes it.
	stdout, stderr, code := c.run("commit", "trl", "-m", "fix(trl): add a", "--mission", "Trl@m-abc123", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Mission: m-abc123") {
		t.Fatalf("dry-run code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, stderr, code = c.run("commit", "trl", "-m", "fix(trl): add a", "--mission", "m-abc123"); code != 0 {
		t.Fatalf("commit code=%d stderr=%s", code, stderr)
	}
	body, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%B").Output()
	if !strings.Contains(string(body), "\n\nMission: m-abc123") {
		t.Errorf("trailer missing from commit body:\n%s", body)
	}
}
