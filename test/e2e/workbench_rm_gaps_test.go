package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/workbench"
)

// Gap 1 (2026-12-06, claude-8): rm must resolve a slot by its folder when the
// worktree HEAD is detached, for the plain path and for --keep-work.
func TestWorkbenchRmResolvesDetachedSlot(t *testing.T) {
	t.Run("plain rm", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		gitIn(t, wt, "checkout", "--detach")
		out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture")
		if code != 0 {
			t.Fatalf("rm of detached slot = %d: %s%s", code, out, stderr)
		}
		if _, err := os.Lstat(wt); !os.IsNotExist(err) {
			t.Fatalf("detached worktree remains: %v", err)
		}
	})
	t.Run("keep-work rm", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		gitIn(t, wt, "checkout", "--detach")
		writeF(t, filepath.Join(wt, "untracked.txt"), "detached work\n")
		out, stderr, code := f.run(t, "", nil, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work", "--json")
		if code != 0 {
			t.Fatalf("keep-work rm of detached slot = %d: %s%s", code, out, stderr)
		}
		var report struct {
			Workbench keptWorkbenchResult `json:"workbench"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil || !report.Workbench.Removed || report.Workbench.KeptHead == "" {
			t.Fatalf("keep-work JSON = %v: %s", err, out)
		}
		if got := keepGit(t, f.repo, "show", report.Workbench.KeptHead+":untracked.txt"); got != "detached work" {
			t.Fatalf("kept file = %q", got)
		}
		if _, err := os.Lstat(wt); !os.IsNotExist(err) {
			t.Fatalf("detached worktree remains: %v", err)
		}
	})
}

// Gap 2: the slot's own lease, held by a live chat session, blocks
// `rm --keep-work` for everyone. The lease holder itself may proceed (it is
// the only lane the lease protects); any other caller is still refused and the
// error names the release command.
func TestWorkbenchRmKeepWorkLeaseHolderMayRemoveOwnSlot(t *testing.T) {
	pid := os.Getpid()
	birth := workbench.ProcessStart(pid)
	if birth == "" {
		t.Skip("cannot observe test process identity")
	}
	setup := func(t *testing.T) (takeLeaseFixture, string) {
		f, wt := newWorkbenchListFixture(t)
		writeKeepLease(t, f, "codex-1", time.Now().Add(-time.Hour))
		f.ledger(t, map[string]any{"session_id": "session-codex-1", "pid": pid, "lstart": birth, "state": "busy"})
		writeF(t, filepath.Join(wt, "work.txt"), "owner work\n")
		return f, wt
	}
	t.Run("another caller is refused and told the fix", func(t *testing.T) {
		f, wt := setup(t)
		out, stderr, code := f.run(t, "", []string{"COMMANDEM_SESSION_ID=session-someone-else"}, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work")
		if code == 0 || !strings.Contains(stderr, "recorded owner has a live chat session") ||
			!strings.Contains(stderr, "commandem workbench take --release codex-1 lease-fixture") {
			t.Fatalf("foreign caller rm = %d: %s%s", code, out, stderr)
		}
		if _, err := os.Lstat(wt); err != nil {
			t.Fatalf("another owner's slot was removed: %v", err)
		}
	})
	t.Run("the lease holder proceeds", func(t *testing.T) {
		f, wt := setup(t)
		out, stderr, code := f.run(t, "", []string{"COMMANDEM_SESSION_ID=session-codex-1"}, "workbench", "rm", "codex-1", "lease-fixture", "--keep-work", "--json")
		if code != 0 {
			t.Fatalf("holder rm = %d: %s%s", code, out, stderr)
		}
		if _, err := os.Lstat(wt); !os.IsNotExist(err) {
			t.Fatalf("holder's worktree remains: %v", err)
		}
	})
	t.Run("prune still refuses a live owner even for the holder", func(t *testing.T) {
		f, wt := setup(t)
		gitIn(t, wt, "add", "work.txt")
		gitIn(t, wt, "commit", "-m", "work")
		gitIn(t, f.repo, "merge", "--ff-only", "agent/codex-1")
		out, stderr, code := f.run(t, "", []string{"COMMANDEM_SESSION_ID=session-codex-1"}, "workbench", "prune", "lease-fixture", "--older-than=0s", "--apply", "--json")
		if _, err := os.Lstat(wt); err != nil {
			t.Fatalf("prune removed a live owner's slot (%d): %s%s", code, out, stderr)
		}
	})
}
