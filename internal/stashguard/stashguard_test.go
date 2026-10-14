package stashguard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGit writes a tiny shell "git" that records its own argv (one line per
// arg, argc first) to outFile, so a test can assert exact passthrough
// without depending on a real git install. It also answers
// `config --get alias.<name>` (any name) with $FAKE_GIT_ALIAS_VALUE when
// that env var is set, so a test can exercise the shim's repo-configured-
// alias lookup without a real .git/config -- and fails the lookup
// (exit 1, no output) otherwise, matching how real git behaves for an
// unconfigured alias.
func fakeGit(t *testing.T, outFile string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-git")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = config ] && [ \"$2\" = --get ]; then\n" +
		"  case \"$3\" in\n" +
		"    alias.*)\n" +
		"      if [ -n \"${FAKE_GIT_ALIAS_VALUE:-}\" ]; then printf '%s\\n' \"$FAKE_GIT_ALIAS_VALUE\"; exit 0; fi\n" +
		"      exit 1 ;;\n" +
		"  esac\n" +
		"  exit 1\n" +
		"fi\n" +
		"{ printf '%s\\n' \"$#\"; for a in \"$@\"; do printf '%s\\n' \"$a\"; done; } > " + shQuote(outFile) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// setup isolates COMMANDEM_HOME and points real-git resolution at a fake git
// that records its argv. Returns the shim dir and the file the fake git
// writes its argv to.
func setup(t *testing.T) (shimDir, outFile string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "")
	t.Setenv(OverrideEnv, "")
	outFile = filepath.Join(t.TempDir(), "argv.out")
	fg := fakeGit(t, outFile)
	t.Setenv(realGitEnvOverride, fg)
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir() error: %v", err)
	}
	if dir == "" {
		t.Fatal("Dir() returned empty; expected an active shim")
	}
	return dir, outFile
}

func runShim(t *testing.T, shimDir string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	shim := filepath.Join(shimDir, "git")
	cmd := exec.Command(shim, args...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("running shim: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func readArgv(t *testing.T, outFile string) []string {
	t.Helper()
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("fake git did not run (no argv captured): %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return nil
	}
	n := 0
	fmt.Sscanf(lines[0], "%d", &n)
	return lines[1 : 1+n]
}

func TestRefusesPlainStash(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "stash")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero")
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for a bare `git stash`; it must be refused")
	}
}

func TestRefusesStashPushPopApplyDrop(t *testing.T) {
	for _, action := range []string{"push", "pop", "apply", "drop", "branch", "clear", "save", "create", "store"} {
		t.Run(action, func(t *testing.T) {
			dir, outFile := setup(t)
			_, stderr, code := runShim(t, dir, "stash", action)
			if code == 0 {
				t.Fatalf("stash %s: exit code = 0, want nonzero", action)
			}
			if !strings.Contains(stderr, "refused") {
				t.Fatalf("stash %s: stderr = %q, want a refusal message", action, stderr)
			}
			if _, err := os.ReadFile(outFile); err == nil {
				t.Fatalf("stash %s: real git ran; it must be refused", action)
			}
		})
	}
}

func TestAllowsStashListAndShow(t *testing.T) {
	for _, action := range []string{"list", "show"} {
		t.Run(action, func(t *testing.T) {
			dir, outFile := setup(t)
			_, stderr, code := runShim(t, dir, "stash", action)
			if code != 0 {
				t.Fatalf("stash %s: exit code = %d, stderr = %q", action, code, stderr)
			}
			got := readArgv(t, outFile)
			want := []string{"stash", action}
			if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
				t.Fatalf("stash %s: real git argv = %v, want %v", action, got, want)
			}
		})
	}
}

func TestAllowsOrdinaryCommandsExactPassthrough(t *testing.T) {
	dir, outFile := setup(t)
	args := []string{"commit", "-m", "a message with spaces", `a "quoted" value`, "--amend"}
	_, stderr, code := runShim(t, dir, args...)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	got := readArgv(t, outFile)
	if len(got) != len(args) {
		t.Fatalf("argv length = %d, want %d (%v)", len(got), len(args), got)
	}
	for i, a := range args {
		if got[i] != a {
			t.Fatalf("argv[%d] = %q, want %q", i, got[i], a)
		}
	}
}

func TestOverrideAllowsAndLogs(t *testing.T) {
	dir, outFile := setup(t)
	shim := filepath.Join(dir, "git")
	cmd := exec.Command(shim, "stash", "pop")
	cmd.Env = append(os.Environ(), OverrideEnv+"=1")
	var errBuf strings.Builder
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("override run failed: %v (stderr=%s)", err, errBuf.String())
	}
	got := readArgv(t, outFile)
	want := []string{"stash", "pop"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("real git argv = %v, want %v", got, want)
	}
	log, err := os.ReadFile(logPath())
	if err != nil {
		t.Fatalf("override log missing: %v", err)
	}
	if !strings.Contains(string(log), "allow") || !strings.Contains(string(log), "stash pop") {
		t.Fatalf("override log = %q, want it to record the allowed stash pop", log)
	}
}

func TestNoRecursionBakedRealGitIsAbsoluteAndNotTheShim(t *testing.T) {
	dir, _ := setup(t)
	script, err := os.ReadFile(filepath.Join(dir, "git"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(script), filepath.Join(dir, "git")) {
		t.Fatalf("generated shim references its own path; recursion risk:\n%s", script)
	}
	// The baked real_git line must be an absolute path to something other
	// than the shim itself.
	for _, line := range strings.Split(string(script), "\n") {
		if strings.HasPrefix(line, "real_git=") {
			if !strings.Contains(line, "/") {
				t.Fatalf("real_git assignment does not look like an absolute path: %q", line)
			}
			return
		}
	}
	t.Fatal("generated script has no real_git assignment")
}

func TestDisabledByEnvProducesNoShim(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "1")
	outFile := filepath.Join(t.TempDir(), "argv.out")
	t.Setenv(realGitEnvOverride, fakeGit(t, outFile))
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir() error: %v", err)
	}
	if dir != "" {
		t.Fatalf("Dir() = %q, want empty when disabled", dir)
	}
	if DisclosureLine() != "" {
		t.Fatalf("DisclosureLine() = %q, want empty when disabled", DisclosureLine())
	}
}

func TestEnabledProducesDisclosureLine(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "")
	line := DisclosureLine()
	if line == "" {
		t.Fatal("DisclosureLine() empty while enabled")
	}
	if !strings.Contains(line, OverrideEnv) || !strings.Contains(line, DisableEnv) {
		t.Fatalf("DisclosureLine() = %q, want it to name both the override and the disable env vars", line)
	}
}

func TestPrependPATHPutsShimFirst(t *testing.T) {
	dir, _ := setup(t)
	env := PrependPATH([]string{"PATH=/usr/bin:/bin"})
	var got string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			got = strings.TrimPrefix(kv, "PATH=")
		}
	}
	parts := strings.Split(got, string(os.PathListSeparator))
	if len(parts) == 0 || parts[0] != dir {
		t.Fatalf("PATH = %q, want shim dir %q first", got, dir)
	}
	if !strings.Contains(got, "/usr/bin") {
		t.Fatalf("PATH = %q, lost the original entries", got)
	}
}

func TestPrependPATHIsNoOpWhenDisabled(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "1")
	in := []string{"PATH=/usr/bin:/bin", "FOO=bar"}
	out := PrependPATH(in)
	if len(out) != len(in) || out[0] != in[0] || out[1] != in[1] {
		t.Fatalf("PrependPATH mutated env while disabled: %v", out)
	}
}

func TestResolveRealGitNeverReturnsTheShimItself(t *testing.T) {
	// Simulate a contaminated PATH at generation time: the only "git" is
	// inside what would become the shim dir.
	dir := t.TempDir()
	impostor := filepath.Join(dir, "git")
	if err := os.WriteFile(impostor, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(realGitEnvOverride, impostor)
	if got := resolveRealGit(dir); got == impostor {
		t.Fatalf("resolveRealGit returned the shim's own candidate path %q", got)
	}
}

// --- Global-option grammar: the subcommand reached through -C/-c/
// --git-dir/etc. (coordinator follow-up: `git -C <dir> ...` is the
// DOMINANT form agents use, so argv[1]-only detection missed most real
// traffic). Each case below is one of the five forms named in that
// follow-up, plus the "list/show still passes through the same global
// flags" counter-case.

func TestGlobalOptionDashCDirStashPop(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-C", "/some/repo", "stash", "pop")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for `-C <dir> stash pop`; it must be refused")
	}
}

func TestGlobalOptionGitDirEqualsStash(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "--git-dir=/some/repo/.git", "stash")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for `--git-dir=x stash`; it must be refused")
	}
}

func TestGlobalOptionUnrelatedDashCDoesNotBreakDetection(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-c", "a=b", "stash", "push")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for `-c a=b stash push`; it must be refused")
	}
}

func TestGlobalOptionNoPagerStashApply(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "--no-pager", "stash", "apply")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for `--no-pager stash apply`; it must be refused")
	}
}

func TestGlobalOptionCommandLineAliasToStash(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-c", "alias.s=stash", "s", "pop")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for `-c alias.s=stash s pop`; it must be refused")
	}
}

// TestGlobalOptionListShowStillAllowedThroughGlobalFlags is the
// counter-case: the global-option scan must not turn into a blanket
// refusal of every stash invocation reached through -C -- list/show stay
// allowed exactly like a bare `git stash list` would.
func TestGlobalOptionListShowStillAllowedThroughGlobalFlags(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-C", "/some/repo", "stash", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	got := readArgv(t, outFile)
	want := []string{"-C", "/some/repo", "stash", "list"}
	if len(got) != len(want) {
		t.Fatalf("real git argv = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("real git argv = %v, want %v", got, want)
		}
	}
}

// TestGlobalOptionCommandLineAliasToStashListIsAllowed exercises the alias
// path's OWN action resolution: the alias body is bare "stash" (no
// action), so the real action comes from argv (the token after the
// alias's invoked name) -- here "list", which must still be allowed.
func TestGlobalOptionCommandLineAliasToStashListIsAllowed(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-c", "alias.s=stash", "s", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	got := readArgv(t, outFile)
	want := []string{"-c", "alias.s=stash", "s", "list"}
	if len(got) != len(want) {
		t.Fatalf("real git argv = %v, want %v", got, want)
	}
}

// TestRepoConfiguredAliasResolvesToStash exercises the OTHER alias path:
// no -c on the command line at all, just a subcommand name that a repo's
// (or global) git config defines as an alias for "stash". The shim must
// look it up via a read-only `git config --get` through the REAL git and
// refuse exactly like it would for the literal word "stash".
func TestRepoConfiguredAliasResolvesToStash(t *testing.T) {
	dir, outFile := setup(t)
	t.Setenv("FAKE_GIT_ALIAS_VALUE", "stash")
	_, stderr, code := runShim(t, dir, "s", "pop")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for a repo-aliased stash subcommand; it must be refused")
	}
}

// TestRepoConfiguredAliasToStashListIsAllowed mirrors the command-line
// alias list/show counter-case for the config-resolved path.
func TestRepoConfiguredAliasToStashListIsAllowed(t *testing.T) {
	dir, outFile := setup(t)
	t.Setenv("FAKE_GIT_ALIAS_VALUE", "stash")
	_, stderr, code := runShim(t, dir, "s", "list")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr)
	}
	got := readArgv(t, outFile)
	want := []string{"s", "list"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("real git argv = %v, want %v", got, want)
	}
}

// TestShellAliasAlwaysRefusedEvenForList documents the deliberate
// conservative behavior: a shell ("!"-prefixed) alias body mentioning
// "stash" is refused UNCONDITIONALLY, even one that would only ever run
// `stash list` -- reliably parsing an arbitrary shell snippet is out of
// scope, so the shim fails toward refusing.
func TestShellAliasAlwaysRefusedEvenForList(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "-c", "alias.s=!git stash list", "s")
	if code == 0 {
		t.Fatalf("exit code = 0, want nonzero (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "refused") {
		t.Fatalf("stderr = %q, want a refusal message", stderr)
	}
	if _, err := os.ReadFile(outFile); err == nil {
		t.Fatal("real git ran for a shell-alias stash invocation; it must be refused")
	}
}

// TestUnrecognizedGlobalFlagIsAnHonestGapNotAFalsePositive documents the
// disclosed scope limit: an option outside the recognized set makes the
// scanner give up rather than guess, so the call passes through
// unguarded. This is deliberately a pass-through test, not a refusal
// test -- it proves the scanner degrades to "ordinary command" instead of
// e.g. panicking or misparsing when it meets something it doesn't know.
func TestUnrecognizedGlobalFlagIsAnHonestGapNotAFalsePositive(t *testing.T) {
	dir, outFile := setup(t)
	_, stderr, code := runShim(t, dir, "--totally-unknown-flag", "stash", "pop")
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q, want passthrough (documented gap)", code, stderr)
	}
	got := readArgv(t, outFile)
	want := []string{"--totally-unknown-flag", "stash", "pop"}
	if len(got) != len(want) {
		t.Fatalf("real git argv = %v, want %v", got, want)
	}
}
