package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// The drift check must also guard the ACP-style transports (gemini ACP, grok,
// custom ACP) and muse: a turn must not start in a worktree whose plumbing a
// previous turn rewrote.
func TestACPAndMuseTurnsRefuseADriftedWorktree(t *testing.T) {
	repo, err := os.MkdirTemp("/var/tmp", "acp-drift-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	repo, _ = filepath.EvalSymlinks(repo)
	for _, a := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "base"}} {
		c := exec.Command("git", append([]string{"-C", repo}, a...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	w, err := worktree.Create(repo, "acp", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	gd, _ := exec.Command("git", "-C", w.Dir, "rev-parse", "--absolute-git-dir").Output()
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(string(gd)), "commondir"), []byte("/tmp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{WorkingDir: w.Dir}

	if _, err := runACPApprovalTurn(context.Background(), acpConfig{buildCommand: func(context.Context, ChatOpts) (*exec.Cmd, func(), error) {
		t.Error("buildCommand must not be reached for a drifted worktree")
		return nil, func() {}, nil
	}}, opts, "", "x", func(ChatEvent) {}); err == nil || !strings.Contains(err.Error(), "refusing to start a turn") {
		t.Errorf("ACP turn in a drifted worktree must be refused, got %v", err)
	}
	if _, err := runMuseApprovalTurn(context.Background(), opts, "", "x", func(ChatEvent) {}); err == nil || !strings.Contains(err.Error(), "refusing to start a turn") {
		t.Errorf("muse turn in a drifted worktree must be refused, got %v", err)
	}
}
