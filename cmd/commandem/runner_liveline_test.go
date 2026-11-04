package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

func gitInitRepo(t *testing.T, dir string) {
	t.Helper()
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@example.invalid"}, {"config", "user.name", "t"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
}

// Drives the REAL runner wiring (context thread -> sessionRecorder -> store)
// with a fake turn that reports its session through the context exactly as
// the stream parser does, mid first turn. While the turn is still running the
// stored run has LiveSessionID and the resolved worktree path; SessionID is
// untouched. A turn that then crashes leaves SessionID empty, as on main.
func TestRunnerRecordsLiveSessionMidFirstTurn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	gitInitRepo(t, dir)
	if _, err := registry.Register(registry.ProjectConfig{Name: "live-wire", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "live-run", Project: "live-wire", Task: "t", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "plan", 0, nil
	}
	var midRun *agents.AgentRun
	execute := func(ctx context.Context, _, _, _, _, resume string, _ int) (string, string, float64, error) {
		agents.NotifySessionObserver(ctx, "mid-turn-session")
		waitFor(t, "live session persisted while the turn runs", func() bool {
			s, _ := agents.LoadStore()
			g := s.GetRun("live-run")
			if g != nil && g.LiveSessionID == "mid-turn-session" {
				cp := *g
				midRun = &cp
				return true
			}
			return false
		})
		return "", "", 0, errors.New("crash mid first turn")
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, true, "", plan, execute)

	if midRun == nil {
		t.Fatal("never observed the in-flight record")
	}
	if midRun.SessionID != "" {
		t.Errorf("SessionID mid-turn = %q, want empty (unchanged semantics)", midRun.SessionID)
	}
	if !strings.Contains(midRun.WorktreePath, "polaris-wt-") || midRun.WorktreePath != resolvedDir(midRun.WorktreePath) {
		t.Errorf("WorktreePath = %q, want the resolved runner worktree", midRun.WorktreePath)
	}
	final, _ := agents.LoadStore()
	g := final.GetRun("live-run")
	if g.Phase != agents.Failed {
		t.Fatalf("phase = %s, want failed", g.Phase)
	}
	if g.SessionID != "" {
		t.Errorf("crashed run SessionID = %q, want empty as on main (no resume on requeue)", g.SessionID)
	}
}
