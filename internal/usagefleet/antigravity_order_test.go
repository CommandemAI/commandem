package usagefleet

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/tokens"
)

func TestFleetOrdersAntigravityBeforeGemini(t *testing.T) {
	rows := Fold(Inputs{Now: time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC)})
	agyIdx, gemIdx := -1, -1
	var gemSource string
	for i, r := range rows {
		if r.Provider == "antigravity" && agyIdx == -1 {
			agyIdx = i
		}
		if r.Provider == "gemini" && gemIdx == -1 {
			gemIdx = i
			gemSource = r.Source
		}
	}
	if agyIdx == -1 || gemIdx == -1 {
		t.Fatalf("expected both antigravity (%d) and gemini (%d) rows", agyIdx, gemIdx)
	}
	if agyIdx >= gemIdx {
		t.Fatalf("expected antigravity (%d) before gemini (%d)", agyIdx, gemIdx)
	}
	if strings.Contains(strings.ToLower(gemSource), "legacy") || !strings.Contains(gemSource, "separate from Antigravity") {
		t.Fatalf("expected gemini row source to name Gemini as separate from Antigravity and never legacy, got %q", gemSource)
	}
}

func TestAntigravityRowShowsObservedActivityAndLastLimitHit(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	summary := tokens.AntigravitySummary{
		Evidence:        "observed",
		Steps:           12,
		Conversations:   3,
		InputTokens:     45000,
		CacheReadTokens: 12000,
		OutputTokens:    8000,
	}

	active := AntigravityRow(AntigravityAccount{
		Name:    "work",
		Summary: summary,
		Limit: &agents.AntigravityLimit{
			LimitedAt: now.Add(-10 * time.Minute).Format(time.RFC3339),
			ResetsAt:  now.Add(20 * time.Minute).Format(time.RFC3339),
		},
	}, now)
	if active.Evidence != EvidenceReported {
		t.Fatalf("active limit: got evidence %q, want %q", active.Evidence, EvidenceReported)
	}
	for _, want := range []string{"quota reached", "observed today (not a quota)", "12 model steps", "45,000 input"} {
		if !strings.Contains(active.Source, want) {
			t.Fatalf("active limit source missing %q: %q", want, active.Source)
		}
	}

	past := AntigravityRow(AntigravityAccount{
		Name:    "work",
		Summary: summary,
		Limit: &agents.AntigravityLimit{
			LimitedAt: now.Add(-2 * time.Hour).Format(time.RFC3339),
			ResetsAt:  now.Add(-1 * time.Hour).Format(time.RFC3339),
		},
	}, now)
	if past.Evidence != EvidenceUnreported {
		t.Fatalf("past limit: got evidence %q, want %q", past.Evidence, EvidenceUnreported)
	}
	for _, want := range []string{"last recorded limit hit", "observed today (not a quota)", "12 model steps"} {
		if !strings.Contains(past.Source, want) {
			t.Fatalf("past limit source missing %q: %q", want, past.Source)
		}
	}
}
