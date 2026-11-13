package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// S3 (second audit): the writable-roots grant was re-derived from
// <gitdir>/commondir and HEAD at every turn, both of which a previous turn can
// rewrite. It must come from the values recorded at worktree creation.
func TestCodexGrantUsesRecordedGitDirsNotRewrittenFiles(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "grant-recorded-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	repo, _ = filepath.EvalSymlinks(repo)
	g := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, a...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	g(repo, "init", "-q")
	g(repo, "commit", "-q", "--allow-empty", "-m", "base")
	w, err := worktree.Create(repo, "s3", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	before := strings.Join(codexWritableRootsArg(w.Dir), " ")
	if !strings.Contains(before, filepath.Join(repo, ".git", "refs", "heads", "polaris")) {
		t.Fatalf("a run branch must get only its own ref directory: %s", before)
	}

	// A previous turn rewrites commondir (to another repo's .git) and HEAD
	// (to a durable-lane-looking branch).
	other := filepath.Join(t.TempDir(), "other.git")
	_ = os.MkdirAll(filepath.Join(other, "objects"), 0o755)
	_ = os.MkdirAll(filepath.Join(other, "refs", "heads"), 0o755)
	gitdir := g(w.Dir, "rev-parse", "--absolute-git-dir")
	_ = os.WriteFile(filepath.Join(gitdir, "commondir"), []byte(other+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/agent/x\n"), 0o644)

	after := strings.Join(codexWritableRootsArg(w.Dir), " ")
	if strings.Contains(after, other) {
		t.Fatalf("the grant followed a rewritten commondir to %s:\n%s", other, after)
	}
	if after != before {
		t.Fatalf("the grant must be derived from recorded values and not change:\nbefore %s\nafter  %s", before, after)
	}
}

// A sandboxed codex turn marks its tree so the capture git runs confined too.
func TestSandboxedCodexTurnMarksTheTreeConfined(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "grant-confined-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	repo, _ = filepath.EvalSymlinks(repo)
	for _, a := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "base"}} {
		c := exec.Command("git", append([]string{"-C", repo}, a...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	w, err := worktree.Create(repo, "conf", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if worktree.IsConfined(w.Dir) {
		t.Fatal("not confined before a sandboxed turn")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	_ = (codexAgent{}).Command(t.Context(), w.Dir, "", "x", "", "acceptEdits", "")
	if !worktree.IsConfined(w.Dir) {
		t.Fatal("a workspace-write codex turn must mark its tree confined")
	}
}
