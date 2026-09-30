package main

import "testing"

// goalAndLastAssistantFrom is the shared extraction claude/codex/gemini/local
// all route through (mission 607 task 8) via a caller-supplied (Role, Text)
// accessor, since each provider's history type is a distinct struct from a
// distinct package. Test against a minimal local turn type -- the accessor
// itself is the only per-provider code, so pinning the extraction logic once
// here covers every provider's behavior.
type fakeTurn struct{ role, text string }

func TestGoalAndLastAssistantFrom(t *testing.T) {
	access := func(t fakeTurn) (string, string) { return t.role, t.text }

	t.Run("last real user message is the goal, last assistant reply is the tail", func(t *testing.T) {
		turns := []fakeTurn{
			{"user", "first ask"},
			{"assistant", "first answer"},
			{"user", "finish the policy migration"},
			{"assistant", "I moved the first three call sites"},
		}
		goal, tail := goalAndLastAssistantFrom(turns, access)
		if goal != "finish the policy migration" {
			t.Errorf("goal = %q", goal)
		}
		if tail != "I moved the first three call sites" {
			t.Errorf("tail = %q", tail)
		}
	})

	t.Run("a tool-result placeholder never becomes the goal", func(t *testing.T) {
		turns := []fakeTurn{
			{"user", "finish the policy migration"},
			{"assistant", "running the tests"},
			{"user", "[tool_result]"},
		}
		goal, _ := goalAndLastAssistantFrom(turns, access)
		if goal != "finish the policy migration" {
			t.Errorf("a bracketed tool-result placeholder must be skipped when hunting the goal, got %q", goal)
		}
	})

	t.Run("an auto-continue marker never becomes the goal", func(t *testing.T) {
		turns := []fakeTurn{
			{"user", "finish the policy migration"},
			{"assistant", "done with the first pass"},
			{"user", "⟳ Please continue where you left off."},
		}
		goal, _ := goalAndLastAssistantFrom(turns, access)
		if goal != "finish the policy migration" {
			t.Errorf("an auto-continue marker must be skipped when hunting the goal, got %q", goal)
		}
	})

	t.Run("empty input yields empty output, never a panic", func(t *testing.T) {
		goal, tail := goalAndLastAssistantFrom([]fakeTurn(nil), access)
		if goal != "" || tail != "" {
			t.Errorf("goal=%q tail=%q, want both empty", goal, tail)
		}
	})
}
