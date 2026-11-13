package main

import (
	"fmt"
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
	return fmt.Errorf("content not captured: nested repositor%s %s %s left in the kept worktree", pluralY(len(nc)), strings.Join(nc, ", "), pluralIs(len(nc)))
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
