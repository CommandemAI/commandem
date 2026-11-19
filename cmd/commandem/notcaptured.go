package main

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/runcapture"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// A nested repository the run created is NOT captured (the confined capture
// never imports another repository's content): its work stays in the run's
// worktree, so the worktree must be kept and the run must not read Done.

// notCapturedError is non-nil when the last capture left nested repositories.
func notCapturedError(wt *worktree.Worktree) error {
	nc := wt.NotCapturedPaths()
	if len(nc) == 0 {
		return nil
	}
	return fmt.Errorf("content not captured: %s %s left in the kept worktree because Commandem never imports a nested repository, a submodule's own changes (or a submodule that moved to another commit; the branch keeps the base's commit for it), or a path outside your sparse-checkout definition (your own git add skips it too). Everything else is on the branch; review the kept worktree for the rest", strings.Join(nc, ", "), pluralIs(len(nc)))
}

func pluralY(n int) string {
	if n == 1 {
		return "y"
	}
	return "ies"
}

func pluralIs(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// keepWorktreeForNested reports (and says so) when the worktree must not be
// removed or discarded because something in it was not captured.
func keepWorktreeForNested(wt *worktree.Worktree) bool {
	if err := notCapturedError(wt); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v; worktree kept at %s (the branch holds the rest)\n", err, wt.Dir)
		return true
	}
	return false
}

// recordedAnchor converts the worktree package's anchor for a run branch into
// the run record's form, so a later resume can verify it.
func recordedAnchor(branch string) *agents.WorktreeAnchor {
	a, ok := worktree.RecordedAnchor(branch)
	if !ok {
		return nil
	}
	return &agents.WorktreeAnchor{CommonDir: a.CommonDir, Dev: a.Dev, Ino: a.Ino}
}

// resumeAnchor is the anchor to verify when resuming a run's worktree, if the
// run record has one (records from before the field existed resume unverified).
func resumeAnchor(r *agents.AgentRun) []runcapture.Anchor {
	if r == nil || r.WorktreeAnchor == nil {
		return nil
	}
	return []runcapture.Anchor{{CommonDir: r.WorktreeAnchor.CommonDir, Dev: r.WorktreeAnchor.Dev, Ino: r.WorktreeAnchor.Ino}}
}

// captureForRun is the shared capture step for a run in an isolated worktree:
// integrity, then the capture, then nested repositories left behind. A non-nil
// result means the run must read Failed and the worktree must be kept; the
// caller must not discard it or print "no changes".
func captureForRun(wt *worktree.Worktree, message string) error {
	if err := wt.CheckIntegrity(); err != nil {
		return err
	}
	if _, err := wt.Commit(message); err != nil {
		return fmt.Errorf("capture failed: %w", err)
	}
	return notCapturedError(wt)
}
