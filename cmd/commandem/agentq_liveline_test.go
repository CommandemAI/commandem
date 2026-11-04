package main

import (
	"errors"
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

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A first-turn run that has just reported its session (via the in-flight
// observer) shows ITS OWN line, in place or in a worktree, while a newer
// sibling's text in the same directory is refused. The directories are REAL
// temp paths (t.TempDir is under the /var -> /private/var symlink on macOS)
// and the transcripts are keyed by the RESOLVED path, as Claude does. The
// persisted record keeps SessionID empty: only LiveSessionID is written.
func TestInFlightRunRecordsLiveSessionAndShowsOwnLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	resetLiveCache()
	defer resetLiveCache()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	proj, wt := t.TempDir(), t.TempDir() // unresolved spellings
	now := time.Now()
	for _, wd := range []string{proj, wt} {
		dir := filepath.Join(home, ".claude", "projects", claudesrc.EncodePath(mustResolve(t, wd)))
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
		id := "own-" + filepath.Base(c.dir)
		rec := sessionRecorder(store, run, c.dir, c.isolated, t.Logf)
		rec(id)
		rec(id) // idempotent

		waitFor(t, name+" live session persisted", func() bool {
			r, _ := agents.LoadStore()
			g := r.GetRun(run.RunID)
			return g != nil && g.LiveSessionID == id
		})
		reloaded, _ := agents.LoadStore()
		got := reloaded.GetRun(run.RunID)
		if got.SessionID != "" {
			t.Errorf("%s: SessionID = %q, must stay as on main (empty mid first turn)", name, got.SessionID)
		}
		if c.isolated && got.WorktreePath != mustResolve(t, c.dir) {
			t.Errorf("%s: WorktreePath = %q, want resolved %q", name, got.WorktreePath, mustResolve(t, c.dir))
		}
		resetLiveCache()
		line := runLiveLine(got, proj)
		if !strings.Contains(line, "RUN-OWN-TEXT") || strings.Contains(line, "SIBLING") {
			t.Errorf("%s: live line = %q, want the run's own text only", name, line)
		}
	}

	// A run killed by another process is not resurrected by a late write.
	killed := &agents.AgentRun{RunID: "run-killed", Project: "p", Phase: agents.Executing}
	_ = store.PutRun(killed)
	other, _ := agents.LoadStore()
	k := *other.GetRun("run-killed")
	k.Phase = agents.Killed
	if err := other.PutRun(&k); err != nil {
		t.Fatal(err)
	}
	if err := store.SetRunLiveSession("run-killed", "late", ""); !errors.Is(err, agents.ErrTerminalRun) {
		t.Errorf("late narrow write on a killed run: err = %v, want ErrTerminalRun", err)
	}
	again, _ := agents.LoadStore()
	if g := again.GetRun("run-killed"); g.Phase != agents.Killed || g.LiveSessionID != "" {
		t.Errorf("killed run changed: %+v", g)
	}
}

// The narrow write must not clobber a concurrent whole-record change.
func TestSetRunLiveSessionKeepsOtherFields(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "r", Project: "p", Phase: agents.Executing}
	_ = a.PutRun(run)
	b, _ := agents.LoadStore()
	cur := *b.GetRun("r")
	cur.Phase, cur.QuotaWindow = agents.WaitingQuota, "5h"
	_ = b.PutRun(&cur)
	if err := a.SetRunLiveSession("r", "sess", "/w"); err != nil { // a's memory is stale
		t.Fatal(err)
	}
	c, _ := agents.LoadStore()
	g := c.GetRun("r")
	if g.Phase != agents.WaitingQuota || g.QuotaWindow != "5h" || g.LiveSessionID != "sess" || g.WorktreePath != "/w" {
		t.Errorf("narrow write clobbered or lost fields: %+v", g)
	}
}

// Transcript text can carry secrets and terminal escapes; the live line goes
// to /api/queue and the terminal.
func TestLiveLineRedactsAndStripsControl(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetLiveCache()
	defer resetLiveCache()
	wd := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", claudesrc.EncodePath(mustResolve(t, wd)))
	_ = os.MkdirAll(dir, 0o755)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	writeSession(t, dir, "s", "token "+secret+" \\u001b[31mred\\u0007 end", time.Now())
	r := &agents.AgentRun{RunID: "r", Phase: agents.Executing, SessionID: "s"}
	line := runLiveLine(r, wd)
	if line == "" {
		t.Fatal("expected a line")
	}
	if strings.Contains(line, secret) {
		t.Errorf("secret leaked into live line: %q", line)
	}
	for _, c := range line {
		if c < 0x20 || c == 0x7f {
			t.Errorf("control character %q in live line %q", c, line)
		}
	}
}

func mustResolve(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
