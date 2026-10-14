package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// TestWorkbenchLifecycle drives the real binary through create -> land -> rm,
// which is the loop that keeps multi-agent work trunk-based. A unit test can
// prove DecideLand; only this proves the verb wires resolution, the registry
// entry, and the git plumbing together.
func TestWorkbenchLifecycle(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")

	// Create.
	out, stderr, code := c.run("workbench", "new", "codex", "alpha")
	if code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "alpha-codex")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree not created at %s: %v", wt, err)
	}

	// The desktop chat bridge consumes this stable state contract to decide
	// whether to create, route, sync, or land the provider workbench.
	listJSON, listErr, listCode := c.run("workbench", "ls", "--json", "alpha")
	if listCode != 0 {
		t.Fatalf("workbench json exited %d: %s%s", listCode, listJSON, listErr)
	}
	var report struct {
		Project     string `json:"project"`
		Workbenches []struct {
			Agent, Branch, Dir, Summary string
			Dirty                       bool
			Ahead, Behind               int
		} `json:"workbenches"`
	}
	if err := json.Unmarshal([]byte(listJSON), &report); err != nil {
		t.Fatalf("workbench json: %v\n%s", err, listJSON)
	}
	// macOS canonicalizes /var to /private/var in `git worktree list`, while
	// testing.T.TempDir reports the shorter spelling. Compare the filesystem
	// objects instead of their two equivalent path spellings.
	sameDir := false
	if len(report.Workbenches) == 1 {
		wantDir, wantDirErr := os.Stat(wt)
		gotDir, gotDirErr := os.Stat(report.Workbenches[0].Dir)
		sameDir = wantDirErr == nil && gotDirErr == nil && os.SameFile(wantDir, gotDir)
	}
	if report.Project != "alpha" || len(report.Workbenches) != 1 ||
		report.Workbenches[0].Agent != "codex" ||
		report.Workbenches[0].Branch != "agent/codex" ||
		!sameDir || report.Workbenches[0].Dirty ||
		report.Workbenches[0].Ahead != 0 || report.Workbenches[0].Behind != 0 {
		t.Fatalf("unexpected workbench json: %+v", report)
	}
	// Session discovery resolves the same worktree without starting or spending
	// provider quota. An empty archive is still a successful routed read.
	if out, stderr, code := c.run("sessions", "--json", "--agent", "codex", "--workbench", "alpha"); code != 0 || !strings.Contains(out, `"provider": "codex"`) {
		t.Fatalf("workbench sessions exited %d: %s%s", code, out, stderr)
	}

	// Fill both safe interactive slots on the BASE checkout, then prove a real
	// chat invocation still starts in the workbench's distinct lock namespace.
	// The provider itself is a local JSON fixture, so this spends no quota.
	lockPath := filepath.Join(c.home, "Library", "Application Support", "commandem", "agents.lock")
	releaseClaude, err := agents.AcquireAt(lockPath, repo, "alpha", "chat")
	if err != nil {
		t.Fatalf("occupy base Claude slot: %v", err)
	}
	t.Cleanup(releaseClaude)
	releaseGemini, err := agents.AcquireAt(lockPath, repo, "alpha", "chat:gemini")
	if err != nil {
		t.Fatalf("occupy base Gemini slot: %v", err)
	}
	t.Cleanup(releaseGemini)
	fixture := filepath.Join(c.home, "codex-workbench-fixture")
	writeF(t, fixture, "#!/bin/sh\nprintf '{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"cwd=%s\"}}\\n' \"$PWD\"\nprintf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"fixture-thread\"}' '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}'\n")
	if err := os.Chmod(fixture, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binPath, "chat", "--agent", "codex", "--workbench", "alpha")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CODEX_BIN=" + fixture}
	cmd.Stdin = strings.NewReader("{\"text\":\"probe\"}\n")
	var chatOut, chatErr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &chatOut, &chatErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("workbench chat while base is full: %v\n%s%s", err, chatOut.String(), chatErr.String())
	}
	if !strings.Contains(chatOut.String(), "cwd=") ||
		!strings.Contains(chatOut.String(), filepath.Join("worktrees", "alpha-codex")) {
		t.Fatalf("chat did not execute in the workbench:\n%s%s", chatOut.String(), chatErr.String())
	}

	// It must be registered as its OWN project -- that distinct entry is what
	// gives the agent a lock slot of its own -- WITHOUT repointing the base.
	projects, _, _ := c.run("projects")
	if !strings.Contains(projects, "alpha-codex") {
		t.Fatalf("workbench not registered as its own project:\n%s", projects)
	}
	if !strings.Contains(projects, repo) {
		t.Fatalf("base project's working_dir was disturbed:\n%s", projects)
	}

	// Nothing to land yet.
	out, _, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 || !strings.Contains(out, "already in sync") {
		t.Fatalf("empty land should be a clean no-op, got %d: %s", code, out)
	}

	// The agent commits in ITS tree.
	writeF(t, filepath.Join(wt, "feature.txt"), "agent work\n")
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "agent work"}} {
		if o, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}

	// rm must REFUSE while the commit has not reached trunk.
	_, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code == 0 {
		t.Fatal("rm must refuse to discard unlanded commits")
	}
	if !strings.Contains(stderr, "land") {
		t.Fatalf("the refusal must name the fix, got: %s", stderr)
	}

	// Land it.
	out, stderr, code = c.run("workbench", "land", "codex", "alpha")
	if code != 0 {
		t.Fatalf("land exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "landed 1 commit") {
		t.Fatalf("land did not report the landed commit: %s", out)
	}
	// The work is on trunk in the MAIN checkout.
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("landed work missing from trunk: %v", err)
	}

	// And now rm is clean, because divergence is back to zero.
	out, stderr, code = c.run("workbench", "rm", "codex", "alpha")
	if code != 0 {
		t.Fatalf("rm after land exited %d: %s%s", code, out, stderr)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still present after rm")
	}
	projects, _, _ = c.run("projects")
	if strings.Contains(projects, "alpha-codex") {
		t.Fatalf("registry entry survived rm:\n%s", projects)
	}
}

// TestWorkbenchLandRelaysInstallHookOutput pins the hookfix2 fix (2026-10-13):
// `commandem workbench land`'s fast-forward used to discard the merge
// subprocess's own stdout entirely (internal/workbench/git.go), so a Go
// change landed onto main silently dropped the post-merge installer's
// output -- including a FAILED `make install`, visible only via an
// easy-to-miss macOS notification. This installs the REAL hooks into the
// fixture repo's .git/hooks and drives a real `commandem workbench land`
// under COMMANDEM_HOOK_DRYRUN=1 (no build ever actually runs), asserting the
// installer's own "would run: make install" line reaches land's own stdout.
func TestWorkbenchLandRelaysInstallHookOutput(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("hookland")
	// The real hook admits primary main; name the fixture before copying hooks.
	// This preserves the production allowlist and the output assertion.
	mustHookGit(t, c.home, repo, "branch", "-M", "main")

	hooksSrc, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks"))
	if err != nil {
		t.Fatal(err)
	}
	hookDst := filepath.Join(repo, ".git", "hooks")
	if err := os.MkdirAll(hookDst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-commit", "post-merge"} {
		b, err := os.ReadFile(filepath.Join(hooksSrc, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hookDst, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if out, stderr, code := c.run("workbench", "new", "claude", "hookland"); code != 0 {
		t.Fatalf("workbench new exited %d: %s%s", code, out, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "hookland-claude")

	// A Go change in the workbench, so the DRYRUN installer has something to
	// report on landing.
	if err := os.MkdirAll(filepath.Join(wt, "internal", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "x", "x.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "go change"}} {
		if o, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}

	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOOK_DRYRUN=1"}, "workbench", "land", "claude", "hookland")
	if code != 0 {
		t.Fatalf("land exited %d: %s%s", code, out, stderr)
	}
	if !strings.Contains(out, "would run: make install") {
		t.Fatalf("land did not relay the post-merge installer's DRYRUN output:\n%s", out)
	}
}

// TestWorkbenchRefusesDirtyLand pins the rule that we never move an agent's
// uncommitted work: a dirty workbench is refused, not stashed.
func TestWorkbenchRefusesDirtyLand(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("beta")
	if _, stderr, code := c.run("workbench", "new", "gemini", "beta"); code != 0 {
		t.Fatalf("new exited %d: %s", code, stderr)
	}
	wt := filepath.Join(filepath.Dir(repo), "worktrees", "beta-gemini")
	writeF(t, filepath.Join(wt, "scratch.txt"), "uncommitted\n")

	_, stderr, code := c.run("workbench", "land", "gemini", "beta")
	if code == 0 {
		t.Fatal("landing a dirty workbench must be refused")
	}
	if !strings.Contains(stderr, "never stashes") {
		t.Fatalf("refusal must explain why, got: %s", stderr)
	}
	// The uncommitted file must still be there, untouched.
	if b, err := os.ReadFile(filepath.Join(wt, "scratch.txt")); err != nil || string(b) != "uncommitted\n" {
		t.Fatalf("refused land disturbed the agent's work: %v %q", err, b)
	}
}
