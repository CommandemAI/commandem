package activity

import (
	"os/exec"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/registry"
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
	// `git -C .` in polaris's own cwd -- which would pollute the feed with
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
