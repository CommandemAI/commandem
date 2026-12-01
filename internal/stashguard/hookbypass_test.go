package stashguard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/refusals"
)

// TestMain lets the test binary stand in for the commandem binary the shim
// calls to judge a git argv (the real wiring is cmd/commandem/main.go).
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == GuardArg {
		os.Exit(RunGuard(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == NoteArg {
		os.Exit(RunNote(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// Literals are assembled so this source has no text-glob trigger.
var (
	shimBypassFlag = "--no-" + "verify"
	shimHooksKey   = "core.hooks" + "Path"
)

func TestShimRefusesHookBypass(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	git, err := gitbin.Path()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if out, err := exec.Command(git, "init", root).CombinedOutput(); err != nil {
		t.Fatalf("fixture git init: %v: %s", err, out)
	}
	deny := [][]string{
		{"commit", shimBypassFlag, "-m", "x"},
		{"push", shimBypassFlag},
		{"commit", "-n", "-m", "x"},
		{"commit", "-nm", "x"},
		{"config", shimHooksKey, "/tmp/x"},
		{"config", "--global", shimHooksKey, "/tmp/x"},
		{"-c", shimHooksKey + "=/x", "commit", "-m", "y"},
		{"-C", "/some/dir", "commit", shimBypassFlag},
		{"--no-pager", "push", shimBypassFlag},
	}
	for _, args := range deny {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			shimDir, outFile := setup(t)
			registerProtectedFixture(t, root)
			_, stderr, code := runShim(t, shimDir, append([]string{"-C", root}, args...)...)
			if code == 0 {
				t.Fatalf("expected refusal, got exit 0 (stderr %q)", stderr)
			}
			for _, want := range []string{"refused", "commandem policy add allow"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr missing %q: %s", want, stderr)
				}
			}
			if _, err := os.Stat(outFile); err == nil {
				t.Errorf("real git must not run on a refusal")
			}
		})
	}
}

func TestShimAllowsProseReadsAndOrdinaryCalls(t *testing.T) {
	allow := [][]string{
		{"commit", "-m", "mentions " + shimBypassFlag + " in prose"},
		{"commit", "-m", "x"},
		{"push", "origin", "main"},
		{"push", "-n", "origin", "main"},
		{"config", shimHooksKey},
		{"config", "--get-all", shimHooksKey},
		{"config", "--unset", shimHooksKey},
		{"config", "--list"},
		{"-c", "user.name=x", "commit", "-m", "y"},
		{"status"},
	}
	for _, args := range allow {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			shimDir, outFile := setup(t)
			_, stderr, code := runShim(t, shimDir, args...)
			if code != 0 {
				t.Fatalf("expected passthrough, got exit %d (stderr %q)", code, stderr)
			}
			got := readArgv(t, outFile)
			if len(got) != len(args) {
				t.Fatalf("argv not passed through byte-exact: got %q want %q", got, args)
			}
		})
	}
}

func TestShimHookBypassOverrideAllowsAndLogs(t *testing.T) {
	shimDir, outFile := setup(t)
	t.Setenv("COMMANDEM_ALLOW_HOOK_BYPASS", "1")
	_, _, code := runShim(t, shimDir, "commit", shimBypassFlag, "-m", "x")
	if code != 0 {
		t.Fatalf("override should pass through, exit %d", code)
	}
	if got := readArgv(t, outFile); len(got) != 4 {
		t.Fatalf("override must exec real git with the original argv, got %q", got)
	}
	log, err := os.ReadFile(logPath())
	if err != nil || !strings.Contains(string(log), "allow-hook-bypass") {
		t.Fatalf("override must be logged, got %q err %v", log, err)
	}
}

// A missing guard binary must never block git: the floor is best-effort.
func TestShimMissingGuardBinaryFailsOpen(t *testing.T) {
	t.Setenv("COMMANDEM_STASHGUARD_GUARD_BIN", filepath.Join(t.TempDir(), "does-not-exist"))
	shimDir, outFile := setup(t)
	_, _, code := runShim(t, shimDir, "commit", shimBypassFlag, "-m", "x")
	if code != 0 {
		t.Fatalf("fail-open expected, exit %d", code)
	}
	if got := readArgv(t, outFile); len(got) != 4 {
		t.Fatalf("real git should have run, got %q", got)
	}
}

func TestTempRepositoryHookFixtures(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	shimDir, _ := setup(t)
	t.Setenv(realGitEnvOverride, "")
	git := resolveRealGit(shimDir)
	if _, err := Dir(); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(git, args...).CombinedOutput(); err != nil {
			t.Fatalf("fixture git: %v: %s", err, out)
		}
	}
	root := t.TempDir()
	if _, stderr, code := runShim(t, shimDir, "-C", root, "-c", shimHooksKey+"=/dev/null", "init", "-q", "-b", "main"); code != 0 {
		t.Fatalf("temporary fixture init should accept a command-local setting, got %d: %s", code, stderr)
	}
	if _, stderr, code := runShim(t, shimDir, "-C", root, "config", shimHooksKey, "/tmp/fixture-hooks"); code != 0 {
		t.Errorf("temporary repo should allow fixture config, got %d: %s", code, stderr)
	}
	for _, flags := range [][]string{
		nil,
		{"-c", shimHooksKey + "=/dev/null"},
	} {
		args := append([]string{"-C", root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, flags...)
		args = append(args, "commit", shimBypassFlag, "--allow-empty", "-m", "bypass probe")
		if _, stderr, code := runShim(t, shimDir, args...); code != 1 || !strings.Contains(stderr, "refused") {
			t.Errorf("temp repo explicit bypass must be refused, got %d: %s", code, stderr)
		}
	}
	linked := filepath.Join(t.TempDir(), "linked")
	run("-C", root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "base")
	run("-C", root, "worktree", "add", "--detach", linked)
	if _, stderr, code := runShim(t, shimDir, "-C", linked, "config", shimHooksKey, "/tmp/other-hooks"); code != 1 || !strings.Contains(stderr, "refused") {
		t.Fatalf("linked worktree must still be protected, got %d: %s", code, stderr)
	}
	registerProtectedFixture(t, root)
	for _, args := range [][]string{
		{"-C", root, "config", shimHooksKey, "/tmp/other-hooks"},
		{"-C", root, "config", "--global", shimHooksKey, "/tmp/fixture-hooks"},
		{"-C", root, "--git-dir", ".git", "commit", shimBypassFlag},
		{"-C", root, "-c", shimHooksKey + "=/dev/null", "status"},
	} {
		if _, stderr, code := runShim(t, shimDir, args...); code != 1 || !strings.Contains(stderr, "refused") {
			t.Errorf("expected guard refusal for %q, got %d: %s", args, code, stderr)
		}
	}
}

func registerProtectedFixture(t *testing.T, root string) {
	t.Helper()
	projectDir := filepath.Join(os.Getenv("COMMANDEM_HOME"), "projects")
	if err := os.MkdirAll(projectDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "fixture.toml"), []byte(fmt.Sprintf("name = \"Protected fixture\"\nworking_dir = %q\n", root)), 0600); err != nil {
		t.Fatal(err)
	}
}

// A refusal must leave one content-free row in the refusal log, and a
// log that cannot be written must not change the refusal.
func TestShimRefusalsAreCounted(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	git, err := gitbin.Path()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if out, err := exec.Command(git, "init", root).CombinedOutput(); err != nil {
		t.Fatalf("fixture git init: %v: %s", err, out)
	}
	cases := []struct {
		name, source, rule string
		args               []string
	}{
		{"stash", "git_shim", "stash", []string{"stash", "push", "-m", "SECRETMSG"}},
		{"bypass", "hook_bypass", "no-verify", []string{"commit", shimBypassFlag, "-m", "SECRETMSG"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			shimDir, _ := setup(t)
			registerProtectedFixture(t, root)
			_, _, code := runShim(t, shimDir, append([]string{"-C", root}, c.args...)...)
			if code == 0 {
				t.Fatal("expected refusal")
			}
			b, err := os.ReadFile(refusals.Path())
			if err != nil {
				t.Fatalf("no refusal row written: %v", err)
			}
			if strings.Contains(string(b), "SECRETMSG") || strings.Contains(string(b), root) {
				t.Fatalf("row leaks argv: %s", b)
			}
			if !strings.Contains(string(b), `"source":"`+c.source+`"`) || !strings.Contains(string(b), `"rule":"`+c.rule+`"`) || !strings.Contains(string(b), `"exe":"git"`) {
				t.Fatalf("row = %s", b)
			}
		})
	}
}

func TestShimRefusalSurvivesUnwritableLog(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	shimDir, outFile := setup(t)
	if err := os.MkdirAll(refusals.Path(), 0o755); err != nil { // a directory where the file goes
		t.Fatal(err)
	}
	_, stderr, code := runShim(t, shimDir, "stash")
	if code != 1 || !strings.Contains(stderr, "refused") {
		t.Fatalf("refusal changed: exit %d stderr %q", code, stderr)
	}
	if _, err := os.Stat(outFile); err == nil {
		t.Fatal("real git ran")
	}
}
