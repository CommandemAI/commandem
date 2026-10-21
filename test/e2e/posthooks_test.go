package e2e

// Installed hooks (post-commit/post-merge/pre-push) are COPIES: `make
// hooks` does `install -m 0755 scripts/git-hooks/<name> .git/hooks/<name>`.
// A landed edit to the canonical scripts, or to .pre-commit-config.yaml,
// used to take effect only after someone remembered a manual `make hooks`
// -- the same silent-stale-binary class the rest of post-commit exists to
// close for the Go/Swift artifacts, one level up (the HOOKS going stale
// instead of the app). This file proves the fix: post-commit detects a
// landed change under scripts/git-hooks/ (or .pre-commit-config.yaml) and
// re-runs `make hooks`, and post-merge inherits it for free because it
// delegates the WHOLE merged range to post-commit.
//
// Dependency-free by design, like prepush_test.go: a hermetic scratch
// repo + temp HOME, the REAL canonical hook scripts installed into
// .git/hooks, real `git commit`/`git merge`, no commandem binary
// required. Per CLAUDE.md's causal note (confirmed empirically below by
// the pre-push suite too): a hook's own stdout lands in the PARENT
// process's STDERR stream, never its stdout -- so assertions read errb,
// not out.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// postCommitHookSource resolves the tracked post-commit script, mirroring
// prePushHookSource above.
func postCommitHookSource(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("hook script not found: %v", err)
	}
	return p
}

func postMergeHookSource(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "post-merge"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("hook script not found: %v", err)
	}
	return p
}

// hooksReinstallFixtureMakefile mirrors the real `make hooks` target's
// install step for post-commit/post-merge/pre-push, minus the "existing
// unrelated pre-push" foreign-hook check (covered elsewhere, e.g.
// internal/health's roadmap-push-binding tests) -- this fixture is only
// about proving the TRIGGER wiring, not re-proving the install target
// itself.
const hooksReinstallFixtureMakefile = `hooks:
	@HOOKDIR="$$(git rev-parse --git-path hooks)"; \
	install -m 0755 scripts/git-hooks/post-commit "$$HOOKDIR/post-commit"; \
	install -m 0755 scripts/git-hooks/post-merge "$$HOOKDIR/post-merge"; \
	install -m 0755 scripts/git-hooks/pre-push "$$HOOKDIR/pre-push"
`

// newHooksReinstallRepo builds a scratch repo with a minimal Makefile
// (just the `hooks:` target real post-commit shells out to) and its own
// scripts/git-hooks/{post-commit,post-merge,pre-push}: post-commit is the
// REAL canonical script (the logic under test); post-merge is the real
// canonical script only when includePostMerge is set (the merge test
// needs it installed too; the plain direct-commit test does not);
// pre-push is a one-line placeholder whose content changing is what the
// test observes. The initial commit happens BEFORE any hook is installed
// into .git/hooks, so setup itself never triggers a reinstall.
func newHooksReinstallRepo(t *testing.T, home, name string, includePostMerge bool) (work string) {
	t.Helper()
	work = filepath.Join(home, "Code", name)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")

	writeF(t, filepath.Join(work, "Makefile"), hooksReinstallFixtureMakefile)

	postCommitSrc, err := os.ReadFile(postCommitHookSource(t))
	if err != nil {
		t.Fatal(err)
	}
	ghDir := filepath.Join(work, "scripts", "git-hooks")
	if err := os.MkdirAll(ghDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ghDir, "post-commit"), postCommitSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if includePostMerge {
		postMergeSrc, err := os.ReadFile(postMergeHookSource(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ghDir, "post-merge"), postMergeSrc, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(filepath.Join(ghDir, "post-merge"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ghDir, "pre-push"), []byte("#!/bin/sh\n# v1\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: init fixture")

	hookDir := filepath.Join(work, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "post-commit"), postCommitSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if includePostMerge {
		postMergeSrc, _ := os.ReadFile(postMergeHookSource(t))
		if err := os.WriteFile(filepath.Join(hookDir, "post-merge"), postMergeSrc, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return work
}

// TestPostCommitDryRunNamesHooksReinstall pins the DECISION half: a
// change under scripts/git-hooks/ (or .pre-commit-config.yaml) is named
// in COMMANDEM_HOOK_DRYRUN output, an unrelated change is not.
func TestPostCommitDryRunNamesHooksReinstall(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHooksReinstallRepo(t, home, "dryrunproj", false)

	// Positive: a scripts/git-hooks/ file changes.
	writeF(t, filepath.Join(work, "scripts", "git-hooks", "pre-push"), "#!/bin/sh\n# v2\nexit 0\n")
	mustHookGit(t, home, work, "add", "-A")
	_, errb, code := hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1"}, "commit", "-q", "-m", "chore: bump pre-push")
	if code != 0 {
		t.Fatalf("dryrun commit refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "hooks_changed=1") {
		t.Fatalf("dryrun output missing hooks_changed=1:\n%s", errb)
	}
	if !strings.Contains(errb, "would run: make hooks") {
		t.Fatalf("dryrun output missing 'would run: make hooks':\n%s", errb)
	}

	// Negative: an unrelated file changes.
	writeF(t, filepath.Join(work, "README.md"), "unrelated change\n")
	mustHookGit(t, home, work, "add", "-A")
	_, errb, code = hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1"}, "commit", "-q", "-m", "docs: unrelated")
	if code != 0 {
		t.Fatalf("dryrun commit refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "hooks_changed=0") {
		t.Fatalf("dryrun output should report hooks_changed=0 for an unrelated change:\n%s", errb)
	}
	if strings.Contains(errb, "would run: make hooks") {
		t.Fatalf("dryrun output named a hooks reinstall for an unrelated change:\n%s", errb)
	}
}

// TestPostCommitReinstallsHooksOnDirectMainCommit proves the REAL
// (non-dryrun) effect for a direct commit on main in the primary
// checkout: scripts/git-hooks/pre-push changing makes post-commit run
// `make hooks`, which overwrites the installed .git/hooks/pre-push with
// the new content.
func TestPostCommitReinstallsHooksOnDirectMainCommit(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHooksReinstallRepo(t, home, "directproj", false)

	installed := filepath.Join(work, ".git", "hooks", "pre-push")
	before, err := os.ReadFile(installed)
	if err == nil && strings.Contains(string(before), "v2") {
		t.Fatalf("installed pre-push already at v2 before the triggering commit")
	}

	writeF(t, filepath.Join(work, "scripts", "git-hooks", "pre-push"), "#!/bin/sh\n# v2\nexit 0\n")
	mustHookGit(t, home, work, "add", "-A")
	_, errb, code := hookGit(t, home, work, nil, "commit", "-q", "-m", "chore: bump pre-push to v2")
	if code != 0 {
		t.Fatalf("commit refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "make hooks") {
		t.Fatalf("post-commit did not report running make hooks:\n%s", errb)
	}

	after, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("installed pre-push unreadable: %v", err)
	}
	if !strings.Contains(string(after), "v2") {
		t.Fatalf("installed .git/hooks/pre-push was not reinstalled; got:\n%s", after)
	}
}

// TestPostMergeReinstallsHooksForLandedRange proves the merge-delegation
// half: a scripts/git-hooks/pre-push bump committed on a feature branch
// (where post-commit's own branch guard refuses to install/reinstall
// anything -- only main in the primary checkout does) still reinstalls
// once that commit LANDS on main via a merge, because post-merge hands
// the whole merged range (ORIG_HEAD..HEAD) to post-commit.
func TestPostMergeReinstallsHooksForLandedRange(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHooksReinstallRepo(t, home, "mergeproj", true)

	mustHookGit(t, home, work, "checkout", "-q", "-b", "feature")
	writeF(t, filepath.Join(work, "scripts", "git-hooks", "pre-push"), "#!/bin/sh\n# v2\nexit 0\n")
	mustHookGit(t, home, work, "add", "-A")
	// This commit runs on "feature", not main: post-commit's skip_install_reason
	// gate refuses before ever reaching the hooks-reinstall step.
	_, errb, code := hookGit(t, home, work, nil, "commit", "-q", "-m", "chore: bump pre-push to v2")
	if code != 0 {
		t.Fatalf("feature-branch commit refused (exit %d): %s", code, errb)
	}
	if strings.Contains(errb, "make hooks") {
		t.Fatalf("post-commit ran make hooks on a non-main branch:\n%s", errb)
	}
	installedBefore, _ := os.ReadFile(filepath.Join(work, ".git", "hooks", "pre-push"))
	if strings.Contains(string(installedBefore), "v2") {
		t.Fatalf("installed pre-push reinstalled from a feature-branch commit (should not have)")
	}

	// Fast-forward only, exactly how `commandem workbench land` merges a
	// landed branch into the primary checkout's main (see post-merge's own
	// header comment). A real 3-way merge commit sets MERGE_HEAD, which is
	// STILL on disk when post-merge fires (verified empirically) and would
	// trip post-commit's own top-of-file "merge in progress, skip" guard --
	// that is an existing, unrelated quirk of a real merge commit, not
	// something this change touches, so this test uses the fast-forward
	// path the codebase actually relies on.
	mustHookGit(t, home, work, "checkout", "-q", "main")
	_, errb, code = hookGit(t, home, work, nil, "merge", "-q", "--ff-only", "feature")
	if code != 0 {
		t.Fatalf("merge refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "make hooks") {
		t.Fatalf("post-merge (via post-commit) did not report running make hooks for the landed range:\n%s", errb)
	}

	installedAfter, err := os.ReadFile(filepath.Join(work, ".git", "hooks", "pre-push"))
	if err != nil {
		t.Fatalf("installed pre-push unreadable: %v", err)
	}
	if !strings.Contains(string(installedAfter), "v2") {
		t.Fatalf("installed .git/hooks/pre-push was not reinstalled after the merge; got:\n%s", installedAfter)
	}
}
