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
