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

// Distinct worktrees are observed in a bounded pool before the views are
// derived, so the serial cost (12 x 100 ms) collapses to about three rounds.
func TestSquadronLsPrefetchesWorktreesInParallel(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	orig := squadronObserveGit
	squadronObserveGit = func(dir string) (squadron.GitState, bool) {
		time.Sleep(100 * time.Millisecond)
		return squadron.GitState{Branch: "agent/x"}, true
	}
	defer func() { squadronObserveGit = orig }()

	now := time.Now()
	var list []*squadron.Squadron
	for i := 0; i < 12; i++ {
		sq := squadron.New(fmt.Sprintf("job %d", i), "Commandem", now)
		sq.Members = append(sq.Members, squadron.Member{
			ID: "m", Status: squadron.StatusRunning, HeartbeatAt: now,
			WorkbenchDir: fmt.Sprintf("/nonexistent/wt-%d", i),
		})
		list = append(list, sq)
	}
	start := time.Now()
	squadronLsViews(list, "", false, false, 0, nil)
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Fatalf("12 worktrees took %s; want under 900ms with a pool of 4 (serial is 1.2s plus overhead, 1.6s measured)", d)
	}
}
