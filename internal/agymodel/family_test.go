package agymodel

import "testing"

// Owner decision 2026-12-06: the Antigravity picker shows base names only,
// the effort control picks the exact catalog variant, a missing level falls
// back to the nearest offered one (disclosed by the caller), and no base name
// appears twice.
func TestAntigravityFamiliesMapBaseAndEffortToExactSelectors(t *testing.T) {
	models := []string{"claude-opus-5-5-low", "claude-opus-5-5-medium", "claude-opus-5-5-high", "gemini-4-pro", "gpt-6-high"}
	labels := map[string]string{
		"claude-opus-5-5-low": "Claude Opus 5.5 (Low)", "claude-opus-5-5-medium": "Claude Opus 5.5 (Medium)",
		"claude-opus-5-5-high": "Claude Opus 5.5 (High)", "gemini-4-pro": "Gemini 4 Pro", "gpt-6-high": "GPT 6 (High)",
	}
	families := AntigravityModelFamilies(models, labels)
	seen := map[string]bool{}
	for _, f := range families {
		if seen[f.Label] || seen[f.ID] {
			t.Fatalf("duplicate base name in the picker: %+v", families)
		}
		seen[f.Label], seen[f.ID] = true, true
	}
	if len(families) != 3 {
		t.Fatalf("want 3 base models (Opus, Gemini, GPT), got %+v", families)
	}
	opus := families[0]
	if opus.ID != "claude-opus-5-5" || opus.Label != "Claude Opus 5.5" {
		t.Fatalf("Opus base = %q / %q", opus.ID, opus.Label)
	}
	if c := opus.Choices["medium"]; c.Selector != "claude-opus-5-5-medium" || c.AppliedEffort != "medium" {
		t.Fatalf("Opus + medium must spawn claude-opus-5-5-medium, got %+v", c)
	}
	if c := opus.Choices["max"]; c.Selector != "claude-opus-5-5-high" || c.RequestedEffort != "max" || c.AppliedEffort != "high" {
		t.Fatalf("a missing level must fall back to the nearest offered one and say so: %+v", c)
	}
	gpt := families[2]
	if c := gpt.Choices["low"]; c.Selector != "gpt-6-high" || c.AppliedEffort != "high" {
		t.Fatalf("a single-variant model falls back to its only level: %+v", c)
	}
	if c := families[1].Choices["default"]; c.Selector != "gemini-4-pro" {
		t.Fatalf("a plain selector stays selectable: %+v", c)
	}
}
