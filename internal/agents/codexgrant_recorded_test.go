package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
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

// S-a: every engine that runs under a kernel sandbox marks its tree confined
// at its spawn seam, so the capture git is confined for all of them.
func TestEverySandboxedSpawnSeamMarksTheTreeConfined(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "mark-seams-")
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
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	spawn := map[string]func(dir string){
		"gemini -s exec": func(dir string) { _ = (geminiAgent{}).Command(t.Context(), dir, "", "x", "", "acceptEdits", "") },
		"antigravity --sandbox": func(dir string) {
			_ = (&antigravityAgent{}).Command(t.Context(), dir, "", "x", "", "acceptEdits", "")
		},
		"codex app-server workspaceWrite": func(dir string) { confineCodexThread(ChatOpts{WorkingDir: dir}) },
		"claude --sandbox / runner plan turn": func(dir string) {
			_, _, _, _, _ = setupEgressSandbox(WithWriteConfinement(t.Context()), "claude", nil, dir)
		},
	}
	for name, run := range spawn {
		w, err := worktree.Create(repo, "seam", name[:3])
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Discard() })
		if worktree.IsConfined(w.Dir) {
			t.Fatalf("%s: confined before the spawn", name)
		}
		// Claude's seam refuses before marking the tree when the kernel
		// sandbox is absent. A refusal must never look like confinement.
		if name == "claude --sandbox / runner plan turn" && !sandbox.Available() {
			_, _, _, cleanup, err := setupEgressSandbox(WithWriteConfinement(t.Context()), "claude", nil, w.Dir)
			if cleanup != nil {
				cleanup()
			}
			if err == nil || !strings.Contains(err.Error(), "refusing to run unconfined") {
				t.Fatalf("%s: expected fail-closed refusal, got %v", name, err)
			}
			if worktree.IsConfined(w.Dir) {
				t.Fatalf("%s: refused spawn marked the tree confined", name)
			}
			continue
		}
		run(w.Dir)
		if !worktree.IsConfined(w.Dir) {
			t.Errorf("%s: the spawn seam did not mark the tree confined", name)
		}
	}
}

// A run branch from before the /work leaf (polaris/<name>) resumed after an
// upgrade must not fall back to the whole refs/heads grant.
func TestCodexGrantForAPreWorkLeafRunBranchIsNotAllOfRefsHeads(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "grant-legacy-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	repo, _ = filepath.EvalSymlinks(repo)
	g := func(dir string, a ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, a...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	g(repo, "init", "-q")
	g(repo, "commit", "-q", "--allow-empty", "-m", "base")
	g(repo, "branch", "polaris/legacy-run-20260101")
	w, err := worktree.ResumeAt(repo, "polaris/legacy-run-20260101", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	got := strings.Join(codexWritableRootsArg(w.Dir), " ")
	heads := filepath.Join(repo, ".git", "refs", "heads")
	if strings.Contains(got, `"`+heads+`"`) {
		t.Fatalf("a pre-/work run branch got the whole refs/heads grant:\n%s", got)
	}
	if !strings.Contains(got, `"`+filepath.Join(heads, "polaris")+`"`) {
		t.Fatalf("it must get the polaris/ ref directory:\n%s", got)
	}
}
