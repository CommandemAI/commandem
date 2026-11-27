package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/writewindow"
)

const writeWindowProject = "lease-fixture"

func writeWindowStore(f takeLeaseFixture) writewindow.Store {
	return writewindow.New(filepath.Join(f.state, "write-windows"))
}

func installWriteWindowHook(t *testing.T, repo, name string, contents []byte) {
	t.Helper()
	hookDir := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, name), contents, 0755); err != nil {
		t.Fatal(err)
	}
}

func writeWindowHookEnv(t *testing.T, f takeLeaseFixture) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Symlink(binPath, filepath.Join(dir, "commandem")); err != nil {
		t.Fatal(err)
	}
	return []string{
		"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"COMMANDEM_SUPPORT_DIR=" + f.state,
	}
}

func runWriteWindowGit(t *testing.T, f takeLeaseFixture, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	all := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(t.Context(), "git", all...)
	cmd.Env = append(baseEnv(f.cli.home), env...)
	data, err := cmd.CombinedOutput()
	return string(data), err
}

func writeWindowCommit(t *testing.T, wt string) string {
	t.Helper()
	writeF(t, filepath.Join(wt, "window-proof.txt"), "workbench edit\n")
	gitIn(t, wt, "add", "window-proof.txt")
	gitIn(t, wt, "commit", "-m", "window proof")
	return keepGit(t, wt, "rev-parse", "HEAD")
}

func TestWriteWindowRawGitPushHonorsActiveAndExpiredHold(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	hook, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	installWriteWindowHook(t, f.repo, "pre-push", hook)
	env := writeWindowHookEnv(t, f)
	store := writeWindowStore(f)
	if _, err := store.HoldWithOptions(writeWindowProject, "Swift build occupies the gate", writewindow.HoldOptions{HolderSession: "write-holder-fixture"}); err != nil {
		t.Fatal(err)
	}
	remote := t.TempDir()
	gitIn(t, remote, "init", "--bare")
	out, err := runWriteWindowGit(t, f, wt, env, "push", remote, "HEAD:refs/heads/guarded")
	if err == nil || !strings.Contains(out, "Swift build occupies the gate") || !strings.Contains(out, "write-holder-fixture") {
		t.Fatalf("actual held push = %v: %s", err, out)
	}
	if refs, err := runWriteWindowGit(t, f, remote, env, "for-each-ref", "--format=%(refname)"); err != nil || strings.TrimSpace(refs) != "" {
		t.Fatalf("held push changed remote refs: %v %s", err, refs)
	}
	if _, err := store.Release(writeWindowProject, "Swift build finished"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(writeWindowProject, "allow writes"); err != nil {
		t.Fatal(err)
	}
	if out, err := runWriteWindowGit(t, f, wt, env, "push", remote, "HEAD:refs/heads/open"); err != nil {
		t.Fatalf("open write window should allow real push: %v %s", err, out)
	}
	if _, err := store.HoldWithOptions(writeWindowProject, "Short prior hold", writewindow.HoldOptions{TTL: time.Nanosecond}); err != nil {
		t.Fatal(err)
	}
	if out, err := runWriteWindowGit(t, f, wt, env, "push", remote, "HEAD:refs/heads/guarded"); err != nil || !strings.Contains(out, "expired") {
		t.Fatalf("expired hold should explain and allow real push: %v %s", err, out)
	}
	if refs, err := runWriteWindowGit(t, f, remote, env, "for-each-ref", "--format=%(refname)"); err != nil ||
		strings.TrimSpace(refs) != "refs/heads/guarded\nrefs/heads/open" {
		t.Fatalf("allowed push did not update expected ref: %v %s", err, refs)
	}
	lease, err := store.Read(writeWindowProject)
	if err != nil || lease.State != writewindow.Held || !lease.Expired {
		t.Fatalf("preflight rewrote an expired hold: %+v %v", lease, err)
	}
}

func TestWriteWindowRawGitPushAllowsUnrelatedRepo(t *testing.T) {
	f, _ := newWorkbenchListFixture(t)
	if _, err := writeWindowStore(f).Hold(writeWindowProject, "another project is held"); err != nil {
		t.Fatal(err)
	}
	repo, remote := t.TempDir(), t.TempDir()
	gitIn(t, repo, "init")
	gitIn(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "seed")
	gitIn(t, remote, "init", "--bare")
	hook, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	installWriteWindowHook(t, repo, "pre-push", hook)
	env := writeWindowHookEnv(t, f)
	if out, err := runWriteWindowGit(t, f, repo, env, "push", remote, "HEAD:refs/heads/open"); err != nil {
		t.Fatalf("unregistered manifest-free repository was blocked: %v %s", err, out)
	}
}

func TestWriteWindowLandRefusesBeforeMovingRefs(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	base := keepGit(t, f.repo, "rev-parse", "HEAD")
	head := writeWindowCommit(t, wt)
	store := writeWindowStore(f)
	if _, err := store.HoldWithOptions(writeWindowProject, "review is still running", writewindow.HoldOptions{HolderSession: "review-holder-fixture"}); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", writeWindowProject)
	if code == 0 || !strings.Contains(stderr, "review is still running") || !strings.Contains(stderr, "review-holder-fixture") {
		t.Errorf("held land %d: %s%s", code, out, stderr)
	}
	if keepGit(t, f.repo, "rev-parse", "HEAD") != base || keepGit(t, wt, "rev-parse", "HEAD") != head {
		t.Fatal("held land moved Git refs")
	}
	if _, err := store.Release(writeWindowProject, "review finished"); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", writeWindowProject); code != 0 || keepGit(t, f.repo, "rev-parse", "HEAD") != head {
		t.Fatalf("land after release %d: %s%s", code, out, stderr)
	}
}

func TestWriteWindowLandPushRechecksAfterLocalMerge(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	head := writeWindowCommit(t, wt)
	remote := t.TempDir()
	gitIn(t, remote, "init", "--bare")
	gitIn(t, f.repo, "remote", "add", "origin", remote)
	installWriteWindowHook(t, f.repo, "post-merge", []byte("#!/bin/sh\ncommandem window hold lease-fixture --reason 'hold started during local land'\n"))
	env := writeWindowHookEnv(t, f)
	out, stderr, code := f.run(t, "", env, "workbench", "land", "codex-1", writeWindowProject, "--push")
	if code == 0 || !strings.Contains(out, "landed 1 commit") ||
		!strings.Contains(stderr, "landed locally") || !strings.Contains(stderr, "hold started during local land") {
		t.Fatalf("post-land push preflight %d: %s%s", code, out, stderr)
	}
	if keepGit(t, f.repo, "rev-parse", "HEAD") != head {
		t.Fatal("late push hold should retain completed local land")
	}
	if refs, err := runWriteWindowGit(t, f, remote, env, "for-each-ref", "--format=%(refname)"); err != nil || strings.TrimSpace(refs) != "" {
		t.Fatalf("late hold must leave remote refs unchanged: %v %s", err, refs)
	}
}

func TestWriteWindowVerbUsesBaseLease(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	env := []string{"COMMANDEM_SESSION_ID=window-holder-fixture"}
	out, stderr, code := f.run(t, wt, env, "window", "hold", "--reason", "keep push tests isolated", "--ttl", "45m", "--json")
	if code != 0 {
		t.Fatalf("hold via workbench cwd %d: %s%s", code, out, stderr)
	}
	var result struct {
		Window writewindow.Lease `json:"window"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil ||
		result.Window.Project != writeWindowProject || result.Window.State != writewindow.Held ||
		result.Window.HolderSession != "window-holder-fixture" || result.Window.ExpiresAt.Sub(result.Window.HeldAt) != 45*time.Minute {
		t.Fatalf("wrong base hold lease: %+v %v", result, err)
	}
	if out, stderr, code := f.run(t, "", nil, "window", "open", writeWindowProject, "--reason", "another hold owns window"); code == 0 || !strings.Contains(stderr, "keep push tests isolated") {
		t.Fatalf("active hold should prevent open: %d %s%s", code, out, stderr)
	}
	if out, stderr, code := f.run(t, "", nil, "window", "release", writeWindowProject, "--reason", "tests finished"); code != 0 {
		t.Fatalf("release %d: %s%s", code, out, stderr)
	}
	if out, stderr, code := f.run(t, "", nil, "window", "open", writeWindowProject, "--reason", "accept writes"); code != 0 {
		t.Fatalf("open %d: %s%s", code, out, stderr)
	}
	lease, err := writeWindowStore(f).Read(writeWindowProject)
	if err != nil || lease.State != writewindow.Open {
		t.Fatalf("base window not open: %+v %v", lease, err)
	}
}

func TestWriteWindowRawHookWithOldOrMissingCommandem(t *testing.T) {
	for _, version := range []string{"missing", "old"} {
		t.Run(version, func(t *testing.T) {
			f, _ := newWorkbenchListFixture(t)
			hook, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "pre-push"))
			if err != nil {
				t.Fatal(err)
			}
			installWriteWindowHook(t, f.repo, "pre-push", hook)
			bin := t.TempDir()
			for _, name := range []string{"bash", "git", "cat", "date", "mkdir", "ps", "tr", "sed", "grep", "awk", "head", "rm"} {
				tool, err := exec.LookPath(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(tool, filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			if version == "old" {
				stub := []byte("#!/bin/sh\nprintf 'unknown flag\\n' >&2\nexit 2\n")
				if err := os.WriteFile(filepath.Join(bin, "commandem"), stub, 0755); err != nil {
					t.Fatal(err)
				}
			}
			env := []string{"PATH=" + bin, "COMMANDEM_SUPPORT_DIR=" + f.state}
			remote := t.TempDir()
			gitIn(t, remote, "init", "--bare")
			if out, err := runWriteWindowGit(t, f, f.repo, env, "push", remote, "HEAD:refs/heads/compatible"); err != nil {
				t.Fatalf("legacy hook before any window state should pass: %v %s", err, out)
			}
			if _, err := writeWindowStore(f).Hold(writeWindowProject, "cannot be skipped by old hook reader"); err != nil {
				t.Fatal(err)
			}
			out, err := runWriteWindowGit(t, f, f.repo, env, "push", remote, "HEAD:refs/heads/guarded")
			if err == nil || !strings.Contains(out, "cannot check write window") {
				t.Fatalf("legacy binary skipped possible hold: %v %s", err, out)
			}
			if refs, err := runWriteWindowGit(t, f, remote, env, "for-each-ref", "--format=%(refname)"); err != nil || strings.TrimSpace(refs) != "refs/heads/compatible" {
				t.Fatalf("legacy push moved guarded ref: %v %s", err, refs)
			}
		})
	}
}

func TestWriteWindowShowAndCheck(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	_, err := writeWindowStore(f).HoldWithOptions(writeWindowProject, "isolated fixture", writewindow.HoldOptions{
		HolderSession: "holder-fixture", TTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := f.run(t, wt, nil, "window", "show", "--json")
	var view struct {
		Window writewindow.Lease `json:"window"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &view) != nil || view.Window.HolderSession != "holder-fixture" ||
		view.Window.State != writewindow.Held || view.Window.ExpiresAt.IsZero() || view.Window.Reason != "isolated fixture" {
		t.Fatalf("show exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	out, stderr, code = f.run(t, wt, nil, "window", "check")
	if code == 0 || out != "" || !strings.Contains(stderr, "holder-fixture") || !strings.Contains(stderr, "isolated fixture") {
		t.Fatalf("check exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if _, err := writeWindowStore(f).Release(writeWindowProject, "done"); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := f.run(t, wt, nil, "window", "check"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("released check exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestWriteWindowPrimaryCommitAndMergeHooks(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	// Start with Git's behavior when the hook is absent. The resulting
	// commit or merge must fail the assertion that a hold prevents it.
	for _, name := range []string{"pre-commit", "pre-merge-commit"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "primary-write-window.sh"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err == nil {
			installWriteWindowHook(t, f.repo, name, raw)
		}
	}
	_, err := writeWindowStore(f).HoldWithOptions(writeWindowProject, "primary mutation blocked", writewindow.HoldOptions{
		HolderSession: "holder-fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	env := writeWindowHookEnv(t, f)
	base := keepGit(t, f.repo, "rev-parse", "HEAD")
	out, err := runWriteWindowGit(t, f, f.repo, env, "commit", "--allow-empty", "-m", "held primary commit")
	if err == nil || !strings.Contains(out, "primary mutation blocked") {
		t.Errorf("primary commit was not held: %v %s", err, out)
	}
	out, err = runWriteWindowGit(t, f, wt, env, "commit", "--allow-empty", "-m", "linked fixture commit")
	if err != nil {
		t.Fatalf("linked commit was held: %v %s", err, out)
	}
	head := keepGit(t, wt, "rev-parse", "HEAD")
	out, err = runWriteWindowGit(t, f, f.repo, env, "merge", "--no-ff", "-m", "held merge", head)
	if err == nil || !strings.Contains(out, "primary mutation blocked") {
		t.Errorf("primary merge was not held: %v %s", err, out)
	}
	if got := keepGit(t, f.repo, "rev-parse", "HEAD"); got != base {
		t.Fatalf("primary HEAD moved during the hold: %s -> %s", base, got)
	}
	if _, err := writeWindowStore(f).Release(writeWindowProject, "done"); err != nil {
		t.Fatal(err)
	}
	out, err = runWriteWindowGit(t, f, f.repo, env, "commit", "--no-edit")
	if err != nil || keepGit(t, f.repo, "rev-parse", "HEAD") == base {
		t.Fatalf("could not finish pending merge after release: %v %s", err, out)
	}
}
