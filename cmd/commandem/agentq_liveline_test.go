package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

func writeSession(t *testing.T, dir, id, text string, mod time.Time) {
	t.Helper()
	line := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]},"timestamp":"` + mod.UTC().Format(time.RFC3339) + `"}` + "\n"
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func resetLiveCache() {
	liveActCache.mu.Lock()
	liveActCache.m = map[string]liveActEntry{}
	liveActCache.mu.Unlock()
}

// A sibling session (another chat in the same directory) is the newest
// transcript. A run must never display its text.
func TestRunLiveLineNeverBorrowsSiblingSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetLiveCache()
	defer resetLiveCache()
	const wd = "/fake/liveline-proj"
	dir := filepath.Join(home, ".claude", "projects", claudesrc.EncodePath(wd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	writeSession(t, dir, "own-session", "RUN-OWN-TEXT", now.Add(-time.Minute))
	writeSession(t, dir, "sibling-session", "SIBLING-TEXT", now.Add(-time.Second))

	cases := map[string]*agents.AgentRun{
		"session unknown":    {RunID: "r1", Project: "p", Phase: agents.Executing},
		"worktree, unknown":  {RunID: "r2", Project: "p", Phase: agents.Executing, WorktreeBranch: "agent/x"},
		"other-agent":        {RunID: "r3", Project: "p", Phase: agents.Executing, Agent: "codex", SessionID: "own-session"},
		"named account":      {RunID: "r4", Project: "p", Phase: agents.Executing, Account: "work", SessionID: "own-session"},
		"session not in dir": {RunID: "r5", Project: "p", Phase: agents.Executing, SessionID: "worktree-session"},
		"queued":             {RunID: "r6", Project: "p", Phase: agents.Queued, SessionID: "own-session"},
	}
	for name, r := range cases {
		resetLiveCache()
		if got := runLiveLine(r, wd); got != "" {
			t.Errorf("%s: live line = %q, want empty (no borrowed session)", name, got)
		}
	}

	// Known session: its own text, not the newer sibling's.
	resetLiveCache()
	own := &agents.AgentRun{RunID: "r7", Project: "p", Phase: agents.Executing, SessionID: "own-session"}
	got := runLiveLine(own, wd)
	if want := "RUN-OWN-TEXT"; !strings.Contains(got, want) || strings.Contains(got, "SIBLING") {
		t.Errorf("own session: live line = %q, want it to carry %q only", got, want)
	}
	// Path traversal in a session id is not a lookup.
	resetLiveCache()
	bad := &agents.AgentRun{RunID: "r8", Project: "p", Phase: agents.Executing, SessionID: "../own-session"}
	if got := runLiveLine(bad, wd); got != "" {
		t.Errorf("traversal id: %q", got)
	}
}

// A first-turn run that has just recorded its session (via the in-flight
// observer) shows ITS OWN line, for both an in-place and a worktree run,
// while a newer sibling's text in the same directory is still refused. The
// recorder writes once and cannot resurrect a killed run.
func TestInFlightRunRecordsSessionAndShowsOwnLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	resetLiveCache()
	defer resetLiveCache()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	proj, wt := "/fake/inflight-proj", "/fake/inflight-worktree"
	now := time.Now()
	for _, wd := range []string{proj, wt} {
		dir := filepath.Join(home, ".claude", "projects", claudesrc.EncodePath(wd))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeSession(t, dir, "sibling-"+filepath.Base(wd), "SIBLING-TEXT", now.Add(-time.Second))
		writeSession(t, dir, "own-"+filepath.Base(wd), "RUN-OWN-TEXT", now.Add(-time.Minute))
	}

	for name, c := range map[string]struct {
		dir      string
		isolated bool
	}{"in place": {proj, false}, "worktree": {wt, true}} {
		run := &agents.AgentRun{RunID: "run-" + filepath.Base(c.dir), Project: "p", Phase: agents.Executing}
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
		if got := runLiveLine(run, proj); got != "" {
			t.Fatalf("%s: before the session is known the line must be empty, got %q", name, got)
		}
		rec := sessionRecorder(store, run, c.dir, c.isolated)
		rec("own-" + filepath.Base(c.dir))
		rec("own-" + filepath.Base(c.dir)) // idempotent: no second write needed

		reloaded, _ := agents.LoadStore()
		got := reloaded.GetRun(run.RunID)
		if got == nil || got.SessionID != "own-"+filepath.Base(c.dir) {
			t.Fatalf("%s: session not persisted in flight: %+v", name, got)
		}
		resetLiveCache()
		line := runLiveLine(got, proj)
		if !strings.Contains(line, "RUN-OWN-TEXT") || strings.Contains(line, "SIBLING") {
			t.Errorf("%s: live line = %q, want the run's own text only", name, line)
		}
	}

	// A run killed by another process is not resurrected by a late observer.
	killed := &agents.AgentRun{RunID: "run-killed", Project: "p", Phase: agents.Executing}
	_ = store.PutRun(killed)
	other, _ := agents.LoadStore()
	k := *other.GetRun("run-killed")
	k.Phase = agents.Killed
	if err := other.PutRun(&k); err != nil {
		t.Fatal(err)
	}
	sessionRecorder(store, killed, proj, false)("late")
	again, _ := agents.LoadStore()
	if again.GetRun("run-killed").Phase != agents.Killed {
		t.Errorf("late session write resurrected a killed run")
	}
}
