package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// tempGitRepo creates a fresh git repo with one commit in t.TempDir() and
// returns its path. Hermetic: no dependency on the author's machine layout
// (this test used to hardcode an absolute author path, which failed
// `go test ./...` for every cloner).
func tempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f.txt")
	run("commit", "-q", "-m", "init")
	return dir
}

// TestFetchAgainstTempRepo smoke-tests Fetch against a real (temporary) git
// repo: branch + last-commit-time are populated, a non-repo path is never
// in the results, and the Dirty/DirtyFileCount invariant holds.
func TestFetchAgainstTempRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := tempGitRepo(t)
	results := Fetch(context.Background(), []string{dir, "/tmp/definitely-not-a-repo"})
	if len(results) != 1 {
		t.Fatalf("expected exactly 1 git repo detected, got %d", len(results))
	}
	gs, ok := results[dir]
	if !ok {
		t.Fatal("temp repo not in results")
	}
	if gs.Branch == "" {
		t.Error("expected non-empty branch name")
	}
	if gs.LastCommitTime.IsZero() {
		t.Error("expected non-zero LastCommitTime for a repo with a commit")
	}
	if gs.LastCommitSubject != "init" {
		t.Errorf("LastCommitSubject = %q, want %q (the commit message)", gs.LastCommitSubject, "init")
	}
	if !gs.Dirty && gs.DirtyFileCount != 0 {
		t.Errorf("not dirty but DirtyFileCount=%d (expected 0)", gs.DirtyFileCount)
	}
	if gs.Dirty && gs.DirtyFileCount == 0 {
		t.Error("dirty but DirtyFileCount=0 (expected >0)")
	}
}

func TestReflogPath(t *testing.T) {
	// .git as a directory -> <dir>/.git/logs/HEAD
	d1 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d1, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := reflogPath(d1); got != filepath.Join(d1, ".git", "logs", "HEAD") {
		t.Errorf("dir .git: got %q", got)
	}

	// .git as a relative pointer file ("gitdir: .git.nosync") -> resolved
	d2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d2, ".git.nosync"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d2, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := reflogPath(d2); got != filepath.Join(d2, ".git.nosync", "logs", "HEAD") {
		t.Errorf("pointer .git: got %q", got)
	}

	// No .git -> ""
	if got := reflogPath(t.TempDir()); got != "" {
		t.Errorf("missing .git: got %q, want empty", got)
	}
}
