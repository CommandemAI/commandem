package ownereye

import (
	"testing"
	"time"
)

// TestScoreNotificationBudget_OverBudgetFails is the RED-before/GREEN-after
// pair for the budget rule itself: a seeded bad case (far more board:status
// posts than any sane budget -- modeled on the real ~1,200 posts this
// Mission was triggered by) must fail; trimming the same event set under
// the budget must pass.
func TestScoreNotificationBudget_OverBudgetFails(t *testing.T) {
	now := time.Now()
	policies := map[string]KindPolicy{
		"board:status": {Action: "commandem board <project> --mark-read", Max24h: 10, Max7d: 40},
	}

	// RED: 50 status posts in the last 24h, all distinct bodies (so
	// repeat-collapsing cannot rescue this -- it's genuine volume, like the
	// real board.jsonl).
	var bad []NotificationEvent
	for i := 0; i < 50; i++ {
		bad = append(bad, NotificationEvent{
			Source: "board", Kind: "status", Project: "Commandem",
			Title: "status update " + time.Duration(i).String(),
			At:    now.Add(-time.Duration(i) * time.Minute),
		})
	}
	red := ScoreNotificationBudget(bad, now, policies)
	if red.Status != StatusFail {
		t.Fatalf("seeded over-budget board:status set did not fail: %+v", red)
	}
	if len(red.Findings) != 1 || red.Findings[0].Status != StatusFail {
		t.Fatalf("expected one failing finding for board:status, got %+v", red.Findings)
	}
	if red.Findings[0].Fix == "" {
		t.Fatalf("failing finding carries no fix: %+v", red.Findings[0])
	}

	// GREEN: same kind, 5 posts -- under both budgets.
	var good []NotificationEvent
	for i := 0; i < 5; i++ {
		good = append(good, NotificationEvent{
			Source: "board", Kind: "status", Project: "Commandem",
			Title: "status update " + time.Duration(i).String(),
			At:    now.Add(-time.Duration(i) * time.Minute),
		})
	}
	green := ScoreNotificationBudget(good, now, policies)
	if green.Status != StatusPass {
		t.Fatalf("under-budget board:status set did not pass: %+v", green)
	}
}

// TestScoreNotificationBudget_UnmappedKindFails proves an unmapped kind
// fails regardless of volume -- "every notification kind maps to a
// concrete action" is enforced even for a single occurrence.
func TestScoreNotificationBudget_UnmappedKindFails(t *testing.T) {
	now := time.Now()
	events := []NotificationEvent{
		{Source: "activity", Kind: "mystery_kind", Project: "Commandem", Title: "x", At: now},
	}
	got := ScoreNotificationBudget(events, now, map[string]KindPolicy{})
	if got.Status != StatusFail {
		t.Fatalf("unmapped kind did not fail: %+v", got)
	}
	if len(got.Findings) != 1 || got.Findings[0].Fix == "" {
		t.Fatalf("unmapped-kind finding carries no fix: %+v", got.Findings)
	}
}

// TestScoreNotificationBudget_CollapsesLiteralRepeats pins the "repeats
// collapsed" behavior on a synthetic burst: the SAME notification fired 10
// times (identical source/kind/project/title) collapses to one for budget
// purposes, while a genuinely distinct set of the same size does not.
func TestScoreNotificationBudget_CollapsesLiteralRepeats(t *testing.T) {
	now := time.Now()
	policies := map[string]KindPolicy{
		"inbox:killed": {Action: "commandem queue --receipts", Max24h: 3, Max7d: 10},
	}

	var repeated []NotificationEvent
	for i := 0; i < 10; i++ {
		repeated = append(repeated, NotificationEvent{
			Source: "inbox", Kind: "killed", Project: "Commandem",
			Title: "run xyz killed", // identical every time: a true repeat
			At:    now.Add(-time.Duration(i) * time.Minute),
		})
	}
	got := ScoreNotificationBudget(repeated, now, policies)
	if got.Status != StatusPass {
		t.Fatalf("10 literal repeats should collapse under budget 3, got %+v", got.Findings)
	}
	ev := got.Findings[0].Evidence
	if ev["raw_24h"] != 10 || ev["collapsed_24h"] != 1 {
		t.Fatalf("expected raw=10 collapsed=1, got %+v", ev)
	}

	var distinct []NotificationEvent
	for i := 0; i < 10; i++ {
		distinct = append(distinct, NotificationEvent{
			Source: "inbox", Kind: "killed", Project: "Commandem",
			Title: "run " + time.Duration(i).String() + " killed", // each distinct
			At:    now.Add(-time.Duration(i) * time.Minute),
		})
	}
	got2 := ScoreNotificationBudget(distinct, now, policies)
	if got2.Status != StatusFail {
		t.Fatalf("10 distinct killed runs should stay over budget 3 after collapsing, got %+v", got2)
	}
}
