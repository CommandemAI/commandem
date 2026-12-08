package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A Custom auto session in the primary checkout that runs an ordinary command
// inside a linked git worktree (a workbench) must be allowed as an ordinary
// command, not raised as an owner card. Trigger 2026-12-08: every command a
// lane ran in its workbench asked, with no reason recorded.
func TestFullOrdinaryCommandInLinkedWorktreeIsAllowed(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	primary := filepath.Join(home, "Code", "Commandem")
	if err := os.MkdirAll(primary, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=f", "GIT_AUTHOR_EMAIL=f@example.invalid",
			"GIT_COMMITTER_NAME=f", "GIT_COMMITTER_EMAIL=f@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(primary, "commandem.toml"), []byte("[policy]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "add", ".")
	git(primary, "commit", "-q", "-m", "init")
	wb := filepath.Join(home, "Code", "worktrees", "commandem-wb")
	git(primary, "worktree", "add", "-q", "-b", "agent/wb", wb)

	events := make(chan ChatEvent, 16)
	g, err := newPermGate(func(e ChatEvent) { events <- e }, "fixture", false, sharedApprovalPosture{interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	g.fullOrdinaryAuto = true
	g.tier = AutonomyFull
	g.workingDir = primary
	g.conversation = "fixture"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)
	for _, command := range []string{
		"cd " + wb + " && git status --short",
		"cd " + wb + " && sed -n 1,5p commandem.toml",
		"cd " + wb + " && node scripts/check.cjs 2>&1 | head -20",
		"cd " + wb + " && git commit -q -m x 2>&1 | tail -1",
	} {
		payload, _ := json.Marshal(map[string]any{"tool_name": "Bash",
			"tool_input": map[string]string{"command": command}, "tool_use_id": command})
		conn := dialHook(t, g, string(payload))
		got := readDecision(t, conn)
		_ = conn.Close()
		if got.Decision != "allow" || !strings.Contains(got.Reason, "ordinary command") {
			t.Errorf("WORKBENCH_ORDINARY_ASKED %q: decision %q reason %q, want allow with the ordinary-command reason", command, got.Decision, got.Reason)
		}
	}
}
