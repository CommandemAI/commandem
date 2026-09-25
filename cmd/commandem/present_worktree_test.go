package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// 2026-09-24: mission 522's approved design doc was committed by the agent
// inside its isolated worktree; presentWorktree saw a clean index, called the
// run "no changes", and Discard() deleted the branch holding the commit. The
// branch must survive when the agent committed its own work.
func TestPresentWorktreeKeepsAnAgentCommittedBranch(t *testing.T) {
	repo := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(repo, "init", "-q")
	git(repo, "config", "user.name", "t")
	git(repo, "config", "user.email", "t@t")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", "-A")
	git(repo, "commit", "-q", "-m", "init")

	wt, err := worktree.Create(repo, "present", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "design.md"), []byte("plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(wt.Dir, "add", "-A")
	git(wt.Dir, "commit", "-q", "-m", "agent committed its own work")

	stat := presentWorktree(wt, "commandem test")
	if stat == "" || !strings.Contains(stat, "1 file changed") {
		t.Fatalf("stat = %q, want the agent's committed change reported", stat)
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/"+wt.Branch).CombinedOutput()
	if err != nil {
		t.Fatalf("branch %s was deleted despite holding the agent's commit: %s", wt.Branch, out)
	}
}

// A run that truly changed nothing still discards its branch.
func TestPresentWorktreeStillDiscardsAnEmptyRun(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "t"}, {"config", "user.email", "t@t"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	_ = os.WriteFile(filepath.Join(repo, "README.md"), []byte("x\n"), 0o644)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	wt, err := worktree.Create(repo, "empty", "t2")
	if err != nil {
		t.Fatal(err)
	}
	if stat := presentWorktree(wt, "commandem test"); stat != "" {
		t.Fatalf("empty run reported %q", stat)
	}
	if exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/"+wt.Branch).Run() == nil {
		t.Fatalf("empty run's branch %s should have been discarded", wt.Branch)
	}
}
