package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPostCommitMenubarWorkerSurvivesHarnessAndRetriesPending(t *testing.T) {
	hook, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	worker, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "menubar-build-worker.sh"))
	if err != nil {
		t.Fatal(err)
	}
	h := string(hook)
	w := string(worker)
	for _, contract := range []string{
		`pending_retry=1`,
		`sha="$pending_sha"`,
		`launchctl submit -l "$label"`,
		`cp "$root/scripts/git-hooks/menubar-build-worker.sh" "$worker"`,
		`"$HOME" "$label"`,
	} {
		if !strings.Contains(h, contract) {
			t.Fatalf("post-commit hook lost durable worker contract %q", contract)
		}
	}
	for _, contract := range []string{
		`echo "$$" > "$lockdir/pid"`,
		`git -C "$buildtree" checkout --detach -q "$sha"`,
		`echo "$sha" > "$pending"`,
		`[ "$#" -eq 10 ]`,
		`launchctl remove "$label"`,
	} {
		if !strings.Contains(w, contract) {
			t.Fatalf("menubar worker lost recovery contract %q", contract)
		}
	}
	if strings.Contains(w, "rebuilt + installed") {
		t.Fatal("menubar worker must not duplicate build.sh's successful-install notification")
	}
}

func TestParseHookBuildFailure(t *testing.T) {
	data := "sha=c823d83d65ab\nat=2026-09-27T07:31:00Z\nreason=build.sh failed (exit 1)\nlog=/x/menubar-build.log\n---\nerror: input file was modified\nsha=NOT-THIS\n"
	f := parseHookBuildFailure(data)
	if f.SHA != "c823d83d65ab" || f.At != "2026-09-27T07:31:00Z" || f.Reason != "build.sh failed (exit 1)" || f.Log != "/x/menubar-build.log" {
		t.Fatalf("parsed %+v", f)
	}
}

func TestParseHookBuildFailureTolerant(t *testing.T) {
	f := parseHookBuildFailure("garbage\n\n=\nreason=x")
	if f.Reason != "x" || f.SHA != "" {
		t.Fatalf("parsed %+v", f)
	}
}

func TestSweepHookBuildFailuresOnePerMarker(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "menubar-build.failed")
	os.WriteFile(marker, []byte("sha=abc\nreason=r\n"), 0o644)
	projects := []registry.ProjectConfig{
		{Name: "Commandem", WorkingDir: "/a"},
		{Name: "Commandem-opus3", WorkingDir: "/b"},
		{Name: "Other", WorkingDir: "/c"},
	}
	got := sweepHookBuildFailuresWith(projects, func(wd string) string {
		if wd == "/c" {
			return ""
		}
		return marker // both workbenches share one repo
	})
	if len(got) != 1 || got[0].Project != "Commandem" || got[0].SHA != "abc" {
		t.Fatalf("got %+v", got)
	}
}

// An autopilot/orchestrate worktree commit is unreviewed output: the hook must
// not install from it (2026-10-09: a Codex autopilot commit installed
// ~/go/bin/commandem from its unreviewed branch). A workbench branch with the
// same Go change still installs, so the guard is branch-specific rather than a
// blanket skip. Runs the real hook in dry-run mode in a throwaway repo.
func TestPostCommitSkipsInstallOnUnreviewedAutopilotBranches(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	hook, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(dir string, env []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	for _, tc := range []struct {
		branch      string
		wantInstall bool
		skipReason  string
		detach      bool
	}{
		{"polaris/autopilot-Commandem-20261009-111433-759b", false, "unreviewed autopilot branch", false},
		{"polaris/orch-Commandem-2-20261008-222402-2-9235", false, "unreviewed autopilot branch", false},
		// Workbench commits no longer install (0e240f3c): an uncleared
		// workbench candidate reached the owner's app that way. They install
		// when they land on main (post-merge; TestPostMergeInstallsLandedRange).
		{"agent/claude-hookguard", false, "workbench branch", false},
		// The skip list became an allowlist (2026-10-13): cherry-picks into a
		// detached-HEAD test worktree installed an unlanded candidate because
		// no skip pattern matched. Anything that is not main skips.
		{"main", false, "detached HEAD", true},
		{"feature/spike", false, "is not main", false},
		{"main", true, "", false},
	} {
		name := tc.branch
		if tc.detach {
			name += "-detached"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			env := []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1",
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
				"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
			run(dir, env, "git", "init", "-q", "-b", tc.branch)
			// diff-tree lists nothing for a root commit, so the change under
			// test needs a parent.
			run(dir, env, "git", "commit", "-q", "--allow-empty", "-m", "base")
			if err := os.MkdirAll(filepath.Join(dir, "internal", "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			run(dir, env, "git", "add", "-A")
			if tc.detach {
				run(dir, env, "git", "checkout", "-q", "--detach")
			}
			run(dir, env, "git", "commit", "-q", "-m", "change")
			out := run(dir, append(env, "COMMANDEM_HOOK_DRYRUN=1"), "bash", hook)
			installs := strings.Contains(out, "would run: make install")
			if installs != tc.wantInstall {
				t.Fatalf("branch %s (detached=%v): install=%v, want %v\n%s", tc.branch, tc.detach, installs, tc.wantInstall, out)
			}
			if !tc.wantInstall && !strings.Contains(out, tc.skipReason) {
				t.Fatalf("branch %s: skip must explain itself\n%s", tc.branch, out)
			}
		})
	}
}

// TestPostCommitSkipsInstallOnLinkedWorktreeMain pins the topology half of
// the main-only allowlist: the branch NAME main is not enough, because when
// the primary checkout sits on another branch, main can be checked out in a
// linked worktree (Codex review of 5c3bf9a4). A commit there must not install.
func TestPostCommitSkipsInstallOnLinkedWorktreeMain(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	hook, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	primary := filepath.Join(base, "primary")
	linked := filepath.Join(base, "linked")
	env := []string{"HOME=" + base, "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	run := func(dir string, env []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	if err := os.MkdirAll(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	run(primary, env, "git", "init", "-q", "-b", "main")
	run(primary, env, "git", "commit", "-q", "--allow-empty", "-m", "base")
	run(primary, env, "git", "checkout", "-q", "-b", "side")
	run(primary, env, "git", "worktree", "add", "-q", linked, "main")
	if err := os.MkdirAll(filepath.Join(linked, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linked, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(linked, env, "git", "add", "-A")
	run(linked, env, "git", "commit", "-q", "-m", "change")
	out := run(linked, append(env, "COMMANDEM_HOOK_DRYRUN=1"), "bash", hook)
	if strings.Contains(out, "would run: make install") {
		t.Fatalf("main in a linked worktree must not install\n%s", out)
	}
	if !strings.Contains(out, "linked worktree") {
		t.Fatalf("skip must explain itself\n%s", out)
	}
}

// TestPostMergeInstallsLandedRange pins the other half of 0e240f3c: a
// workbench commit skips the install, and the ff-merge `commandem workbench
// land` performs on main fires post-merge, which runs the installer over the
// whole landed range (ORIG_HEAD..HEAD), not just the last commit.
func TestPostMergeInstallsLandedRange(t *testing.T) {
	hooks, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hookDir := filepath.Join(dir, "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-commit", "post-merge"} {
		b, err := os.ReadFile(filepath.Join(hooks, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hookDir, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(dir, "repo")
	env := []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid",
		"COMMANDEM_HOOK_DRYRUN=1"}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + hookDir}, args...)...)
		cmd.Dir = repo
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "-b", "main")
	run("commit", "-q", "--allow-empty", "-m", "base")
	run("checkout", "-q", "-b", "agent/x")
	// Two commits on the workbench: a Go change, then a docs-only change. The
	// land must still see the Go change (range, not just HEAD).
	if err := os.MkdirAll(filepath.Join(repo, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	if out := run("commit", "-q", "-m", "go change"); !strings.Contains(out, "workbench branch") {
		t.Fatalf("workbench commit should skip install with a reason:\n%s", out)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "docs change")
	run("checkout", "-q", "main")
	out := run("merge", "--ff-only", "agent/x")
	if !strings.Contains(out, "would run: make install") {
		t.Fatalf("landing a Go change onto main must install the landed range:\n%s", out)
	}
}

// nativeHoldFixture installs post-commit, post-merge, menubar-build-worker.sh
// and native-hold.sh into a fresh repo's real .git/hooks and returns its dir
// plus a run() helper scoped to it. Hermetic: minimal env, no PATH beyond
// /usr/bin:/bin, so `commandem post-commit`'s memory capture silently no-ops
// (command -v finds nothing) and no real build tooling is reachable.
func nativeHoldFixture(t *testing.T) (dir string, run func(name string, args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	hooksSrc, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	dir = filepath.Join(home, "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	hookDst := filepath.Join(dir, ".git", "hooks")
	env := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	run = func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	runRaw(t, dir, env, "git", "init", "-q", "-b", "main")
	runRaw(t, dir, env, "git", "commit", "-q", "--allow-empty", "-m", "base")
	if err := os.MkdirAll(hookDst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-commit", "post-merge", "menubar-build-worker.sh", "native-hold.sh"} {
		b, err := os.ReadFile(filepath.Join(hooksSrc, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hookDst, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir, run
}

func runRaw(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// TestNativeHoldBlocksSpawnPersistsPendingThenReleaseSpawnsDryRun pins the
// 2026-10-13 native-hold fix end to end: a board hold on the menubar/Swift
// build slot must survive an unrelated commit (post-commit records the
// requested sha in the pending file but refuses to spawn the worker), and
// releasing the hold is what lets the spawn happen -- observed here via
// COMMANDEM_HOOK_DRYRUN so no real build ever runs.
func TestNativeHoldBlocksSpawnPersistsPendingThenReleaseSpawnsDryRun(t *testing.T) {
	dir, run := nativeHoldFixture(t)
	hookstate := filepath.Join(dir, ".git", "commandem-hook")

	setOut := run("bash", filepath.Join(dir, ".git", "hooks", "native-hold.sh"), "set", "root25")
	if !strings.Contains(setOut, "set by root25") {
		t.Fatalf("native-hold set did not confirm: %s", setOut)
	}
	if _, err := os.Stat(filepath.Join(hookstate, "native-hold")); err != nil {
		t.Fatalf("hold file not written: %v", err)
	}

	// A REAL (non-dryrun) commit touching menubar/ while held: the request
	// must be durably queued, but nothing may spawn.
	if err := os.MkdirAll(filepath.Join(dir, "menubar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "menubar", "Fake.swift"), []byte("// x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "-A")
	commitOut := run("git", "commit", "-q", "-m", "swift change while held")
	if !strings.Contains(commitOut, "native hold by root25") || !strings.Contains(commitOut, "not spawning the build worker") {
		t.Fatalf("held commit did not report the hold:\n%s", commitOut)
	}
	pendingPath := filepath.Join(hookstate, "menubar-build.pending")
	pendingBytes, err := os.ReadFile(pendingPath)
	if err != nil || strings.TrimSpace(string(pendingBytes)) == "" {
		t.Fatalf("pending sha was not recorded while held: %v %q", err, pendingBytes)
	}
	if _, err := os.Stat(filepath.Join(hookstate, "menubar-build.lock")); err == nil {
		t.Fatal("a build worker was spawned while a native hold was in effect")
	}

	// Release under DRYRUN: the hold must clear and the pending build must
	// be reported as "would spawn" -- proving release is what unblocks it --
	// without a lock dir ever appearing (no real spawn, no real build).
	releaseCmd := exec.Command("bash", filepath.Join(dir, ".git", "hooks", "native-hold.sh"), "release")
	releaseCmd.Dir = dir
	releaseCmd.Env = append([]string{"COMMANDEM_HOOK_DRYRUN=1"},
		"HOME="+filepath.Dir(dir), "PATH=/usr/bin:/bin")
	releaseOut, err := releaseCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native-hold release: %v\n%s", err, releaseOut)
	}
	releaseStr := string(releaseOut)
	if !strings.Contains(releaseStr, "released") {
		t.Fatalf("release did not confirm clearing the hold:\n%s", releaseStr)
	}
	if !strings.Contains(releaseStr, "DRYRUN would spawn the build worker for pending") {
		t.Fatalf("release under DRYRUN must report the spawn it WOULD do:\n%s", releaseStr)
	}
	if _, err := os.Stat(filepath.Join(hookstate, "native-hold")); !os.IsNotExist(err) {
		t.Fatalf("hold file should be gone after release: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hookstate, "menubar-build.lock")); err == nil {
		t.Fatal("DRYRUN release must never actually spawn a worker (lock dir should not exist)")
	}
}

// TestNativeHoldStatusWarnsWhenStale pins the "never auto-release silently"
// guard: status must name a hold old enough to be suspicious, without
// touching the hold file itself.
func TestNativeHoldStatusWarnsWhenStale(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS native-build hold age uses BSD date -j -f")
	}
	dir, _ := nativeHoldFixture(t)
	hookstate := filepath.Join(dir, ".git", "commandem-hook")
	if err := os.MkdirAll(hookstate, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := "holder=root25\nsince=2020-01-01T00:00:00Z\n"
	if err := os.WriteFile(filepath.Join(hookstate, "native-hold"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}

	statusCmd := exec.Command("bash", filepath.Join(dir, ".git", "hooks", "native-hold.sh"), "status")
	statusCmd.Dir = dir
	statusCmd.Env = []string{"COMMANDEM_NATIVE_HOLD_WARN_HOURS=1", "HOME=" + filepath.Dir(dir), "PATH=/usr/bin:/bin"}
	out, _ := statusCmd.CombinedOutput() // the warning goes to stderr; exit code is 0 either way
	got := string(out)
	if !strings.Contains(got, "held by root25") {
		t.Fatalf("status did not name the holder:\n%s", got)
	}
	if !strings.Contains(got, "WARNING held for") || !strings.Contains(got, "will NOT auto-release") {
		t.Fatalf("status did not warn about a stale hold:\n%s", got)
	}
	// Never touched by a mere status read.
	if _, err := os.Stat(filepath.Join(hookstate, "native-hold")); err != nil {
		t.Fatalf("status must never clear the hold file: %v", err)
	}
}

// TestPostCommitCapturesMemoryOnWorkbenchBranch pins the shell-script half of
// the memory-capture fix: before this fix, the `agent/*` case in post-commit
// exited BEFORE the capture line, so a workbench commit never captured a
// memory lesson at all (not just skipped the install). A stub `commandem`
// on PATH records every invocation; a commit on an agent/* branch must still
// invoke `commandem post-commit` (the capture call), even though it also
// reports the install skip.
func TestPostCommitCapturesMemoryOnWorkbenchBranch(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	hook, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hookDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "post-commit"), mustRead(t, hook), 0o755); err != nil {
		t.Fatal(err)
	}

	// Stub `commandem` on PATH: records its args to a log file every time
	// it's invoked, so the test can observe the capture call fired.
	stubDir := t.TempDir()
	callLog := filepath.Join(dir, "calls.log")
	stub := "#!/bin/sh\necho \"$@\" >> " + callLog + "\n"
	if err := os.WriteFile(filepath.Join(stubDir, "commandem"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + dir, "PATH=" + stubDir + ":/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q", "-b", "agent/claude-memtest")
	run("commit", "-q", "--allow-empty", "-m", "base")
	out := run("commit", "-q", "--allow-empty", "-m", "a workbench commit")
	if !strings.Contains(out, "workbench branch") {
		t.Fatalf("install skip message missing:\n%s", out)
	}

	// The capture call is backgrounded (`&`); poll briefly for the stub's log.
	deadline := time.Now().Add(3 * time.Second)
	var calls string
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(callLog); err == nil {
			calls = string(b)
			if strings.Contains(calls, "post-commit") {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(calls, "post-commit") {
		t.Fatalf("commandem post-commit was never invoked on a workbench-branch commit (calls: %q)", calls)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
