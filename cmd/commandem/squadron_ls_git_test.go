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

// Distinct worktrees are observed concurrently, but never more than the pool
// size at once. Peak in-flight calls make this independent of machine speed.
func TestSquadronLsPrefetchesWorktreesInParallel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	var inflight, peak atomic.Int64
	orig := squadronObserveGit
	squadronObserveGit = func(dir string) (squadron.GitState, bool) {
		n := inflight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		inflight.Add(-1)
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
	squadronLsViews(list, "", false, false, 0, nil)
	if p := peak.Load(); p < 2 || p > squadronPrefetchWorkers {
		t.Fatalf("peak concurrent observations = %d; want 2..%d", p, squadronPrefetchWorkers)
	}
}

// The prefetch reads only what Derive reads: done members' dirs yes, outside
// lanes only for a project with a live member.
func TestSquadronPrefetchDirsMatchWhatDeriveReads(t *testing.T) {
	now := time.Now()
	mk := func(project, dir string, status squadron.Status, left bool) *squadron.Squadron {
		sq := squadron.New("j", project, now)
		m := squadron.Member{ID: "m", Status: status, HeartbeatAt: now, WorkbenchDir: dir}
		if left {
			m.LeftAt = &now
		}
		sq.Members = append(sq.Members, m)
		return sq
	}
	list := []*squadron.Squadron{
		mk("Live", "/wt/live", squadron.StatusRunning, false),
		mk("Gone", "/wt/done", squadron.StatusDone, true),
	}
	outside := func(p string) []string { return []string{"/out/" + p} }
	got := squadronPrefetchDirs(list, "", false, 0, nil, outside)
	want := map[string]bool{"/wt/live": true, "/wt/done": true, "/out/Live": true}
	if len(got) != len(want) {
		t.Fatalf("dirs = %v; want %v", got, want)
	}
	for _, d := range got {
		if !want[d] {
			t.Fatalf("unexpected dir %q in %v", d, got)
		}
	}
}
