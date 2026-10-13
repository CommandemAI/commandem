package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	}{
		{"polaris/autopilot-Commandem-20261009-111433-759b", false, "unreviewed autopilot branch"},
		{"polaris/orch-Commandem-2-20261008-222402-2-9235", false, "unreviewed autopilot branch"},
		// Workbench commits no longer install (0e240f3c): an uncleared
		// workbench candidate reached the owner's app that way. They install
		// when they land on main (post-merge; TestPostMergeInstallsLandedRange).
		{"agent/claude-hookguard", false, "workbench branch"},
		{"main", true, ""},
	} {
		t.Run(tc.branch, func(t *testing.T) {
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
			run(dir, env, "git", "commit", "-q", "-m", "change")
			out := run(dir, append(env, "COMMANDEM_HOOK_DRYRUN=1"), "bash", hook)
			installs := strings.Contains(out, "would run: make install")
			if installs != tc.wantInstall {
				t.Fatalf("branch %s: install=%v, want %v\n%s", tc.branch, installs, tc.wantInstall, out)
			}
			if !tc.wantInstall && !strings.Contains(out, tc.skipReason) {
				t.Fatalf("branch %s: skip must explain itself\n%s", tc.branch, out)
			}
		})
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
