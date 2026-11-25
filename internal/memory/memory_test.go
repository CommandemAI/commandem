package memory

import (
	"testing"
	"time"
)

func mustAdd(t *testing.T, e Entry) {
	t.Helper()
	if _, err := Add(e); err != nil {
		t.Fatalf("Add(%+v): %v", e, err)
	}
}

func TestAddAndAll(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "polaris", Kind: KindFix, Text: "fixed the flaky retry"})
	mustAdd(t, Entry{Project: "beacon", Text: "use rumps for the menubar"})

	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("All = %d entries, want 2", len(all))
	}
	if all[0].ID == "" || all[0].CreatedAt.IsZero() {
		t.Error("Add should assign an id + timestamp")
	}
	if all[1].Kind != KindNote {
		t.Errorf("default kind = %q, want note", all[1].Kind)
	}
	if all[1].Source != "manual" {
		t.Errorf("default source = %q, want manual", all[1].Source)
	}
}

func TestAddEmptyTextErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := Add(Entry{Project: "x", Text: "   "}); err == nil {
		t.Error("empty/whitespace text should error")
	}
}

// TestAddRejectsEnvironmentPreamble guards the 2026-10-09 field incident:
// an unattended-worker sandbox-briefing preamble (Codex/Claude worker
// boilerplate) ended up stored as a "lesson" via autopilot's auto-capture.
// Add is the single choke point every caller funnels through (post-commit,
// remember, --import, autoCapture), so the backstop belongs here -- no
// future caller can reintroduce the bug.
func TestAddRejectsEnvironmentPreamble(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	boilerplate := "ENVIRONMENT (read first): you are an unattended Codex worker in a throwaway git worktree of the Commandem repo."
	if _, err := Add(Entry{Project: "Commandem", Source: "autopilot", Text: boilerplate}); err == nil {
		t.Error("Add should reject text that is the environment/sandbox briefing boilerplate")
	}
	// A leading/trailing-whitespace variant must be caught too (Add trims
	// before checking elsewhere, but the guard itself must not rely on
	// exact alignment).
	if _, err := Add(Entry{Project: "Commandem", Text: "  " + boilerplate + "  "}); err == nil {
		t.Error("Add should reject the boilerplate even with surrounding whitespace")
	}
	// A real lesson that merely MENTIONS the phrase mid-sentence (not as a
	// leading preamble) must still be captured -- this is a prefix guard,
	// not a content ban.
	if _, err := Add(Entry{Project: "Commandem", Text: "fixed a bug where the ENVIRONMENT (read first) preamble leaked into memory"}); err != nil {
		t.Errorf("Add should not reject an ordinary lesson that merely discusses the preamble: %v", err)
	}
}

func TestIsEnvironmentPreamble(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"ENVIRONMENT (read first): you are an unattended Codex worker...", true},
		{"  ENVIRONMENT (read first): You are running UNATTENDED...", true},
		{"fixed the flaky retry", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsEnvironmentPreamble(c.text); got != c.want {
			t.Errorf("IsEnvironmentPreamble(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestSearchCrossProjectRanking(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "beacon", Kind: KindFix, Text: "the flaky retry race was a missing mutex on the stdin queue"})
	mustAdd(t, Entry{Project: "polaris", Kind: KindNote, Text: "the menubar uses SwiftUI"})
	mustAdd(t, Entry{Project: "climber", Kind: KindPattern, Text: "retry with exponential backoff for the network calls"})

	// Cross-project search (project="") -- the moat: surface a lesson from a
	// DIFFERENT repo. beacon + climber match "retry"; the menubar note doesn't.
	res, err := Search("flaky retry race", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 {
		t.Fatal("expected matches for 'retry'")
	}
	if res[0].Project != "beacon" {
		t.Errorf("top result project = %q, want beacon (most term overlap)", res[0].Project)
	}
	projects := map[string]bool{}
	for _, r := range res {
		projects[r.Project] = true
	}
	if !projects["beacon"] || !projects["climber"] {
		t.Errorf("cross-project search should surface beacon + climber, got %v", projects)
	}
	if projects["polaris"] {
		t.Error("the menubar note has no term overlap and should not match")
	}
}

func TestSearchProjectScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "beacon", Text: "retry race fix"})
	mustAdd(t, Entry{Project: "climber", Text: "retry backoff"})

	res, err := Search("retry", "beacon", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("scoped search = %d, want 1", len(res))
	}
	if res[0].Project != "beacon" {
		t.Errorf("project-scoped search returned %q, want only beacon", res[0].Project)
	}
}

func TestSearchRecencyTiebreak(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "a", Text: "deadlock in the worker pool", CreatedAt: time.Now().AddDate(0, 0, -80)})
	mustAdd(t, Entry{Project: "b", Text: "deadlock in the worker pool", CreatedAt: time.Now()})

	res, _ := Search("deadlock worker pool", "", 10)
	if len(res) != 2 {
		t.Fatalf("want 2, got %d", len(res))
	}
	if res[0].Project != "b" {
		t.Errorf("on equal term overlap the recent entry should rank first, got %q", res[0].Project)
	}
}

func TestSearchNoMatches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "a", Text: "something unrelated"})
	if res, _ := Search("zzz nonexistent", "", 10); len(res) != 0 {
		t.Errorf("no-overlap query should return nothing, got %d", len(res))
	}
}

// TopForProject backs the managed CLAUDE.md block's per-project lessons
// section (brief C1): project-scoped, newest first, capped.
func TestRecent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Empty store -> empty, no error.
	if none, err := Recent(6); err != nil || len(none) != 0 {
		t.Fatalf("empty store: len=%d err=%v", len(none), err)
	}

	base := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	mustAdd(t, Entry{Project: "alpha", Text: "oldest", CreatedAt: base})
	mustAdd(t, Entry{Project: "beta", Text: "middle", CreatedAt: base.Add(2 * time.Hour)})
	mustAdd(t, Entry{Project: "gamma", Text: "newest", CreatedAt: base.Add(4 * time.Hour)})

	// Cross-project, newest first.
	got, err := Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0].Text != "newest" || got[1].Text != "middle" || got[2].Text != "oldest" {
		t.Errorf("order = %q / %q / %q, want newest/middle/oldest", got[0].Text, got[1].Text, got[2].Text)
	}

	// Cap applies.
	capped, err := Recent(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(capped) != 2 || capped[0].Text != "newest" || capped[1].Text != "middle" {
		t.Errorf("capped = %+v, want [newest middle]", capped)
	}
}

func TestTopForProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	mustAdd(t, Entry{Project: "alpha", Text: "l1 oldest", CreatedAt: base})
	mustAdd(t, Entry{Project: "alpha", Text: "l2", CreatedAt: base.Add(1 * time.Hour)})
	mustAdd(t, Entry{Project: "beta", Text: "foreign", CreatedAt: base.Add(2 * time.Hour)})
	mustAdd(t, Entry{Project: "Alpha", Text: "l3 case-folded", CreatedAt: base.Add(3 * time.Hour)})
	mustAdd(t, Entry{Project: "alpha", Text: "l4 newest", CreatedAt: base.Add(4 * time.Hour)})

	got, err := TopForProject("alpha", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3 (cap)", len(got))
	}
	// Newest first, project-scoped (EqualFold), the oldest crowded out.
	if got[0].Text != "l4 newest" || got[1].Text != "l3 case-folded" || got[2].Text != "l2" {
		t.Errorf("order = %q / %q / %q", got[0].Text, got[1].Text, got[2].Text)
	}
	for _, e := range got {
		if e.Text == "foreign" {
			t.Error("foreign project's entry leaked in")
		}
	}

	// Empty store / unknown project -> empty, no error.
	if none, err := TopForProject("nobody", 3); err != nil || len(none) != 0 {
		t.Errorf("unknown project: len=%d err=%v", len(none), err)
	}
}
