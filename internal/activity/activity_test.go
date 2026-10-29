package activity

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TestCommitEventsFromRealRepo builds a tiny git repo and confirms commitEvents
// reads it: stable id, newest-first-friendly TS, subject as title.
func TestCommitEventsFromRealRepo(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@e.com")
	run("config", "user.name", "t")
	run("commit", "--allow-empty", "-q", "-m", "feat: first thing")
	run("commit", "--allow-empty", "-q", "-m", "fix: second thing")

	cfg := registry.ProjectConfig{Name: "demo", WorkingDir: dir}
	events := commitEvents([]registry.ProjectConfig{cfg}, 10)
	if len(events) != 2 {
		t.Fatalf("expected 2 commit events, got %d: %+v", len(events), events)
	}
	for _, e := range events {
		if e.Kind != KindCommit || e.Project != "demo" {
			t.Errorf("bad event: %+v", e)
		}
		if e.ID == "" || len(e.ID) < len("commit:demo:") {
			t.Errorf("expected a stable id, got %q", e.ID)
		}
		if e.TS.IsZero() {
			t.Errorf("expected a parsed commit timestamp, got zero for %q", e.Title)
		}
	}
	// A non-repo working dir yields no events (and no error).
	if got := commitEvents([]registry.ProjectConfig{{Name: "x", WorkingDir: t.TempDir()}}, 10); len(got) != 0 {
		t.Errorf("non-repo should yield no commit events, got %d", len(got))
	}
	// Regression: a "." (relative) working_dir must be SKIPPED, not run via
	// `git -C .` in commandem's own cwd -- which would pollute the feed with
	// unrelated commits (the real bug that surfaced on a "." registry entry).
	if got := commitEvents([]registry.ProjectConfig{{Name: "dot", WorkingDir: "."}}, 10); len(got) != 0 {
		t.Errorf("relative '.' working_dir must be skipped, got %d events", len(got))
	}
}

// TestGatherSortsNewestFirst confirms the merged feed is reverse-chron and
// capped. Uses commit events from two repos with a known ordering.
func TestGatherSortsNewestFirst(t *testing.T) {
	mk := func(name, msg string) registry.ProjectConfig {
		dir := t.TempDir()
		for _, args := range [][]string{
			{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
			{"commit", "--allow-empty", "-q", "-m", msg},
		} {
			c := exec.Command("git", append([]string{"-C", dir}, args...)...)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		return registry.ProjectConfig{Name: name, WorkingDir: dir}
	}
	a := mk("a", "older")
	b := mk("b", "newer")

	events := Gather([]registry.ProjectConfig{a, b}, 50)
	if len(events) < 2 {
		t.Fatalf("expected >=2 events, got %d", len(events))
	}
	for i := 1; i < len(events); i++ {
		if events[i-1].TS.Before(events[i].TS) {
			t.Errorf("feed not reverse-chron at %d: %s before %s", i, events[i-1].TS, events[i].TS)
		}
	}
	// Cap is honored.
	if capped := Gather([]registry.ProjectConfig{a, b}, 1); len(capped) != 1 {
		t.Errorf("limit=1 should cap to 1 event, got %d", len(capped))
	}
	_ = time.Now
}

// TestRunEventsVerifiedReceiptMarkedOK is the RED-before/GREEN-after proof
// for the committee-audit finding (Mission: m-6719091c): runEvents used to
// classify a receipt's OK strictly by `Reason == "done"`, so a "verified"
// receipt -- the AUTOPILOT_DONE sentinel's --verify-gated sibling, and the
// overwhelming majority of real finished runs (44.4% of receipts.jsonl vs
// 2.6% literal "done") -- was marked OK=false and therefore classified
// SignificanceAttention by ClassifySignificance, landing a successful run in
// the feed as something that needs the owner's attention. Before the fix
// (agents.ReceiptCompleted replacing the exact "done" match) this test
// failed with ok=false for the "verified" receipt.
func TestRunEventsVerifiedReceiptMarkedOK(t *testing.T) {
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", state)
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	writeReceipts(t, state, []map[string]any{
		{"project": "a", "kind": "autopilot", "reason": "verified", "finished_at": now},
		{"project": "a", "kind": "autopilot", "reason": "goal met", "finished_at": now.Add(time.Minute)},
		{"project": "a", "kind": "autopilot", "reason": "killed", "finished_at": now.Add(2 * time.Minute)},
	})
	events := runEvents(10)
	if len(events) != 3 {
		t.Fatalf("expected 3 run events, got %d: %+v", len(events), events)
	}
	want := map[string]bool{"autopilot verified": true, "autopilot goal met": true, "autopilot killed": false}
	for _, e := range events {
		if e.OK == nil {
			t.Fatalf("event %q missing OK", e.Title)
		}
		wantOK, known := want[e.Title]
		if !known {
			t.Fatalf("unexpected event title %q", e.Title)
		}
		if *e.OK != wantOK {
			t.Errorf("event %q: OK=%v, want %v", e.Title, *e.OK, wantOK)
		}
		sig := ClassifySignificance(e.Kind, e.Title, e.OK)
		wantSig := SignificanceFeature
		if !wantOK {
			wantSig = SignificanceAttention
		}
		if sig != wantSig {
			t.Errorf("event %q: significance=%q, want %q", e.Title, sig, wantSig)
		}
	}
}

// writeReceipts writes a synthetic receipts.jsonl under state (the
// COMMANDEM_HOME support dir), one JSON object per line, matching the shape
// agents.Receipt decodes.
func writeReceipts(t *testing.T, state string, lines []map[string]any) {
	t.Helper()
	f, err := os.Create(filepath.Join(state, "receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, line := range lines {
		if err := enc.Encode(line); err != nil {
			t.Fatal(err)
		}
	}
}
