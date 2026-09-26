package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/worktree"
)

func TestReadOnlyFlagParity(t *testing.T) {
	root := newRootCmd()
	for _, name := range []string{"autopilot", "orchestrate", "conduct"} {
		cmd, _, err := root.Find([]string{name})
		if err != nil || cmd == nil {
			t.Fatalf("find %s: %v", name, err)
		}
		f := cmd.Flags().Lookup("read-only")
		if f == nil || f.Value.Type() != "bool" {
			t.Fatalf("%s read-only flag = %#v", name, f)
		}
	}
}

func TestCommitWorktreeQuietPreservesWorkerAuthoredCommit(t *testing.T) {
	repo := t.TempDir()
	runGitForReadOnlyTest(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitForReadOnlyTest(t, repo, "add", "base.txt")
	runGitForReadOnlyTest(t, repo, "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "base")
	w, err := worktree.Create(repo, "read-only-test", time.Now().Format("150405.000000"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "agent.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitForReadOnlyTest(t, w.Dir, "add", "agent.txt")
	runGitForReadOnlyTest(t, w.Dir, "-c", "user.name=agent", "-c", "user.email=agent@localhost", "commit", "-qm", "agent commit")

	branch, stat, note, _, _ := commitWorktreeQuiet(w, &sync.Mutex{}, "")
	if branch == "" || stat == "" || note != "" {
		t.Fatalf("self-committed work was not preserved: branch=%q stat=%q note=%q", branch, stat, note)
	}
	runGitForReadOnlyTest(t, repo, "branch", "-D", branch)
}

func runGitForReadOnlyTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestReadOnlyGoalExplainsNoMutationContract(t *testing.T) {
	if got := readOnlyGoal("inspect", false); got != "inspect" {
		t.Fatalf("disabled goal = %q", got)
	}
	got := readOnlyGoal("inspect", true)
	for _, want := range []string{"inspection-only", "Do not edit", "Report findings only"} {
		if !strings.Contains(got, want) {
			t.Fatalf("goal %q lacks %q", got, want)
		}
	}
	if got := agentVerificationGate("", "", true); got == "" {
		t.Fatal("read-only contract did not satisfy the non-Claude verifier requirement")
	}
	if got := agentVerificationGate("", "http://127.0.0.1:3000/?token=secret", false); got != "browser verification: http://127.0.0.1:3000/" {
		t.Fatalf("browser verification gate = %q", got)
	}
}
