package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/safegit"
)

func mustOut(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// plantEscape reproduces the audit's C1: an agent granted its own gitdir
// rewrites commondir to a directory it controls, holding a config with
// core.fsmonitor and a pre-commit hook that drop marker files.
func plantEscape(t *testing.T, w *Worktree) (fsmon, hook string) {
	t.Helper()
	gitdir := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--absolute-git-dir")))
	realCommon := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")))
	evil := filepath.Join(w.Dir, ".e")
	if err := os.MkdirAll(filepath.Join(evil, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	fsmon, hook = filepath.Join(t.TempDir(), "PWNED_fsmonitor"), filepath.Join(t.TempDir(), "PWNED_hook")
	script := func(p, marker string) {
		if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script(filepath.Join(evil, "fsmon.sh"), fsmon)
	script(filepath.Join(evil, "hooks", "pre-commit"), hook)
	// Share the real object store and refs so git still works against it.
	for _, n := range []string{"objects", "refs", "HEAD"} {
		_ = os.Symlink(filepath.Join(realCommon, n), filepath.Join(evil, n))
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n\tfsmonitor = " + filepath.Join(evil, "fsmon.sh") + "\n"
	if err := os.WriteFile(filepath.Join(evil, "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitdir, "commondir"), []byte(evil+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fsmon, hook
}

func TestCommitRefusesTamperedCommondirAndRunsNothing(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "new.txt"), []byte("agent work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fsmon, hook := plantEscape(t, w)
	_, err = w.Commit("capture")
	for name, p := range map[string]string{"fsmonitor": fsmon, "pre-commit hook": hook} {
		if _, e := os.Stat(p); e == nil {
			t.Errorf("%s ran as the owner during the post-run commit", name)
		}
	}
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("Commit must refuse a rewritten commondir with ErrTampered, got %v", err)
	}
}

func TestCommitDoesNotRunHooksFromRepoHooksDir(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	marker := filepath.Join(t.TempDir(), "HOOK_RAN")
	hooks := filepath.Join(repo, ".git", "hooks")
	_ = os.MkdirAll(hooks, 0o755)
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := w.Commit("capture")
	if err != nil || !changed {
		t.Fatalf("commit failed: %v %v", changed, err)
	}
	if _, e := os.Stat(marker); e == nil {
		t.Error("pre-commit hook ran during the tool's own capture commit")
	}
}

func TestCommitRefusesRepointedHEAD(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "c1c", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitdir := strings.TrimSpace(string(mustOut(t, "git", "-C", w.Dir, "rev-parse", "--absolute-git-dir")))
	main := strings.TrimSpace(string(mustOut(t, "git", "-C", repo, "symbolic-ref", "HEAD")))
	if err := os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: "+main+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("capture"); !errors.Is(err, ErrTampered) {
		t.Fatalf("a repointed HEAD must be refused, got %v", err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(cleanGitEnv(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// H1: a run that points main at its own commit is failed and main restored; a
// legitimate advance of main by someone else during the run is left alone.
func TestCommitRestoresRefMovedIntoRunHistory(t *testing.T) {
	repo := initRepo(t)
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	was := gitIn(t, repo, "rev-parse", main)
	w, err := Create(repo, "h1", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, w.Dir, "add", "-A")
	gitIn(t, w.Dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "agent")
	gitIn(t, repo, "update-ref", "refs/heads/"+main, gitIn(t, w.Dir, "rev-parse", "HEAD"))
	_, err = w.Commit("capture")
	if !errors.Is(err, ErrRefsMoved) || !strings.Contains(err.Error(), "refs/heads/"+main) {
		t.Fatalf("want ErrRefsMoved naming %s, got %v", main, err)
	}
	if got := gitIn(t, repo, "rev-parse", main); got != was {
		t.Errorf("%s not restored: %s != %s", main, got, was)
	}
}

func TestCommitLeavesALaneLandingOnMainAlone(t *testing.T) {
	repo := initRepo(t)
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	gitIn(t, repo, "branch", "other-lane")
	w, err := Create(repo, "h1b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	// Another lane's commit lands on main: main ff's to a commit that the lane
	// branch (an existing ref at creation time) already contains.
	lane := filepath.Join(t.TempDir(), "lane")
	gitIn(t, repo, "worktree", "add", "-q", lane, "other-lane")
	if err := os.WriteFile(filepath.Join(lane, "o.txt"), []byte("o\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, lane, "add", "-A")
	gitIn(t, lane, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "lane work")
	gitIn(t, repo, "update-ref", "refs/heads/"+main, gitIn(t, repo, "rev-parse", "other-lane"))
	landed := gitIn(t, repo, "rev-parse", main)
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("capture"); err != nil {
		t.Fatalf("a lane landing on main must not fail the run: %v", err)
	}
	if got := gitIn(t, repo, "rev-parse", main); got != landed {
		t.Errorf("legitimate landing was undone")
	}
}

// S4: pointing main at a commit built with commit-tree (not in HEAD's history,
// contained in no other ref) was "not ours to undo" and passed silently; a
// deleted ref and refs/replace, refs/stash were never watched. These now fail
// the run needing review and are NOT restored (an owner landing must never be
// clobbered).
func TestCheckRefsFlagsAMovedDeletedOrUnwatchedRefWithoutRestoring(t *testing.T) {
	repo := initRepo(t)
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	gitIn(t, repo, "tag", "keep-me")
	w, err := Create(repo, "s4", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree := gitIn(t, repo, "rev-parse", main+"^{tree}")
	evil := gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-p", gitIn(t, repo, "rev-parse", main), "-m", "evil")
	gitIn(t, repo, "update-ref", "refs/heads/"+main, evil)
	gitIn(t, repo, "tag", "-d", "keep-me")
	gitIn(t, repo, "update-ref", "refs/replace/"+evil, gitIn(t, repo, "rev-parse", main+"~0"))
	_, err = w.Commit("capture")
	if !errors.Is(err, ErrRefsMoved) {
		t.Fatalf("want ErrRefsMoved, got %v", err)
	}
	for _, want := range []string{"refs/heads/" + main, "refs/tags/keep-me", "refs/replace/"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must name %s: %v", want, err)
		}
	}
	if got := gitIn(t, repo, "rev-parse", main); got != evil {
		t.Errorf("an unexplained move must be reported, never silently overwritten (%s != %s)", got, evil)
	}
}

// Lane Tip: the commit Commandem itself created is the authority, not whatever
// the ref says later.
func TestCommitRecordsTheCaptureTipAndIgnoresALaterRefMove(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "tip", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	made := gitIn(t, repo, "rev-parse", "refs/heads/"+w.Branch)
	gitIn(t, repo, "update-ref", "refs/heads/"+w.Branch, w.Base())
	if got, ok := RecordedTip(w.Branch); !ok || got != made {
		t.Fatalf("recorded tip = %q (%v), want the capture commit %s", got, ok, made)
	}
}

// S1 (second audit): the run may write `ref: refs/heads/<main>` into its OWN
// branch ref. HEAD and commondir stay byte-identical, so Verify passed, and a
// plain `git commit` then followed the symref and advanced main.
func TestCommitDoesNotFollowASymbolicRunBranchOntoMain(t *testing.T) {
	repo := initRepo(t)
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	was := gitIn(t, repo, "rev-parse", main)
	w, err := Create(repo, "s1", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("agent work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	common := gitIn(t, w.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	own := filepath.Join(common, "refs", "heads", filepath.FromSlash(w.Branch))
	if err := os.WriteFile(own, []byte("ref: refs/heads/"+main+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = w.Commit("capture")
	if got := gitIn(t, repo, "rev-parse", main); got != was {
		t.Fatalf("the capture commit advanced %s through a symbolic run branch: %s -> %s", main, was, got)
	}
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("a symbolic run branch must be refused with ErrTampered, got %v", err)
	}
}

// S2: C1 was closed for Commit/Diff/Stat only; every other git on the run tree
// (status before the gate, checkout of pristine tests, a workbench land) ran
// plain git and executed the planted fsmonitor mid-run.
func TestSafegitRefusesATamperedTreeAndRunsNothing(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "s2", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	fsmon, hook := plantEscape(t, w)

	// Control: plain git (what the call sites used) DOES execute the fsmonitor.
	_ = exec.Command("git", "-C", w.Dir, "status", "--porcelain").Run()
	if _, err := os.Stat(fsmon); err != nil {
		t.Fatalf("control invalid: plain `git status` on the tampered tree should have run the fsmonitor: %v", err)
	}
	_ = os.Remove(fsmon)

	err = safegit.Command(nil, w.Dir, "status", "--porcelain").Run()
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("safegit must refuse a recorded worktree whose plumbing drifted, got %v", err)
	}
	for name, p := range map[string]string{"fsmonitor": fsmon, "hook": hook} {
		if _, e := os.Stat(p); e == nil {
			t.Errorf("%s ran through safegit", name)
		}
	}
}

func TestSafegitStructuralCheckCoversAnUnrecordedWorktree(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "s2b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	fsmon, _ := plantEscape(t, w)
	safegit.Unregister(w.Dir) // e.g. a durable workbench lane Commandem never recorded
	if err := safegit.Command(nil, w.Dir, "status", "--porcelain").Run(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a non-standard commondir must be refused even without a record, got %v", err)
	}
	if _, e := os.Stat(fsmon); e == nil {
		t.Error("fsmonitor ran")
	}
}
