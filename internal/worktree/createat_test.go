package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// commitFile adds + commits a change in repo, returning the new commit SHA.
func commitFile(t *testing.T, repo, name, content, msg string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(cleanGitEnv(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", msg)
	sha, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(sha)
}

// TestCreateAt pins the rollback-to-an-exact-past-commit primitive
// (OWNER DECISION 2026-10-28 §5): a worktree checked out at a SPECIFIC
// PAST commit, not HEAD -- Create() always uses HEAD, which is wrong for
// "re-deploy the commit from before the last N deploys" when HEAD has
// since moved on.
func TestCreateAt(t *testing.T) {
	repo := initRepo(t)
	oldSHA, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	oldSHA = strings.TrimSpace(oldSHA)
	// Move HEAD on, so oldSHA is now a PAST commit.
	commitFile(t, repo, "README.md", "hello\nnewer\n", "advance")

	wt, err := CreateAt(repo, "rollback test", "xyz", oldSHA)
	if err != nil {
		t.Fatalf("CreateAt: %v", err)
	}
	t.Cleanup(func() { _ = wt.Discard() })

	if wt.Base() != oldSHA {
		t.Errorf("Base() = %q, want %q", wt.Base(), oldSHA)
	}
	content, err := os.ReadFile(filepath.Join(wt.Dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "hello\n" {
		t.Errorf("worktree content = %q, want the OLD commit's content %q", content, "hello\n")
	}

	// An unknown commit is refused cleanly, not a panic/hang.
	if _, err := CreateAt(repo, "rollback test", "bad", "0000000000000000000000000000000000000000"); err == nil {
		t.Error("expected an error for a nonexistent commit")
	}
}
