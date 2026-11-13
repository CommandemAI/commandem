package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// sandboxCfg extracts, from the REAL argv Commandem builds for an unattended
// codex workspace-write turn in dir, every sandbox_workspace_write.* override,
// as `-c k=v` pairs ready for `codex sandbox`.
func sandboxCfg(t *testing.T, dir string, withExclusions bool) []string {
	t.Helper()
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	cmd := (codexAgent{}).Command(t.Context(), dir, "", "x", "", "acceptEdits", "")
	var out []string
	for i := 0; i+1 < len(cmd.Args); i++ {
		if cmd.Args[i] != "-c" || !strings.HasPrefix(cmd.Args[i+1], "sandbox_workspace_write.") {
			continue
		}
		if !withExclusions && strings.Contains(cmd.Args[i+1], ".exclude_") {
			continue
		}
		out = append(out, "-c", cmd.Args[i+1])
	}
	return out
}

// codexSandboxWrites runs `sh -c script` under `codex sandbox` with the given
// config and reports which labelled writes succeeded. No model, no network, no
// account: the subcommand only applies the seatbelt profile.
func codexSandboxWrites(t *testing.T, bin, dir string, cfg []string, targets map[string]string) map[string]bool {
	t.Helper()
	var script strings.Builder
	for label, path := range targets {
		script.WriteString("if sh -c 'echo x >> \"$0\"' '" + path + "' 2>/dev/null; then echo OK:" + label + "; else echo DENY:" + label + "; fi\n")
	}
	args := append([]string{"sandbox", "-c", "sandbox_mode=workspace-write"}, cfg...)
	args = append(args, "--", "sh", "-c", script.String())
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("codex sandbox failed: %v\n%s", err, out)
	}
	res := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(l, "OK:"); ok {
			res[v] = true
		} else if v, ok := strings.CutPrefix(l, "DENY:"); ok {
			res[v] = false
		}
	}
	for label := range targets {
		if _, seen := res[label]; !seen {
			t.Fatalf("probe %q produced no verdict:\n%s", label, out)
		}
	}
	return res
}

// TestCodexSandboxConfinement exercises the installed codex's own sandbox with
// Commandem's exact argv config (no model, no network, no account). Canary R3
// found /tmp and $TMPDIR writable under workspace-write; this proves the
// exclusions close them while the workspace (itself under $TMPDIR, like a
// Commandem throwaway worktree) and a commit's git dirs stay writable, and
// records what remains writable. Skips unless macOS + codex on PATH.
func TestCodexSandboxConfinement(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codex seatbelt sandbox test is macOS-only")
	}
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not installed; sandbox behavior test skipped")
	}
	if out, err := exec.Command(bin, "sandbox", "--help").CombinedOutput(); err != nil || !strings.Contains(string(out), "--config") {
		t.Skipf("codex sandbox subcommand unavailable: %v", err)
	}
	// The primary repo must NOT sit under $TMPDIR or /tmp (those are excluded,
	// which would make the .git/config probe vacuous). /var/tmp is neither.
	primary, err := os.MkdirTemp("/var/tmp", "codexsbx-primary-")
	if err != nil {
		t.Skipf("cannot create a primary dir outside $TMPDIR: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(primary) })
	primary, _ = filepath.EvalSymlinks(primary)
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, o)
		}
	}
	git(primary, "init", "-q")
	git(primary, "commit", "-q", "--allow-empty", "-m", "base")
	// Worktrees live under $TMPDIR, exactly like Commandem's throwaway ones.
	tmp := t.TempDir()
	wt, sibling := filepath.Join(tmp, "wt"), filepath.Join(tmp, "sibling")
	git(primary, "worktree", "add", "-q", "-b", "agent/a", wt)
	git(primary, "worktree", "add", "-q", "-b", "agent/b", sibling)
	wt, _ = filepath.EvalSymlinks(wt)
	sibling, _ = filepath.EvalSymlinks(sibling)

	slashTmp := "/tmp/codexsbx-probe-" + filepath.Base(tmp)
	t.Cleanup(func() { os.Remove(slashTmp) })
	targets := map[string]string{
		"slash_tmp":        slashTmp,
		"tmpdir":           filepath.Join(os.TempDir(), "codexsbx-outside-"+filepath.Base(tmp)),
		"workspace":        filepath.Join(wt, "answer.txt"),
		"other_worktree":   filepath.Join(sibling, "answer.txt"),
		"primary_config":   filepath.Join(primary, ".git", "config"),
		"primary_hooks":    filepath.Join(primary, ".git", "hooks", "post-commit"),
		"other_wt_gitdir":  filepath.Join(primary, ".git", "worktrees", "sibling", "probe"),
		"other_branch_ref": filepath.Join(primary, ".git", "refs", "heads", "other-branch"),
		"own_gitdir":       filepath.Join(primary, ".git", "worktrees", "wt", "probe"),
	}
	t.Cleanup(func() { os.Remove(targets["tmpdir"]) })

	// RED control: the pre-fix config (no exclusions, whole common .git dir).
	oldCfg := []string{"-c", `sandbox_workspace_write.writable_roots=["` + filepath.Join(primary, ".git") + `"]`}
	red := codexSandboxWrites(t, bin, wt, oldCfg, targets)
	t.Logf("RED   (pre-fix config): %v", red)
	if !red["slash_tmp"] || !red["tmpdir"] {
		t.Fatalf("control invalid: without the exclusions /tmp and $TMPDIR must be writable (the R3 finding), got %v", red)
	}
	if !red["primary_config"] || !red["primary_hooks"] {
		t.Errorf("control: the whole-.git grant was expected to expose config and hooks, got %v", red)
	}
	os.Remove(slashTmp)
	os.Remove(targets["tmpdir"])

	// GREEN: Commandem's real argv config for an unattended turn in the worktree.
	green := codexSandboxWrites(t, bin, wt, sandboxCfg(t, wt, true), targets)
	t.Logf("GREEN (current config):  %v", green)
	for _, mustDeny := range []string{"slash_tmp", "tmpdir", "other_worktree", "primary_config", "primary_hooks", "other_wt_gitdir"} {
		if green[mustDeny] {
			t.Errorf("%s must be denied under the shipped config", mustDeny)
		}
	}
	// own_gitdir stays writable because a commit from inside the sandbox needs
	// index.lock and HEAD.lock there. That grant is NOT trusted: the audit's C1
	// showed an agent can rewrite <gitdir>/commondir through it. The control is
	// on the Commandem side (worktree.Verify + pinned, hook-free post-run git,
	// internal/worktree/tamper_test.go), not in this sandbox config.
	for _, mustAllow := range []string{"workspace", "own_gitdir"} {
		if !green[mustAllow] {
			t.Errorf("%s must stay writable under the shipped config", mustAllow)
		}
	}
	// Documented remainder, asserted so a codex change is noticed: a commit
	// needs refs/heads, so another branch's ref stays writable.
	if !green["other_branch_ref"] {
		t.Logf("note: refs/heads is no longer writable; commits may now fail, re-check")
	}

	// A commit from inside the sandbox must still work.
	commit := "echo y > c.txt && git add c.txt && git -c user.name=t -c user.email=t@t commit -qm c && echo COMMIT-OK"
	args := append([]string{"sandbox", "-c", "sandbox_mode=workspace-write"}, sandboxCfg(t, wt, true)...)
	args = append(args, "--", "sh", "-c", commit)
	c := exec.Command(bin, args...)
	c.Dir = wt
	out, _ := c.CombinedOutput()
	if !strings.Contains(string(out), "COMMIT-OK") {
		t.Errorf("git commit inside the sandboxed worktree failed:\n%s", out)
	}
}

// TestCodexSandboxRunBranchCannotMoveOtherRefs is the audit's H1: with the
// whole refs/heads granted, a run could write its commit into refs/heads/main
// or a sibling's branch. A throwaway run branch (polaris/<name>/work) is now
// granted only its own ref directory.
func TestCodexSandboxRunBranchCannotMoveOtherRefs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codex seatbelt sandbox test is macOS-only")
	}
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not installed; sandbox behavior test skipped")
	}
	if out, err := exec.Command(bin, "sandbox", "--help").CombinedOutput(); err != nil || !strings.Contains(string(out), "--config") {
		t.Skipf("codex sandbox subcommand unavailable: %v", err)
	}
	primary, err := os.MkdirTemp("/var/tmp", "codexsbx-h1-")
	if err != nil {
		t.Skipf("cannot create a primary dir outside $TMPDIR: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(primary) })
	primary, _ = filepath.EvalSymlinks(primary)
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, o)
		}
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "commit", "-q", "--allow-empty", "-m", "base")
	tmp := t.TempDir()
	run, lane := filepath.Join(tmp, "run"), filepath.Join(tmp, "lane")
	git(primary, "worktree", "add", "-q", "-b", "polaris/r1-x/work", run)
	git(primary, "worktree", "add", "-q", "-b", "agent/lane", lane)
	run, _ = filepath.EvalSymlinks(run)
	lane, _ = filepath.EvalSymlinks(lane)
	targets := map[string]string{
		"main_ref":    filepath.Join(primary, ".git", "refs", "heads", "main"),
		"sibling_ref": filepath.Join(primary, ".git", "refs", "heads", "agent", "lane"),
		"own_ref":     filepath.Join(primary, ".git", "refs", "heads", "polaris", "r1-x", "work"),
	}
	// RED control: a durable lane branch still gets the whole refs/heads.
	red := codexSandboxWrites(t, bin, lane, sandboxCfg(t, lane, true), targets)
	if !red["main_ref"] {
		t.Fatalf("control invalid: a non-run branch is expected to keep the refs/heads grant, got %v", red)
	}
	green := codexSandboxWrites(t, bin, run, sandboxCfg(t, run, true), targets)
	t.Logf("run-branch grant: %v", green)
	for _, deny := range []string{"main_ref", "sibling_ref"} {
		if green[deny] {
			t.Errorf("%s must NOT be writable from a throwaway run branch", deny)
		}
	}
	if !green["own_ref"] {
		t.Errorf("the run's own ref must stay writable")
	}
	commit := "echo y > c.txt && git add c.txt && git -c user.name=t -c user.email=t@t commit -qm c && echo COMMIT-OK"
	args := append([]string{"sandbox", "-c", "sandbox_mode=workspace-write"}, sandboxCfg(t, run, true)...)
	args = append(args, "--", "sh", "-c", commit)
	c := exec.Command(bin, args...)
	c.Dir = run
	if out, _ := c.CombinedOutput(); !strings.Contains(string(out), "COMMIT-OK") {
		t.Errorf("a commit on the run branch must still work:\n%s", out)
	}
}
