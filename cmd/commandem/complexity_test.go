package main

import (
	"encoding/json"
	"testing"
)

func TestClaudeHintForTier(t *testing.T) {
	cases := map[string]struct{ model, effort string }{
		"trivial":  {"haiku", "low"},
		"simple":   {"haiku", "low"},
		"moderate": {"sonnet", "medium"},
		"hard":     {"", ""}, // never suggest a downgrade for hard work
	}
	for tier, want := range cases {
		m, e := claudeHintForTier(tier)
		if m != want.model || e != want.effort {
			t.Errorf("tier %q = (%q,%q), want (%q,%q)", tier, m, e, want.model, want.effort)
		}
	}
	// The nudge only ever goes cheaper: no tier maps to opus/fable/high/xhigh/max.
	for _, tier := range []string{"trivial", "simple", "moderate", "hard"} {
		m, e := claudeHintForTier(tier)
		for _, heavy := range []string{"opus", "fable", "claude-fable-5", "high", "xhigh", "max"} {
			if m == heavy || e == heavy {
				t.Errorf("tier %q suggested a heavier setting %q", tier, heavy)
			}
		}
	}
}

func TestComplexityJSONCarriesDraftSpecificity(t *testing.T) {
	code, out := execVerb(t, "complexity", "--json", "--", "please fix the bug")
	if code != 0 {
		t.Fatalf("complexity exit = %d, output: %s", code, out)
	}
	var got struct {
		Vague             bool   `json:"vague"`
		SpecificityScore  int    `json:"specificity_score"`
		SpecificityReason string `json:"specificity_reason"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode output %q: %v", out, err)
	}
	if !got.Vague || got.SpecificityScore < 1 || got.SpecificityReason == "" {
		t.Fatalf("specificity = %+v, want a reasoned vague result", got)
	}
}
