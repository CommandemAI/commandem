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
	"os/exec"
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
	// header comment). The true non-fast-forward merge case (a real 3-way
	// `git pull`-shaped merge, where MERGE_HEAD is still on disk the
	// instant post-merge fires) is covered separately by
	// TestPostMergeNonFastForwardMergeInstallsForLandedRange below.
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

// newDryRunMergeRepo builds a minimal scratch repo (no Makefile -- the
// DRYRUN path never shells out to `make`) with the REAL canonical
// post-commit and post-merge scripts installed into .git/hooks, a
// one-commit history on main, and nothing else. Callers diverge main and
// a feature branch themselves.
func newDryRunMergeRepo(t *testing.T, home, name string) (work string) {
	t.Helper()
	work = filepath.Join(home, "Code", name)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	writeF(t, filepath.Join(work, "README.md"), "base\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: init")

	hookDir := filepath.Join(work, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	postCommitSrc, err := os.ReadFile(postCommitHookSource(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "post-commit"), postCommitSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	postMergeSrc, err := os.ReadFile(postMergeHookSource(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "post-merge"), postMergeSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	return work
}

// TestPostMergeNonFastForwardMergeInstallsForLandedRange is the red-first
// reproduction + fix proof for the 2026-10-20 bug: a real non-fast-forward
// `git merge` on main (what a plain `git pull` produces once main has
// diverged -- the shape `commandem workbench land`'s --ff-only merge is
// NOT) still has MERGE_HEAD on disk the instant post-merge fires (verified
// empirically with a standalone probe: git removes it slightly later).
// post-merge delegates the merged range to post-commit, which used to read
// that lingering MERGE_HEAD as "a merge is still in progress" and skip the
// install entirely -- even though the merge commit, by construction of
// post-merge firing at all, already exists. Before the fix this test's
// DRYRUN assertion fails (it sees "merge in progress, skipping rebuild"
// instead of a go_changed=1 report); the fix in scripts/git-hooks/post-merge
// (COMMANDEM_HOOK_VIA_POST_MERGE=1) + scripts/git-hooks/post-commit (the
// guard honors that marker) makes it pass.
func TestPostMergeNonFastForwardMergeInstallsForLandedRange(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newDryRunMergeRepo(t, home, "nonffproj")

	mustHookGit(t, home, work, "checkout", "-q", "-b", "feature")
	if err := os.MkdirAll(filepath.Join(work, "cmd", "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(work, "cmd", "commandem", "foo.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat(cli): add foo")

	// Diverge main so the merge below cannot fast-forward -- it must
	// create a real merge commit (git picks the 3-way/"ort" strategy).
	mustHookGit(t, home, work, "checkout", "-q", "main")
	writeF(t, filepath.Join(work, "docs.md"), "unrelated main-side change\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "docs: unrelated main change")

	_, errb, code := hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1"}, "merge", "-q", "-m", "merge feature", "feature")
	if code != 0 {
		t.Fatalf("merge refused (exit %d): %s", code, errb)
	}
	if strings.Contains(errb, "in progress, skipping rebuild") {
		t.Fatalf("post-merge's delegated post-commit call still thinks a merge is in progress (the bug this test guards):\n%s", errb)
	}
	if !strings.Contains(errb, "go_changed=1") {
		t.Fatalf("post-merge did not see the cmd/ change from the merged range; want go_changed=1:\n%s", errb)
	}
	if !strings.Contains(errb, "would run: make install-native") {
		t.Fatalf("post-merge did not report it would install for the landed cmd/ change:\n%s", errb)
	}
}

// runPostCommitDirect invokes the installed .git/hooks/post-commit script
// directly (bypassing git commit/merge entirely) so the mid-operation guard
// at the top of the file can be exercised in isolation against a crafted
// .git state, independent of how hard real git merge timing is to pin down.
func runPostCommitDirect(t *testing.T, home, work string, extraEnv []string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(work, ".git", "hooks", "post-commit"))
	cmd.Dir = work
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
	}, extraEnv...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code = 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("direct post-commit invocation: %v", err)
	}
	return out.String(), errb.String(), code
}

// TestPostCommitMidOperationGuard pins the guard's four cases directly
// against a crafted .git state (a real `git merge`/`git rebase` rarely
// holds MERGE_HEAD or rebase-merge open long enough for a post-commit
// invocation to observe it -- the actual field bug was specifically
// post-merge's delegated call racing MERGE_HEAD's removal, reproduced
// above). This locks down the two things the fix must not break:
// mid-rebase always skips (regardless of the post-merge marker -- defense
// in depth, since post-merge is never the hook fired during a rebase
// replay), and a direct mid-merge post-commit call (no marker) still
// skips exactly as before the fix.
func TestPostCommitMidOperationGuard(t *testing.T) {
	cases := []struct {
		name       string
		craft      func(t *testing.T, gitDir string)
		viaMerge   bool
		wantSkip   bool
		wantPhrase string
	}{
		{
			name: "merge_head_no_marker_skips",
			craft: func(t *testing.T, gitDir string) {
				writeF(t, filepath.Join(gitDir, "MERGE_HEAD"), "deadbeef\n")
			},
			viaMerge:   false,
			wantSkip:   true,
			wantPhrase: "merge in progress, skipping rebuild",
		},
		{
			name: "merge_head_with_marker_does_not_skip",
			craft: func(t *testing.T, gitDir string) {
				writeF(t, filepath.Join(gitDir, "MERGE_HEAD"), "deadbeef\n")
			},
			viaMerge:   true,
			wantSkip:   false,
			wantPhrase: "post-commit DRYRUN:",
		},
		{
			name: "rebase_merge_no_marker_skips",
			craft: func(t *testing.T, gitDir string) {
				if err := os.MkdirAll(filepath.Join(gitDir, "rebase-merge"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			viaMerge:   false,
			wantSkip:   true,
			wantPhrase: "rebase in progress, skipping rebuild",
		},
		{
			name: "rebase_merge_with_marker_still_skips",
			craft: func(t *testing.T, gitDir string) {
				if err := os.MkdirAll(filepath.Join(gitDir, "rebase-merge"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			// Defense in depth: post-merge never actually fires mid-rebase,
			// but if the marker were ever set in that state, the rebase
			// guard must still hold.
			viaMerge:   true,
			wantSkip:   true,
			wantPhrase: "rebase in progress, skipping rebuild",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			work := newDryRunMergeRepo(t, home, "guardproj-"+tc.name)
			tc.craft(t, filepath.Join(work, ".git"))

			env := []string{"COMMANDEM_HOOK_DRYRUN=1"}
			if tc.viaMerge {
				env = append(env, "COMMANDEM_HOOK_VIA_POST_MERGE=1")
			}
			// Unlike a git-invoked hook (whose stdout git redirects to the
			// invoking command's stderr -- see the file header and
			// hookGit's callers), a DIRECT invocation's stdout is just our
			// own stdout.
			out, errb, code := runPostCommitDirect(t, home, work, env)
			if code != 0 {
				t.Fatalf("post-commit exited %d: %s", code, errb)
			}
			if !strings.Contains(out, tc.wantPhrase) {
				t.Fatalf("expected output to contain %q, got stdout:\n%s\nstderr:\n%s", tc.wantPhrase, out, errb)
			}
			skipped := strings.Contains(out, "skipping rebuild")
			if skipped != tc.wantSkip {
				t.Fatalf("wantSkip=%v but skipped=%v; stdout:\n%s", tc.wantSkip, skipped, out)
			}
		})
	}
}

// TestPostCommitDryRunSelectsCLIForEmbeddedWebBytes pins the CLI-install
// selection for files the Go binary EMBEDS but that are not Go sources.
// Trigger (2026-11-02): a unit that changed only web/dist/app.js selected no
// CLI install from post-commit or land (post-merge delegates here), so the
// running `commandem web` kept serving the old client. web/assets.go embeds
// web/dist, so those bytes are part of the binary. Opposed controls: web/src
// and web/gen (build inputs, never embedded), docs, and an App-only change
// must not select a CLI install.
func TestPostCommitDryRunSelectsCLIForEmbeddedWebBytes(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHooksReinstallRepo(t, home, "webdistproj", false)

	decide := func(path, body, msg string) string {
		t.Helper()
		full := filepath.Join(work, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		writeF(t, full, body)
		mustHookGit(t, home, work, "add", "-A")
		_, errb, code := hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1"}, "commit", "-q", "-m", msg)
		if code != 0 {
			t.Fatalf("dryrun commit refused (exit %d): %s", code, errb)
		}
		return errb
	}

	for _, c := range []struct {
		path, body string
		wantCLI    bool
	}{
		{"web/src/app.tsx", "src\n", false},
		{"web/gen/main.go", "package main\n", false},
		{"docs/note.md", "doc\n", false},
		{"menubar/Sources/X.swift", "// x\n", false},
		{"web/dist/app.js", "// built\n", true},
		{"web/dist/app.css.gz", "gz\n", true},
		{"web/assets.go", "package web\n", true},
	} {
		errb := decide(c.path, c.body, "chore: "+c.path)
		got := strings.Contains(errb, "go_changed=1") && strings.Contains(errb, "would run: make install-native")
		if got != c.wantCLI {
			t.Errorf("%s: CLI install selected=%v, want %v\n%s", c.path, got, c.wantCLI, errb)
		}
	}
}

// TestPostCommitNoInstallSkipsOnlyTheInstall: owner decision 2026-12-06.
// COMMANDEM_HOOK_NO_INSTALL=1 lets a batch lander skip the per-commit
// rebuild (one install per batch instead); a change that would install
// names the skip and runs nothing. Control: without the switch the same
// change still names its install.
func TestPostCommitNoInstallSkipsOnlyTheInstall(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHooksReinstallRepo(t, home, "noinstallproj", false)

	writeF(t, filepath.Join(work, "scripts", "git-hooks", "pre-push"), "#!/bin/sh\n# v2\nexit 0\n")
	mustHookGit(t, home, work, "add", "-A")
	_, errb, code := hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1", "COMMANDEM_HOOK_NO_INSTALL=1"}, "commit", "-q", "-m", "chore: bump pre-push")
	if code != 0 {
		t.Fatalf("commit refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "install skipped (COMMANDEM_HOOK_NO_INSTALL=1)") || strings.Contains(errb, "would run:") {
		t.Fatalf("no-install commit must name the skip and plan nothing:\n%s", errb)
	}

	writeF(t, filepath.Join(work, "scripts", "git-hooks", "pre-push"), "#!/bin/sh\n# v3\nexit 0\n")
	mustHookGit(t, home, work, "add", "-A")
	_, errb, code = hookGit(t, home, work, []string{"COMMANDEM_HOOK_DRYRUN=1"}, "commit", "-q", "-m", "chore: bump pre-push again")
	if code != 0 {
		t.Fatalf("control commit refused (exit %d): %s", code, errb)
	}
	if !strings.Contains(errb, "would run: make hooks") {
		t.Fatalf("control: without the switch the install must still be planned:\n%s", errb)
	}
}
