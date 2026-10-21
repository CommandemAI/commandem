package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// resolveForTest mirrors the package's own resolvePath (EvalSymlinks +
// Clean) so an expected value and the guard's actual output are compared
// as the SAME kind of path. Needed because macOS routes t.TempDir() through
// /var, which is itself a symlink to /private/var: git resolves it on some
// calls and not others (see resolvePath's doc comment), so comparing a
// test's raw, unresolved fixture path against the guard's resolved output
// would fail for a reason that has nothing to do with the behavior under
// test.
func resolveForTest(t *testing.T, p string) string {
	t.Helper()
	return resolvePath(p)
}

// register writes a minimal registry entry for name at workingDir under a
// freshly isolated COMMANDEM_HOME, so registeredProjectAt has something real
// to find. Mirrors the t.Setenv("COMMANDEM_HOME", t.TempDir()) idiom used
// throughout internal/registry's own tests.
func register(t *testing.T, name, workingDir string) {
	t.Helper()
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: workingDir}); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
}

// TestDetectCrossWorktreeWrite_SameWorktree is the overwhelmingly common
// case (a human or agent working where they meant to) and must never be
// flagged, or every ordinary write would be refused.
func TestDetectCrossWorktreeWrite_SameWorktree(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	repo := newRepo(t)
	if v := DetectCrossWorktreeWrite(repo, repo); v != nil {
		t.Fatalf("same worktree flagged as a violation: %+v", v)
	}
	// A subdirectory of the same worktree (e.g. a verb resolves a working_dir
	// that happens to equal cwd exactly, or cwd is a subdir of it) must also
	// resolve to the same toplevel and clear.
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if v := DetectCrossWorktreeWrite(sub, repo); v != nil {
		t.Fatalf("subdir of the same worktree flagged as a violation: %+v", v)
	}
}

// TestDetectCrossWorktreeWrite_WorkbenchIntoPrimary is the exact footgun:
// an agent's cwd is a linked workbench worktree, but the verb resolved a
// DIFFERENT (primary) worktree of the SAME repository as its write target.
func TestDetectCrossWorktreeWrite_WorkbenchIntoPrimary(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	primary := newRepo(t)
	wb := filepath.Join(filepath.Dir(primary), "worktrees", "commandem-claude-x")
	if err := Create(primary, wb, BranchFor("claude-x")); err != nil {
		t.Fatal(err)
	}
	register(t, "Commandem", primary)
	register(t, "Commandem-claude-x", wb)

	v := DetectCrossWorktreeWrite(wb, primary)
	if v == nil {
		t.Fatal("expected a violation: cwd is the workbench, target is the primary checkout")
	}
	if got, want := v.CallerDir, resolveForTest(t, wb); got != want {
		t.Fatalf("CallerDir = %q, want %q", got, want)
	}
	if got, want := v.TargetDir, resolveForTest(t, primary); got != want {
		t.Fatalf("TargetDir = %q, want %q", got, want)
	}
	if v.CallerProject != "Commandem-claude-x" {
		t.Fatalf("CallerProject = %q, want the workbench's own registered name", v.CallerProject)
	}
}

// TestDetectCrossWorktreeWrite_PrimaryIntoWorkbench is the reverse
// direction: the process's cwd is the primary checkout, but the resolved
// write target is a DIFFERENT worktree (a workbench) of the same
// repository. The guard is symmetric by design -- a mismatch is never
// intentional in either direction.
func TestDetectCrossWorktreeWrite_PrimaryIntoWorkbench(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	primary := newRepo(t)
	wb := filepath.Join(filepath.Dir(primary), "worktrees", "commandem-claude-x")
	if err := Create(primary, wb, BranchFor("claude-x")); err != nil {
		t.Fatal(err)
	}

	v := DetectCrossWorktreeWrite(primary, wb)
	if v == nil {
		t.Fatal("expected a violation: cwd is primary, target is the workbench")
	}
	if got, want := v.CallerDir, resolveForTest(t, primary); got != want {
		t.Fatalf("CallerDir = %q, want %q", got, want)
	}
	if got, want := v.TargetDir, resolveForTest(t, wb); got != want {
		t.Fatalf("TargetDir = %q, want %q", got, want)
	}
	// Nothing was registered at the primary dir in this test -- the
	// suggestion is simply omitted, not an error.
	if v.CallerProject != "" {
		t.Fatalf("CallerProject = %q, want empty (nothing registered there)", v.CallerProject)
	}
}

// TestDetectCrossWorktreeWrite_UnrelatedRepos: two entirely separate git
// repositories must never be flagged just because a pattern happened to
// resolve one while cwd sits in the other -- that's ordinary multi-project
// use, not the footgun.
func TestDetectCrossWorktreeWrite_UnrelatedRepos(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a := newRepo(t)
	b := newRepo(t)
	if v := DetectCrossWorktreeWrite(a, b); v != nil {
		t.Fatalf("unrelated repositories flagged as a violation: %+v", v)
	}
}

// TestDetectCrossWorktreeWrite_NonGitCwd: a cwd outside any git repository
// (e.g. a scheduled job started from $HOME, or a plain directory) must fail
// OPEN -- this guard adds a safety net on top of existing writes and must
// never itself block a write it has no topology to reason about.
func TestDetectCrossWorktreeWrite_NonGitCwd(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	notGit := t.TempDir()
	target := newRepo(t)
	if v := DetectCrossWorktreeWrite(notGit, target); v != nil {
		t.Fatalf("non-git cwd flagged as a violation: %+v", v)
	}
	// And the reverse: a target that doesn't exist / isn't git yet.
	if v := DetectCrossWorktreeWrite(target, notGit); v != nil {
		t.Fatalf("non-git target flagged as a violation: %+v", v)
	}
}

// TestDetectCrossWorktreeWrite_SiblingWorkbenches: two DIFFERENT workbenches
// of the same repo (neither is the primary) must also be flagged -- the
// mechanism is "different worktree of the same repo," not "primary
// specifically."
func TestDetectCrossWorktreeWrite_SiblingWorkbenches(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	primary := newRepo(t)
	wbA := filepath.Join(filepath.Dir(primary), "worktrees", "commandem-claude-a")
	wbB := filepath.Join(filepath.Dir(primary), "worktrees", "commandem-claude-b")
	if err := Create(primary, wbA, BranchFor("claude-a")); err != nil {
		t.Fatal(err)
	}
	if err := Create(primary, wbB, BranchFor("claude-b")); err != nil {
		t.Fatal(err)
	}
	register(t, "Commandem-claude-a", wbA)

	v := DetectCrossWorktreeWrite(wbA, wbB)
	if v == nil {
		t.Fatal("expected a violation between two sibling workbenches of the same repo")
	}
	if v.CallerProject != "Commandem-claude-a" {
		t.Fatalf("CallerProject = %q, want the caller's own registered workbench", v.CallerProject)
	}
}
