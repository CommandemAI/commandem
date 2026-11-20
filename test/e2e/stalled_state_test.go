package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedIdleSession writes a transcript whose newest turn is the AGENT speaking
// `tail`, stamped far enough in the past to clear the tiered stall window. The
// timestamps are relative to now on purpose: the stall band is measured against
// wall time, so a fixed date would silently age past stallMaxAge and stop
// exercising the branch.
func (c *cli) seedIdleSession(workingDir, id, tail string) {
	c.t.Helper()
	enc := nonAlnum.ReplaceAllString(workingDir, "-")
	dir := filepath.Join(c.home, ".claude", "projects", enc)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	goalAt := time.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339)
	replyAt := time.Now().Add(-4 * time.Hour).UTC().Format(time.RFC3339)
	esc := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	lines := []string{
		`{"type":"user","cwd":"` + workingDir + `","timestamp":"` + goalAt + `","uuid":"u1","message":{"role":"user","content":"finish the policy migration"}}`,
		`{"type":"assistant","timestamp":"` + replyAt + `","uuid":"a1","message":{"role":"assistant","model":"claude-sonnet-5","content":[{"type":"text","text":` + esc(tail) + `}]}}`,
	}
	path := filepath.Join(dir, id+".jsonl")
	writeF(c.t, path, strings.Join(lines, "\n")+"\n")
	// Backdate the file to the turn it claims. claude.Fetch reads LastActivity
	// from the transcript's MTIME (a stat-only hot path), so a fixture written
	// "now" reads as a session active this instant -- below the stall parse
	// floor, tail never stamped, every state parked. The mtime IS the idle
	// clock, so a 4h-idle session must have a 4h-old file.
	idleSince := time.Now().Add(-4 * time.Hour)
	if err := os.Chtimes(path, idleSince, idleSince); err != nil {
		c.t.Fatal(err)
	}
}

// stalledStateFor runs `stalled --json` and returns the state recorded for a
// project, or "" when the project is absent from the list (i.e. parked).
func (c *cli) stalledStateFor(project string) string {
	c.t.Helper()
	out, stderr, code := c.run("stalled", "--json")
	if code != 0 {
		c.t.Fatalf("stalled --json exited %d: %s", code, stderr)
	}
	var payload struct {
		Stalled []struct {
			Project string `json:"project"`
			State   string `json:"state"`
		} `json:"stalled"`
		Sessions []struct {
			Project string `json:"project"`
			State   string `json:"state"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		c.t.Fatalf("stalled --json is not an object: %v\n%s", err, out)
	}
	rows := payload.Stalled
	if len(rows) == 0 {
		rows = payload.Sessions
	}
	for _, r := range rows {
		if r.Project == project {
			return r.State
		}
	}
	return ""
}

// TestStalledStateIdleAfterReply is the e2e half of slice 2: the REAL binary,
// reading a REAL transcript, must call a plain mid-task statement
// idle_after_reply -- the case the old boolean classified parked, which is why
// auto-continue could never see the sessions it exists to un-stick.
func TestStalledStateIdleAfterReply(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("idler")
	c.seedIdleSession(dir, "sess-idle", "I moved the first three call sites onto the new matcher and the package still builds.")

	if got := c.stalledStateFor("idler"); got != "idle_after_reply" {
		t.Fatalf("state = %q, want idle_after_reply", got)
	}
}

// TestStalledStateOptionsFenceParks is the negative half, and the one that
// matters for trust: a tail handing a DECISION back to the user must never be
// flagged, because nudging it would answer on the user's behalf.
func TestStalledStateOptionsFenceParks(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("asker")
	c.seedIdleSession(dir, "sess-ask", "Which order should I take these in?\n\n```options\nTests first\nRefactor first\n```")

	if got := c.stalledStateFor("asker"); got != "" {
		t.Fatalf("a tail ending in an options fence must be parked (absent from stalled), got state %q", got)
	}
}

// TestWaitingSignalStatusBuckets is the e2e half of the "Waiting on you"
// decision (2026-11-19): through the REAL binary and a REAL transcript, a
// finished reply that asks nothing is NOT in attention_projects (it is a quiet
// your-turn), while a reply ending in a question or an options fence IS.
func TestWaitingSignalStatusBuckets(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.seedIdleSession(c.gitRepo("finished"), "sess-fin", "I moved the call sites onto the new matcher; the package builds and the tests pass.")
	c.seedIdleSession(c.gitRepo("asks-q"), "sess-q", "Both paths work. Which order should I take these in?")
	c.seedIdleSession(c.gitRepo("asks-opt"), "sess-o", "Pick one:\n\n```options\nTests first\nRefactor first\n```")

	out, stderr, code := c.run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json exited %d: %s", code, stderr)
	}
	var decoded struct {
		Summary struct {
			AttentionProjects []string `json:"attention_projects"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	in := map[string]bool{}
	for _, n := range decoded.Summary.AttentionProjects {
		in[n] = true
	}
	if in["finished"] {
		t.Errorf("a finished reply must not be attention: %v", decoded.Summary.AttentionProjects)
	}
	for _, n := range []string{"asks-q", "asks-opt"} {
		if !in[n] {
			t.Errorf("%s asks the owner and must be attention: %v", n, decoded.Summary.AttentionProjects)
		}
	}
	text, _, _ := c.run("status")
	if strings.Contains(text, "Needs attention") || !strings.Contains(text, "Waiting on you (") {
		t.Errorf("status heading must read 'Waiting on you (N):', got:\n%s", text)
	}
}
