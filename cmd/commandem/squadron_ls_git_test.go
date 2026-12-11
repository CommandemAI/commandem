package main

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// The list must read each worktree from git once, however many squadrons
// share it. Before the fix every squadron rebuilt its own cache, so a long
// list re-ran the whole git observation per squadron (76 s under load).
func TestSquadronLsReadsEachWorktreeOnce(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	var calls atomic.Int64
	orig := squadronObserveGit
	squadronObserveGit = func(dir string) (squadron.GitState, bool) {
		calls.Add(1)
		return squadron.GitState{Branch: "agent/x"}, true
	}
	defer func() { squadronObserveGit = orig }()

	const worktrees, squadrons = 6, 40
	now := time.Now()
	var list []*squadron.Squadron
	for i := 0; i < squadrons; i++ {
		sq := squadron.New(fmt.Sprintf("job %d", i), "Commandem", now)
		sq.Members = append(sq.Members, squadron.Member{
			ID: "m", Status: squadron.StatusRunning, HeartbeatAt: now,
			WorkbenchDir: fmt.Sprintf("/nonexistent/wt-%d", i%worktrees),
		})
		list = append(list, sq)
	}
	views := squadronLsViews(list, "", false, false, 0, nil)
	if len(views) != squadrons {
		t.Fatalf("views = %d, want %d", len(views), squadrons)
	}
	if got := calls.Load(); got > worktrees {
		t.Fatalf("git observed %d times for %d distinct worktrees; want at most one read each", got, worktrees)
	}
}
