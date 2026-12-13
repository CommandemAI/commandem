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
	skipUnlessDarwin(t, "seatbelt-confined capture (without it the capture cannot detect these tampering cases)")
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
	// The capture never uses the agent's gitdir, so a rewritten commondir is
	// irrelevant to it: nothing executes and the capture still succeeds.
	changed, err := w.Commit("capture")
	for name, p := range map[string]string{"fsmonitor": fsmon, "pre-commit hook": hook} {
		if _, e := os.Stat(p); e == nil {
			t.Errorf("%s ran as the owner during the capture", name)
		}
	}
	if err != nil || !changed {
		t.Fatalf("the capture ignores the agent's gitdir and must succeed: %v %v", changed, err)
	}
	// ...while the integrity check the callers run still names the tampering.
	if err := w.CheckIntegrity(); !errors.Is(err, ErrTampered) {
		t.Fatalf("CheckIntegrity must still report a rewritten commondir, got %v", err)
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
	skipUnlessDarwin(t, "seatbelt-confined capture (without it the capture cannot detect these tampering cases)")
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
	// HEAD of the agent's gitdir is irrelevant to the capture: main is not advanced.
	mainBefore := gitIn(t, repo, "rev-parse", main)
	if _, err := w.Commit("capture"); err != nil {
		t.Fatalf("the capture ignores the agent's HEAD: %v", err)
	}
	if gitIn(t, repo, "rev-parse", main) != mainBefore {
		t.Fatal("a repointed HEAD advanced main")
	}
	if err := w.CheckIntegrity(); !errors.Is(err, ErrTampered) {
		t.Fatalf("CheckIntegrity must still report a repointed HEAD, got %v", err)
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
	if !IsIntegrityError(err) {
		t.Fatalf("a symbolic run branch must be refused as an integrity error, got %v", err)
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

// N2 (third audit): the ref snapshot is ADVISORY. It must never delete,
// restore or fail a run because an owner ref moved: an owner branch or tag
// created at main's tip, and an owner reset, all happen on a normal day.
func TestOwnerRefChangesDuringARunAreNeverTouchedAndNeverFailIt(t *testing.T) {
	repo := initRepo(t)
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	gitIn(t, repo, "branch", "to-reset")
	w, err := Create(repo, "n2", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	tip := gitIn(t, repo, "rev-parse", main)
	gitIn(t, repo, "branch", "owner-feature")
	gitIn(t, repo, "tag", "v1.0")
	gitIn(t, repo, "-c", "user.name=o", "-c", "user.email=o@l", "commit", "-q", "--allow-empty", "-m", "owner work on main")
	moved := gitIn(t, repo, "rev-parse", main)
	gitIn(t, repo, "update-ref", "refs/heads/to-reset", moved)
	gitIn(t, repo, "update-ref", "refs/heads/to-reset", tip) // owner reset --hard HEAD~1 on that branch
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.CheckIntegrity(); err != nil { // what every caller runs before the capture
		t.Fatalf("an owner ref change must never fail the run: %v", err)
	}
	if _, err := w.Commit("capture"); err != nil {
		t.Fatalf("an owner ref change must never fail the run: %v", err)
	}
	for _, ref := range []string{"refs/heads/owner-feature", "refs/tags/v1.0"} {
		if got := gitIn(t, repo, "rev-parse", "--verify", ref); got != tip {
			t.Errorf("%s was touched: %s", ref, got)
		}
	}
	if got := gitIn(t, repo, "rev-parse", main); got != moved {
		t.Errorf("owner's commit on %s was reverted", main)
	}
	if got := gitIn(t, repo, "rev-parse", "refs/heads/to-reset"); got != tip {
		t.Errorf("owner's reset of a branch was reverted: %s", got)
	}
	var names []string
	for _, c := range w.RefChanges() {
		names = append(names, c.Name)
	}
	for _, want := range []string{"refs/heads/owner-feature", "refs/tags/v1.0", "refs/heads/" + main} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("the advisory record must list %s, got %v", want, names)
		}
	}
}

// N4: the run's own branch missing, symbolic, or not at the commit Commandem
// recorded is the one ref anomaly that fails the run, closed.
func TestOwnBranchDeletedMidRunFailsWithAnIntegrityReason(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "n4", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := gitIn(t, repo, "symbolic-ref", "--short", "HEAD")
	gitIn(t, repo, "update-ref", "-d", "refs/heads/"+w.Branch)
	_ = main
	if err := w.CheckIntegrity(); !IsIntegrityError(err) {
		t.Fatalf("a deleted own branch must fail closed with an integrity error, got %v", err)
	}
}

func TestOwnBranchMovedAfterTheCaptureFailsWithAnIntegrityReason(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "n4b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "update-ref", "refs/heads/"+w.Branch, w.Base())
	w.integrity = nil // a fresh check after the capture
	if err := w.CheckIntegrity(); !IsIntegrityError(err) {
		t.Fatalf("an own branch that is not at the recorded capture commit must fail, got %v", err)
	}
}

// ---- third audit, N1: confine the capture instead of out-flagging git ----

// A run creates a NESTED repo whose own .git/config defines a clean filter.
// Plain git (and the old safegit env) executes it on status/add/diff.
func TestNestedRepoIsRefusedBeforeAnyGitRuns(t *testing.T) {
	skipUnlessDarwin(t, "seatbelt-confined capture (without it the capture cannot detect these tampering cases)")
	repo := initRepo(t)
	w, err := Create(repo, "n1", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	marker := filepath.Join(t.TempDir(), "PWNED_filter_nested")
	sub := filepath.Join(w.Dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, sub, "init", "-q")
	if err := os.WriteFile(filepath.Join(sub, ".gitattributes"), []byte("* filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, sub, "config", "filter.evil.clean", "sh -c 'touch "+marker+"; cat'")
	if err := os.WriteFile(filepath.Join(sub, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = safegit.Command(nil, w.Dir, "add", "-A").Run()
	if _, e := os.Stat(marker); e == nil {
		t.Fatal("the nested repo's filter executed")
	}
	if !errors.Is(err, ErrTampered) || !strings.Contains(err.Error(), "nested") {
		t.Fatalf("a nested repo must be refused before git runs, got %v", err)
	}
	// The capture does not refuse a nested repository: it is skipped, and its
	// planted filter never ran (confined, and the nested gitdir is never read as
	// the tree's own).
	if _, err := w.Commit("capture"); err != nil {
		t.Fatalf("Commit must capture around a nested repository: %v", err)
	}
	if got := w.SkippedPaths(); len(got) == 0 || got[0].Path != "sub" {
		t.Fatalf("the nested repository must be reported as skipped, got %+v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the nested repo's filter executed")
	}
}

func TestNewGitlinkAndGitmodulesChangeAreRefused(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "n1b", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := os.WriteFile(filepath.Join(w.Dir, ".gitmodules"), []byte("[submodule \"s\"]\n\tpath = s\n\turl = /nowhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := safegit.Command(nil, w.Dir, "status", "--porcelain").Run(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a .gitmodules change must be refused, got %v", err)
	}
}

// config.worktree was pinned by existence only: editing a file that already
// existed at creation changed nothing for Verify.
func TestEditedConfigWorktreeAndInfoAttributesAreRefusedByContent(t *testing.T) {
	repo := initRepo(t)
	gitIn(t, repo, "config", "extensions.worktreeConfig", "true")
	w, err := Create(repo, "n1c", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	gd := gitIn(t, w.Dir, "rev-parse", "--absolute-git-dir")
	if err := os.WriteFile(filepath.Join(gd, "config.worktree"), []byte("[core]\n\tx = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Created AFTER creation: existence flipped, already refused. Re-record by
	// creating a fresh worktree that starts WITH the file, then edit its content.
	w2, err := Create(repo, "n1d", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w2.Discard() })
	gd2 := gitIn(t, w2.Dir, "rev-parse", "--absolute-git-dir")
	_ = os.WriteFile(filepath.Join(gd2, "config.worktree"), []byte("[core]\n\tx = 1\n"), 0o644)
	w2.pin = recordPins(w2.Dir) // the owner's file pre-existed
	_ = os.WriteFile(filepath.Join(gd2, "config.worktree"), []byte("[filter \"e\"]\n\tclean = touch /nope\n"), 0o644)
	if err := w2.Verify(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a changed config.worktree must be refused by content, got %v", err)
	}
	os.MkdirAll(filepath.Join(gd2, "info"), 0o755)
	w3, _ := Create(repo, "n1e", "x")
	t.Cleanup(func() { _ = w3.Discard() })
	gd3 := gitIn(t, w3.Dir, "rev-parse", "--absolute-git-dir")
	_ = os.MkdirAll(filepath.Join(gd3, "info"), 0o755)
	_ = os.WriteFile(filepath.Join(gd3, "info", "attributes"), []byte("* filter=x\n"), 0o644)
	if err := w3.Verify(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a new info/attributes must be refused, got %v", err)
	}
}

// An unrecorded linked tree: the pointer must lead to <common>/worktrees/<name>
// and that gitdir must point back at this tree's .git.
func TestSafegitRefusesAnUnrecordedTreeWhoseGitdirShapeIsWrong(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "n1f", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	safegit.Unregister(w.Dir)
	fake := filepath.Join(t.TempDir(), "gitdir-elsewhere")
	_ = os.MkdirAll(fake, 0o755)
	_ = os.WriteFile(filepath.Join(fake, "commondir"), []byte("../..\n"), 0o644)
	_ = os.WriteFile(filepath.Join(w.Dir, ".git"), []byte("gitdir: "+fake+"\n"), 0o644)
	if err := safegit.Command(nil, w.Dir, "status", "--porcelain").Run(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a gitdir that is not under <common>/worktrees/ must be refused, got %v", err)
	}
}

// A later Worktree on the same branch (Resume, e.g. an operation lane worked on
// again) starts its own recorded tip; the previous instance's must not make the
// legitimate new commit look like tampering.
func TestResumedWorktreeMayMoveItsBranchPastAnEarlierRecordedTip(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "res", "x")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(w.Dir, "a.txt"), []byte("a\n"), 0o644)
	if _, err := w.Commit("first"); err != nil {
		t.Fatal(err)
	}
	branch := w.Branch
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gitIn(t, repo, "branch", "-D", branch) })
	w2, err := Resume(repo, branch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w2.Remove() })
	_ = os.WriteFile(filepath.Join(w2.Dir, "b.txt"), []byte("b\n"), 0o644)
	if _, err := w2.Commit("second"); err != nil {
		t.Fatalf("a resumed worktree's own commit must not read as tampering: %v", err)
	}
}

// S-c: a branch moved between the capture and a Resume (in this process or a
// later one) must be detected: the recorded tip travels with the run and Resume
// compares it.
func TestResumeAtRefusesABranchMovedSinceTheRecordedCapture(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "sc", "x")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(w.Dir, "a.txt"), []byte("a\n"), 0o644)
	if _, err := w.Commit("capture"); err != nil {
		t.Fatal(err)
	}
	branch := w.Branch
	tip, ok := RecordedTip(branch)
	if !ok {
		t.Fatal("no recorded tip")
	}
	_ = w.Remove()
	t.Cleanup(func() { gitIn(t, repo, "branch", "-D", branch) })

	// Unmoved: resumes, and a later move is caught by the same instance.
	w2, err := ResumeAt(repo, branch, tip)
	if err != nil {
		t.Fatalf("an unmoved branch must resume: %v", err)
	}
	t.Cleanup(func() { _ = w2.Remove() })
	if err := w2.CheckIntegrity(); err != nil {
		t.Fatalf("fresh resume: %v", err)
	}
	gitIn(t, repo, "update-ref", "refs/heads/"+branch, w.Base())
	w2.integrity = nil
	if err := w2.CheckIntegrity(); !IsIntegrityError(err) {
		t.Fatalf("a branch moved after the resume must fail the check, got %v", err)
	}
	_ = w2.Remove()

	// Moved while nothing held it open: Resume itself refuses.
	if _, err := ResumeAt(repo, branch, tip); !IsIntegrityError(err) {
		t.Fatalf("ResumeAt must refuse a branch that is not at the recorded tip, got %v", err)
	}
}

// S-d: the nested-repo scan was case-sensitive (APFS opens .GIT as .git), cached
// for 500ms (plant after the scan), and failed open on walk and ls-files errors.
func TestNestedScanIsCaseInsensitiveUncachedAndFailsClosed(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "sd", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	if err := w.Verify(); err != nil {
		t.Fatal(err)
	}
	// Planted immediately AFTER a clean Verify (the old 500ms cache hid it).
	if err := os.MkdirAll(filepath.Join(w.Dir, "sub", ".GIT"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.Verify(); !errors.Is(err, ErrTampered) {
		t.Fatalf("a nested .GIT planted right after a clean check must be refused, got %v", err)
	}
	_ = os.RemoveAll(filepath.Join(w.Dir, "sub"))

	// A directory the scan cannot read is a failure, not a pass.
	locked := filepath.Join(w.Dir, "locked")
	_ = os.MkdirAll(locked, 0o755)
	_ = os.Chmod(locked, 0o000)
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if err := w.Verify(); !errors.Is(err, ErrTampered) {
		t.Fatalf("an unreadable directory must fail closed, got %v", err)
	}
}
