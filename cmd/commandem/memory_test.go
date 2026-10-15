package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestBuildMemorySeed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// No memory yet -> empty seed (so a no-signal run leaves the prompt alone).
	if seed, n := buildMemorySeed("", "fix the flaky retry", 5); seed != "" || n != 0 {
		t.Errorf("empty store: seed=%q n=%d, want empty/0", seed, n)
	}

	if _, err := memory.Add(memory.Entry{
		Project: "beacon", Kind: memory.KindFix,
		Text: "the flaky retry race was a missing mutex on the stdin queue",
	}); err != nil {
		t.Fatal(err)
	}

	seed, n := buildMemorySeed("", "fix the flaky retry race", 5)
	if n != 1 {
		t.Fatalf("seed count = %d, want 1", n)
	}
	// The seed must carry the sibling project's lesson + name (the moat).
	if !strings.Contains(seed, "beacon") || !strings.Contains(seed, "missing mutex") {
		t.Errorf("seed missing the cross-project lesson:\n%s", seed)
	}
	// And frame it as advisory, not gospel.
	if !strings.Contains(strings.ToLower(seed), "other projects") {
		t.Errorf("seed should label the lessons as from other projects:\n%s", seed)
	}
}

func TestMemoryImportPrivacyFilterDropsIgnoredPathsAndCredentials(t *testing.T) {
	credential := "sk-" + "ant-" + "abcdefghijklmnopqrstuv"
	turns := []sessiongraph.ConvTurn{
		{Role: "user", Text: "keep this reusable provider lesson"},
		{Role: "user", Text: "read secrets.env before continuing"},
		{Role: "assistant", Text: "token=" + credential},
	}
	got := filterPrivateTurns(turns, []string{"secrets.env"})
	if len(got) != 1 || got[0].Text != turns[0].Text {
		t.Fatalf("private turn filter = %+v, want only safe turn", got)
	}
}

func TestParseImportEntriesRejectsCredentialBearingLesson(t *testing.T) {
	credential := "sk-" + "ant-" + "abcdefghijklmnopqrstuv"
	raw := `[
{"kind":"fix","text":"Keep this reusable fix","tags":["safe"]},
{"kind":"mistake","text":"The token was ` + credential + `","tags":["secret"]}
]`
	got := parseImportEntries(raw)
	if len(got) != 1 || got[0].Text != "Keep this reusable fix" {
		t.Fatalf("parsed imports = %+v, want only safe lesson", got)
	}
}

func TestMemoryImportKeyDeduplicatesAcrossProviderProfiles(t *testing.T) {
	first := memoryImportKey("Project", "Use one provider-neutral inventory")
	second := memoryImportKey("project", "  use  one provider-neutral inventory  ")
	if first != second {
		t.Fatalf("equivalent lesson keys differ: %q != %q", first, second)
	}
}

// TestStripEnvironmentPreambleRecoversTaskSection guards the actual root
// cause of the 2026-10-09 field incident: `commandem autopilot <project>
// "<goal>"` was invoked with a worker's FULL dispatch prompt (environment
// briefing + task) as the goal argument, and autoCapture stored it
// verbatim. stripEnvironmentPreamble must recover just the TASK(...)
// section when the briefing precedes it.
func TestStripEnvironmentPreambleRecoversTaskSection(t *testing.T) {
	goal := "ENVIRONMENT (read first): you are an unattended Codex worker in a throwaway git worktree. Do NOT `git commit`.\n\n" +
		"TASK (Mission 617 task 5: \"Add webhook reconciliation\"): implement exactly ONE bounded slice."
	got := stripEnvironmentPreamble(goal)
	if strings.Contains(got, "ENVIRONMENT (read first)") {
		t.Fatalf("stripEnvironmentPreamble left the briefing in place: %q", got)
	}
	if !strings.HasPrefix(got, "TASK (") {
		t.Fatalf("stripEnvironmentPreamble = %q, want it to start at the TASK marker", got)
	}
	if !strings.Contains(got, "Mission 617 task 5") {
		t.Fatalf("stripEnvironmentPreamble dropped the real task content: %q", got)
	}
}

// TestStripEnvironmentPreambleEmptyWhenNoTaskRecoverable covers a goal that
// is NOTHING but the sandbox briefing (no "TASK (" marker at all, as seen
// in one of the three Commandem entries removed from memory.jsonl) --
// there is no causal lesson to recover, so the result must be empty.
func TestStripEnvironmentPreambleEmptyWhenNoTaskRecoverable(t *testing.T) {
	goal := "ENVIRONMENT (read first): you are an unattended Codex worker in a throwaway git worktree of the Commandem repo. Do NOT `git commit`."
	if got := stripEnvironmentPreamble(goal); got != "" {
		t.Fatalf("stripEnvironmentPreamble(%q) = %q, want empty (no task to recover)", goal, got)
	}
}

// TestStripEnvironmentPreambleLeavesOrdinaryGoalsUntouched is the
// non-regression half: the overwhelming majority of autopilot goals are
// short, ordinary task descriptions and must pass through unchanged.
func TestStripEnvironmentPreambleLeavesOrdinaryGoalsUntouched(t *testing.T) {
	goal := "  fix the flaky retry in the queue drainer  "
	if got := stripEnvironmentPreamble(goal); got != "fix the flaky retry in the queue drainer" {
		t.Fatalf("stripEnvironmentPreamble(%q) = %q, want the trimmed goal unchanged", goal, got)
	}
}

// TestAutoCaptureSkipsPureEnvironmentBoilerplate is the end-to-end red/green
// case: before the fix, autoCapture stored the raw boilerplate goal as a
// memory entry (that's exactly how the three mem-* entries named in the
// 2026-10-09 incident were created). After the fix, a goal that is nothing
// but the sandbox briefing must record NOTHING.
func TestAutoCaptureSkipsPureEnvironmentBoilerplate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	goal := "ENVIRONMENT (read first): you are an unattended Codex worker in a throwaway git worktree of the Commandem repo. Do NOT `git commit`."
	autoCapture("Commandem", goal, "go test ./...", "did the work")

	all, err := memory.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if memory.IsEnvironmentPreamble(e.Text) {
			t.Fatalf("autoCapture stored environment-preamble boilerplate as a lesson: %q", e.Text)
		}
	}
	if len(all) != 0 {
		t.Fatalf("autoCapture recorded %d entr(ies) for a goal with no recoverable task content, want 0: %+v", len(all), all)
	}
}

// TestAutoCaptureStoresRecoveredTaskWhenBriefingPresent proves the fix
// keeps the useful half: a goal with a real TASK section after the
// briefing still becomes a lesson, just without the sandbox boilerplate.
func TestAutoCaptureStoresRecoveredTaskWhenBriefingPresent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	goal := "ENVIRONMENT (read first): you are an unattended Codex worker. Do NOT `git commit`.\n\n" +
		"TASK (Mission 615 task 3: \"Build a conflict inbox\"): implement a read-only view."
	autoCapture("Commandem", goal, "go test ./...", "added the read-only view")

	all, err := memory.All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("autoCapture recorded %d entr(ies), want exactly 1: %+v", len(all), all)
	}
	if memory.IsEnvironmentPreamble(all[0].Text) {
		t.Fatalf("captured lesson still leads with the sandbox briefing: %q", all[0].Text)
	}
	if !strings.Contains(all[0].Text, "Mission 615 task 3") {
		t.Fatalf("captured lesson lost the real task content: %q", all[0].Text)
	}
}
