package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRepo makes a temp git repo with one commit (a README) and returns its
// path. Identity is forced via env so the test works on a machine with no
// global git config.
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		// cleanGitEnv strips inherited GIT_DIR / GIT_INDEX_FILE so the helper
		// targets the temp repo even when the test itself runs inside a git
		// hook (pre-commit sets those) -- the same scrub the package uses.
		cmd.Env = append(cleanGitEnv(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "t")
	run("config", "user.email", "t@t")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	return dir
}

func branchExists(repo, branch string) bool {
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/"+branch)
	cmd.Env = cleanGitEnv()
	return cmd.Run() == nil
}

func TestCreateRunCommitIsolated(t *testing.T) {
	repo := initRepo(t)
	wt, err := Create(repo, "autopilot test", "abc")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = wt.Discard() })

	// The "agent" writes a new file + edits an existing one IN THE WORKTREE.
	if err := os.WriteFile(filepath.Join(wt.Dir, "new.txt"), []byte("agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "README.md"), []byte("hello\nedited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The core guarantee: the user's working tree is UNTOUCHED.
	if _, err := os.Stat(filepath.Join(repo, "new.txt")); err == nil {
		t.Error("isolation breached: the agent's file appeared in the source working tree")
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "README.md")); string(b) != "hello\n" {
		t.Errorf("isolation breached: source README modified to %q", string(b))
	}

	changed, err := wt.Commit("agent run")
	if err != nil || !changed {
		t.Fatalf("Commit: changed=%v err=%v (want true,nil)", changed, err)
	}

	if stat, _ := wt.Stat(); !strings.Contains(stat, "file") {
		t.Errorf("Stat = %q, expected a diffstat", stat)
	}
	diff, _ := wt.Diff()
	if !strings.Contains(diff, "new.txt") || !strings.Contains(diff, "edited") {
		t.Errorf("Diff is missing the agent's changes:\n%s", diff)
	}
	if !branchExists(repo, wt.Branch) {
		t.Errorf("branch %q should exist for review after Commit", wt.Branch)
	}
}

func TestCommitNoChangesIsNoOp(t *testing.T) {
	repo := initRepo(t)
	wt, err := Create(repo, "noop", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wt.Discard() })
	changed, err := wt.Commit("nothing")
	if err != nil || changed {
		t.Errorf("Commit with no changes: changed=%v err=%v (want false,nil)", changed, err)
	}
}

func TestDiscardRemovesBranchAndDir(t *testing.T) {
	repo := initRepo(t)
	wt, err := Create(repo, "x", "y")
	if err != nil {
		t.Fatal(err)
	}
	dir, branch := wt.Dir, wt.Branch
	if err := wt.Discard(); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("worktree dir should be gone after Discard")
	}
	if branchExists(repo, branch) {
		t.Error("branch should be gone after Discard")
	}
}

func TestRemoveKeepsBranch(t *testing.T) {
	repo := initRepo(t)
	wt, err := Create(repo, "keep", "z")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wt.Discard() })
	if err := wt.Remove(); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !branchExists(repo, wt.Branch) {
		t.Error("Remove must keep the branch (for later review/merge)")
	}
}

func TestResumeExistingRunBranchPreservesPartialWork(t *testing.T) {
	repo := initRepo(t)
	first, err := Create(repo, "paused", "z")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(first.Dir, "partial.txt"), []byte("before review\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := first.Commit("checkpoint before context review"); err != nil || !changed {
		t.Fatalf("checkpoint changed=%v err=%v", changed, err)
	}
	branch := first.Branch
	if err := first.Remove(); err != nil {
		t.Fatal(err)
	}

	resumed, err := Resume(repo, branch)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	t.Cleanup(func() { _ = resumed.Discard() })
	if data, err := os.ReadFile(filepath.Join(resumed.Dir, "partial.txt")); err != nil || string(data) != "before review\n" {
		t.Fatalf("resumed partial work = %q err=%v", data, err)
	}
	if changed, err := resumed.Commit("nothing new"); err != nil || changed {
		t.Fatalf("resumed no-op changed=%v err=%v", changed, err)
	}
	if committed, err := resumed.HasCommits(); err != nil || !committed {
		t.Fatalf("resumed branch HasCommits=%v err=%v", committed, err)
	}
}

func TestCreateNonGitFails(t *testing.T) {
	if _, err := Create(t.TempDir(), "x", "y"); err == nil {
		t.Error("Create on a non-git dir should fail loudly")
	}
}

// An agent that commits its own work leaves a clean index: Commit correctly
// reports nothing to commit, and HasCommits must still see the work.
func TestHasCommitsSeesAgentSelfCommits(t *testing.T) {
	repo := initRepo(t)
	wt, err := Create(repo, "selfcommit", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wt.Discard() })
	if got, err := wt.HasCommits(); err != nil || got {
		t.Fatalf("fresh worktree HasCommits = %v, %v; want false", got, err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "doc.md"), []byte("design\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=a", "-c", "user.email=a@a", "commit", "-q", "-m", "agent work"}} {
		cmd := exec.Command("git", append([]string{"-C", wt.Dir}, args...)...)
		cmd.Env = cleanGitEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if changed, err := wt.Commit("wrap"); err != nil || changed {
		t.Fatalf("Commit after self-commit: changed=%v err=%v; want false,nil", changed, err)
	}
	if got, err := wt.HasCommits(); err != nil || !got {
		t.Fatalf("HasCommits after an agent commit = %v, %v; want true", got, err)
	}
}
