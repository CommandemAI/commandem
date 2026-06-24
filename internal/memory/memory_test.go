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

func TestSearchCrossProjectRanking(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "beacon", Kind: KindFix, Text: "the flaky retry race was a missing mutex on the stdin queue"})
	mustAdd(t, Entry{Project: "polaris", Kind: KindNote, Text: "the menubar uses SwiftUI"})
	mustAdd(t, Entry{Project: "claimer", Kind: KindPattern, Text: "retry with exponential backoff for the network calls"})

	// Cross-project search (project="") -- the moat: surface a lesson from a
	// DIFFERENT repo. beacon + claimer match "retry"; the menubar note doesn't.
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
	if !projects["beacon"] || !projects["claimer"] {
		t.Errorf("cross-project search should surface beacon + claimer, got %v", projects)
	}
	if projects["polaris"] {
		t.Error("the menubar note has no term overlap and should not match")
	}
}

func TestSearchProjectScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "beacon", Text: "retry race fix"})
	mustAdd(t, Entry{Project: "claimer", Text: "retry backoff"})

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
