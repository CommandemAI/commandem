package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorkbenchLifecycle drives the real binary through create -> land -> rm,
// which is the loop that keeps multi-agent work trunk-based. A unit test can
// prove DecideLand; only this proves the verb wires resolution, the registry
// entry, and the git plumbing together.
func TestWorkbenchLifecycle(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")

	// Create.
	out, stderr, code := c.run("workbench", "new", "codex", "alpha")
	if code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "alpha-codex")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree not created at %s: %v", wt, err)
	}

	// It must be registered as its OWN project -- that distinct entry is what
	// gives the agent a lock slot of its own -- WITHOUT repointing the base.
	projects, _, _ := c.run("projects")
	if !strings.Contains(projects, "alpha-codex") {
		t.Fatalf("workbench not registered as its own project:\n%s", projects)
	}
	if !strings.Contains(projects, repo) {
		t.Fatalf("base project's working_dir was disturbed:\n%s", projects)
	}

	// Nothing to land yet.
	out, _, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 || !strings.Contains(out, "already in sync") {
		t.Fatalf("empty land should be a clean no-op, got %d: %s", code, out)
	}

	// The agent commits in ITS tree.
	writeF(t, filepath.Join(wt, "feature.txt"), "agent work\n")
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "agent work"}} {
		if o, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}

	// rm must REFUSE while the commit has not reached trunk.
	_, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code == 0 {
		t.Fatal("rm must refuse to discard unlanded commits")
	}
	if !strings.Contains(stderr, "land") {
		t.Fatalf("the refusal must name the fix, got: %s", stderr)
	}

	// Land it.
	out, stderr, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 {
		t.Fatalf("land exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "landed 1 commit") {
		t.Fatalf("land did not report the landed commit: %s", out)
	}
	// The work is on trunk in the MAIN checkout.
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("landed work missing from trunk: %v", err)
	}

	// And now rm is clean, because divergence is back to zero.
	out, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code != 0 {
		t.Fatalf("rm after land exited %d: %s%s", code, out, stderr)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still present after rm")
	}
	projects, _, _ = c.run("projects")
	if strings.Contains(projects, "alpha-codex") {
		t.Fatalf("registry entry survived rm:\n%s", projects)
	}
}

// TestWorkbenchRefusesDirtyLand pins the rule that we never move an agent's
// uncommitted work: a dirty workbench is refused, not stashed.
func TestWorkbenchRefusesDirtyLand(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("beta")
	if _, stderr, code := c.run("workbench", "new", "gemini", "beta"); code != 0 {
		t.Fatalf("new exited %d: %s", code, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "beta-gemini")
	writeF(t, filepath.Join(wt, "scratch.txt"), "uncommitted\n")

	_, stderr, code := c.run("workbench", "land", "gemini", "beta")
	if code == 0 {
		t.Fatal("landing a dirty workbench must be refused")
	}
	if !strings.Contains(stderr, "never stashes") {
		t.Fatalf("refusal must explain why, got: %s", stderr)
	}
	// The uncommitted file must still be there, untouched.
	if b, err := os.ReadFile(filepath.Join(wt, "scratch.txt")); err != nil || string(b) != "uncommitted\n" {
		t.Fatalf("refused land disturbed the agent's work: %v %q", err, b)
	}
}
