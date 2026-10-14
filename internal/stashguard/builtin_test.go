package stashguard

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// realGitPath finds the GENUINE git binary for the tests below, which
// deliberately exercise real git (not fakeGit) so a GIT_TRACE2_EVENT trace
// can count actual process starts -- the same technique
// cmd/commandem/workbench_lookup_test.go uses to measure git process
// counts. Deliberately goes through the package's OWN resolveRealGit
// rather than a bare exec.LookPath("git"): a dev machine that already runs
// commandem day to day may have ITS OWN stashguard shim dir prepended onto
// the ambient shell PATH (the owner protecting their own interactive git
// use, not just agent spawns), so a naive LookPath can resolve to a
// PRE-FIX copy of this very shim instead of genuine git -- which then
// makes a test of the fix silently measure stacked shims instead of one.
// resolveRealGit checks the fixed install locations first, exactly as the
// shim's own generation does. Skips cleanly when no real git can be found
// at all, rather than failing hard on an unusual environment.
func realGitPath(t *testing.T) string {
	t.Helper()
	p := resolveRealGit("")
	if p == "" {
		t.Skip("could not resolve a real git binary")
	}
	return p
}

// realGitRepo inits a minimal real git repo for the shim to operate
// against (a builtin like `status` needs an actual repository).
func realGitRepo(t *testing.T, gitPath string) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command(gitPath, "init", "-q", "-b", "main", dir)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture git init: %v\n%s", err, out)
	}
	return dir
}

// setupRealGit builds the shim against the REAL installed git (not
// fakeGit), returning the shim dir.
func setupRealGit(t *testing.T, gitPath string) string {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "")
	t.Setenv(OverrideEnv, "")
	t.Setenv(realGitEnvOverride, gitPath)
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir() error: %v", err)
	}
	if dir == "" {
		t.Fatal("Dir() returned empty; expected an active shim")
	}
	return dir
}

// countGitProcessStarts counts "start" events in a GIT_TRACE2_EVENT log --
// one per real git process the trace2 instrumentation saw launch. Mirrors
// cmd/commandem/workbench_lookup_test.go's lookupGitCalls.
func countGitProcessStarts(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ev struct {
			Event string `json:"event"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Event == "start" {
			n++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestBuiltinSubcommandSpawnsOneGitProcess is the RED/GREEN measurement for
// the doubled-git-process finding recorded in orchestration/plan.md
// (2026-10-14): pre-fix, EVERY non-stash call paid a `git config --get
// alias.<cmd>` subprocess before the real passthrough exec, even though
// git itself always prefers a builtin over a same-named alias (nothing to
// resolve). A recognized builtin ("status") must now reach the real git in
// exactly ONE process start; against the pre-fix shim this measures 2 (the
// alias lookup, then the passthrough).
func TestBuiltinSubcommandSpawnsOneGitProcess(t *testing.T) {
	gitPath := realGitPath(t)
	repo := realGitRepo(t, gitPath)
	dir := setupRealGit(t, gitPath)

	tracePath := filepath.Join(t.TempDir(), "git-trace.jsonl")
	shim := filepath.Join(dir, "git")
	cmd := exec.Command(shim, "status")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_TRACE2_EVENT="+tracePath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shim status failed: %v\n%s", err, out)
	}
	if got := countGitProcessStarts(t, tracePath); got != 1 {
		t.Fatalf("builtin 'status' launched %d real git process(es) through the shim, want 1 (the alias lookup must be skipped for a recognized builtin)", got)
	}
}

// TestAliasShadowingNonBuiltinIsStillRefused proves the builtin-skip fix is
// scoped correctly: it must never weaken the guard for a genuine user
// alias. "st = stash" (a name that is NOT a git builtin) must still
// resolve through the config lookup and be refused -- the task's own
// example of what must keep working.
func TestAliasShadowingNonBuiltinIsStillRefused(t *testing.T) {
	gitPath := realGitPath(t)
	repo := realGitRepo(t, gitPath)
	dir := setupRealGit(t, gitPath)

	aliasCmd := exec.Command(gitPath, "config", "alias.st", "stash")
	aliasCmd.Dir = repo
	aliasCmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := aliasCmd.CombinedOutput(); err != nil {
		t.Fatalf("configuring alias.st: %v\n%s", err, out)
	}

	shim := filepath.Join(dir, "git")
	cmd := exec.Command(shim, "st", "pop")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("aliased stash call (st = stash) exited 0, want refusal: %s", out)
	}
	if !strings.Contains(string(out), "refused") {
		t.Fatalf("output = %q, want a refusal message", out)
	}
}

// TestGitBuiltinsAreRealBuiltins guards the safety-critical direction: our
// static gitBuiltinSubcommands list must be a SUBSET of what the installed
// git actually reports as a builtin (git --list-cmds=builtins). An entry
// here that is NOT really a builtin would wrongly skip the alias lookup
// for a name that could legitimately be a user alias -- the dangerous
// direction. Missing an entry only costs one harmless extra lookup
// (today's behavior for everything), so this test does not require the
// reverse (every real builtin present in our list).
func TestGitBuiltinsAreRealBuiltins(t *testing.T) {
	gitPath := realGitPath(t)
	out, err := exec.Command(gitPath, "--list-cmds=builtins").Output()
	if err != nil {
		t.Skipf("installed git does not support --list-cmds=builtins: %v", err)
	}
	real := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			real[line] = true
		}
	}
	if len(real) == 0 {
		t.Skip("installed git reported no builtins; cannot validate")
	}
	for _, name := range gitBuiltinSubcommands {
		if !real[name] {
			t.Errorf("gitBuiltinSubcommands contains %q, which the installed git (%s) does not report as a builtin -- this could wrongly skip a real alias check", name, gitPath)
		}
	}
}
