package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestParseSeedMissions(t *testing.T) {
	out := "1. Fix the failing race condition test\n" +
		"- Add caching to the query path\n" +
		"* Document the new --json flag\n" +
		"Fix the failing race condition test\n" + // dup -> dropped
		"\n" +
		"Wire up the retry backoff\n"
	got := parseSeedMissions(out)
	if len(got) != 4 {
		t.Fatalf("want 4 phases (dedup + strip), got %d: %+v", len(got), got)
	}
	if got[0].Title != "Fix the failing race condition test" {
		t.Errorf("phase 0 title = %q (bullet not stripped?)", got[0].Title)
	}
	// Workflow statuses: first now, second next, rest later.
	wantStatus := []string{"now", "next", "later", "later"}
	for i, w := range wantStatus {
		if got[i].Status != w {
			t.Errorf("phase %d status = %q, want %q", i, got[i].Status, w)
		}
	}
}

func TestParseSeedMissionsCapsAtFive(t *testing.T) {
	out := "one alpha\ntwo beta\nthree gamma\nfour delta\nfive epsilon\nsix zeta\nseven eta\n"
	if got := parseSeedMissions(out); len(got) != 5 {
		t.Errorf("want cap 5, got %d", len(got))
	}
}

func TestHeuristicMissionsUsesFirstUserGoal(t *testing.T) {
	turns := []claude.Turn{
		{Role: "assistant", Text: "Hi, how can I help?"},
		{Role: "user", Text: "Add retry with backoff to the HTTP client"},
		{Role: "assistant", Text: "Sure, doing that now."},
	}
	got := heuristicMissions(turns)
	if len(got) != 1 {
		t.Fatalf("want 1 heuristic phase, got %d", len(got))
	}
	if got[0].Status != "now" {
		t.Errorf("heuristic phase status = %q, want now", got[0].Status)
	}
	if got[0].Title != "Add retry with backoff to the HTTP client" {
		t.Errorf("heuristic goal = %q", got[0].Title)
	}
}

// A user turn that is ONLY a tool-result placeholder must be skipped (cleaned to
// empty), so the goal comes from real prose, not "[tool_result]".
func TestHeuristicMissionsSkipsPlaceholderTurns(t *testing.T) {
	turns := []claude.Turn{
		{Role: "user", Text: "[tool_result]"},
		{Role: "user", Text: "[tool_use: Bash]"},
		{Role: "user", Text: "Refactor the parser to be table-driven"},
	}
	got := heuristicMissions(turns)
	if len(got) != 1 || got[0].Title != "Refactor the parser to be table-driven" {
		t.Fatalf("placeholder turns not skipped: %+v", got)
	}
}

func TestHeuristicMissionsEmptyWhenNoUser(t *testing.T) {
	turns := []claude.Turn{{Role: "assistant", Text: "just me talking"}}
	if got := heuristicMissions(turns); got != nil {
		t.Errorf("want nil when no user turn, got %+v", got)
	}
}
