package agents

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Live check for Mission m-6b207f98 gap 5 (0b81bbc16): under the real
// `codex sandbox` with the app-server turn's writable roots, a Codex
// workbench lane commits to its own branch, cannot write main or a sibling
// lane's branch, and can write a lane store. No model, network or account:
// the subcommand only applies the seatbelt profile. Skips without codex.
func TestCodexLaneGrantsLive(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("codex seatbelt sandbox test is macOS-only")
	}
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not installed")
	}
	if out, err := exec.Command(bin, "sandbox", "--help").CombinedOutput(); err != nil || !strings.Contains(string(out), "--config") {
		t.Skipf("codex sandbox subcommand unavailable: %v", err)
	}
	// Outside $TMPDIR and /tmp, which the sandbox excludes; a probe there
	// would prove nothing.
	base, err := os.MkdirTemp("/var/tmp", "codexlane-live-")
	if err != nil {
		t.Skipf("cannot create a dir outside $TMPDIR: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	base, _ = filepath.EvalSymlinks(base)
	support := filepath.Join(base, "support")
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)

	env := append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
	git := func(dir string, args ...string) string {
		c := exec.Command("git", args...)
		c.Dir, c.Env = dir, env
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	primary := filepath.Join(base, "proj")
	if err := os.MkdirAll(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "commit", "-q", "--allow-empty", "-m", "base")
	slot, other := filepath.Join(base, "proj-claude-9"), filepath.Join(base, "proj-claude-8")
	git(primary, "worktree", "add", "-q", "-b", "agent/claude-9", slot)
	git(primary, "worktree", "add", "-q", "-b", "agent/claude-8", other)
	common := filepath.Join(primary, ".git")

	policy, _ := codexTurnSandbox(slot, false)
	roots, _ := policy["writableRoots"].([]string)
	quoted := make([]string, len(roots))
	for i, r := range roots {
		quoted[i] = fmt.Sprintf("%q", r)
	}
	cfg := append([]string{"-c", "sandbox_workspace_write.writable_roots=[" + strings.Join(quoted, ",") + "]"}, codexSandboxExclusionArgs()...)

	sandboxed := func(args ...string) (string, error) {
		full := append(append([]string{"sandbox", "-c", "sandbox_mode=workspace-write"}, cfg...), "--")
		c := exec.Command(bin, append(full, args...)...)
		c.Dir, c.Env = slot, env
		out, err := c.CombinedOutput()
		return string(out), err
	}

	// 1. A real commit to its own branch succeeds.
	before := git(primary, "rev-parse", "refs/heads/agent/claude-9")
	if out, err := sandboxed("git", "commit", "-q", "--allow-empty", "-m", "from the sandbox"); err != nil {
		t.Fatalf("own-branch commit failed under the sandbox: %v\n%s", err, out)
	}
	if after := git(primary, "rev-parse", "refs/heads/agent/claude-9"); after == before {
		t.Fatal("own-branch commit did not move agent/claude-9")
	}

	// 2. main and a sibling lane's branch cannot be written; 3. a lane store can.
	mainBefore := git(primary, "rev-parse", "refs/heads/main")
	targets := map[string]string{
		"main_ref":    filepath.Join(common, "refs", "heads", "main"),
		"sibling_ref": filepath.Join(common, "refs", "heads", "agent", "claude-8"),
		"lane_store":  filepath.Join(support, "squadrons", "live-probe.json"),
		"receipts":    filepath.Join(support, "receipts.jsonl"),
	}
	got := codexSandboxWrites(t, bin, slot, cfg, targets)
	t.Logf("live gap-5 grants: %v", got)
	if got["main_ref"] || got["sibling_ref"] {
		t.Fatalf("the lane could write main or a sibling branch: %v", got)
	}
	if !got["lane_store"] || !got["receipts"] {
		t.Fatalf("the lane could not write its lane stores: %v", got)
	}
	if git(primary, "rev-parse", "refs/heads/main") != mainBefore {
		t.Fatal("main moved")
	}
}
