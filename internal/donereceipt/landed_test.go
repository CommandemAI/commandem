package donereceipt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", name)
	gitIn(t, dir, "commit", "-q", "-m", name)
	return gitIn(t, dir, "rev-parse", "--short", "HEAD")
}

func TestOpenGapsDropsLandedWork(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	commitFile(t, repo, "base")
	// ancestor: a branch merged by fast-forward
	gitIn(t, repo, "checkout", "-q", "-b", "ff")
	ffHead := commitFile(t, repo, "ff")
	// cherry-picked: a branch whose commit was copied onto main
	gitIn(t, repo, "checkout", "-q", "main")
	gitIn(t, repo, "checkout", "-q", "-b", "cp")
	cpHead := commitFile(t, repo, "cp")
	// unlanded
	gitIn(t, repo, "checkout", "-q", "main")
	gitIn(t, repo, "checkout", "-q", "-b", "open")
	openHead := commitFile(t, repo, "open")
	gitIn(t, repo, "checkout", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "ff")
	gitIn(t, repo, "cherry-pick", cpHead)

	now := time.Now()
	for _, r := range []Row{
		{Branch: "ff", Head: ffHead}, {Branch: "cp", Head: cpHead}, {Branch: "open", Head: openHead},
		{Branch: "gone", Head: "deadbee"},
	} {
		r.Worktree, r.At, r.Missing = repo, now, []string{"pkg"}
		if err := appendRow(r); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]bool{}
	for _, r := range OpenGaps(now) {
		got[r.Branch] = true
	}
	if got["ff"] || got["cp"] {
		t.Fatalf("landed gaps must clear: %v", got)
	}
	if !got["open"] {
		t.Fatalf("an unlanded head stays: %v", got)
	}
	if !got["gone"] {
		t.Fatalf("an unknown head (git cannot answer) stays: %v", got)
	}
}

func TestOpenGapsKeepsGapWhenWorktreeUnreadable(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now()
	if err := appendRow(Row{Branch: "b", Head: "abc1234", Worktree: filepath.Join(t.TempDir(), "missing"), At: now, Missing: []string{"pkg"}}); err != nil {
		t.Fatal(err)
	}
	if len(OpenGaps(now)) != 1 {
		t.Fatal("unreadable git keeps the gap")
	}
}
