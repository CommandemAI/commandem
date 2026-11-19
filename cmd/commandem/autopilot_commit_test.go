package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// The capture commit is the tool's own commit of agent output, so repository
// hooks must NOT run (audit C1: a hook or agent-edited pre-commit config would
// execute agent-chosen code outside the sandbox). This test used to pin the
// opposite.
func TestPresentWorktreeDoesNotRunRepositoryHooks(t *testing.T) {
	repo := t.TempDir()
	runGitCommitTest(t, repo, "init", "-q")
	writeCommitTest(t, filepath.Join(repo, "base.txt"), "base\n", 0o600)
	runGitCommitTest(t, repo, "add", "base.txt")
	runGitCommitTest(t, repo, "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "base")

	hookDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "hook-ran")
	hook := filepath.Join(hookDir, "pre-commit")
	writeCommitTest(t, hook, "#!/bin/sh\nprintf ran > '"+marker+"'\n", 0o700)
	runGitCommitTest(t, repo, "config", "core.hooksPath", hookDir)

	w, err := worktree.Create(repo, "harness-commit", time.Now().Format("150405.000000"))
	if err != nil {
		t.Fatal(err)
	}
	writeCommitTest(t, filepath.Join(w.Dir, "agent.txt"), "agent work\n", 0o600)
	stat := presentWorktree(w, "commandem autopilot: test")
	if stat == "" {
		t.Fatal("parent-side commit produced no diffstat")
	}
	if got, err := os.ReadFile(marker); err == nil {
		t.Fatalf("pre-commit hook ran during the capture commit: %q", got)
	}
	out := runGitCommitTest(t, repo, "show", "--format=%s", "--name-only", w.Branch)
	for _, want := range []string{"commandem autopilot: test", "agent.txt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("branch show lacks %q:\n%s", want, out)
		}
	}
	runGitCommitTest(t, repo, "branch", "-D", w.Branch)
}

func TestAutopilotSucceededOnlyAcceptsCompletedOutcomes(t *testing.T) {
	for _, reason := range []string{"sentinel", "verified", "until"} {
		if !autopilotSucceeded(reason) {
			t.Errorf("%s should allow auto-merge", reason)
		}
	}
	for _, reason := range []string{"blocked", "max-turns", "budget", "stopped", "error", "read-only-diverged"} {
		if autopilotSucceeded(reason) {
			t.Errorf("%s must preserve the branch without auto-merge", reason)
		}
	}
}

func runGitCommitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func writeCommitTest(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
