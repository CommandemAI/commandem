package wasteanalysis

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// row is a test helper building a session Row with a cost priced at its actual
// family (as tokens.Build does for a single-family session), so WastedUSD comes
// out realistic.
func row(key, label, family string) tokens.Row {
	usage := tokens.Usage{Input: 50_000, Output: 10_000, CacheRead: 400_000}
	return tokens.Row{
		Key: key, Label: label, Project: "p", Model: family,
		Turns: 3, Usage: usage, CostUSD: tokens.Cost(usage, family),
	}
}

func TestEvaluateSession_OverspendFlagged(t *testing.T) {
	// A trivial task ("fix the typo") actually run on Opus: must flag, expect
	// Haiku, gap 2 -> high confidence, positive wasted estimate.
	f, ok := evaluateSession(row("p:1", "fix the typo in the readme", "Opus"))
	if !ok {
		t.Fatal("expected a trivial-on-Opus session to be flagged")
	}
	if f.ActualModel != "Opus" || f.ExpectedModel != "Haiku" {
		t.Fatalf("expected Opus->Haiku, got %s->%s", f.ActualModel, f.ExpectedModel)
	}
	if f.Confidence != ConfidenceHigh {
		t.Fatalf("gap-2 overspend should be high confidence, got %s", f.Confidence)
	}
	if f.WastedUSD <= 0 {
		t.Fatalf("expected a positive wasted estimate, got %.4f", f.WastedUSD)
	}
	if f.Kind != KindModelTierOverspend {
		t.Fatalf("unexpected kind %q", f.Kind)
	}
}

func TestEvaluateSession_MatchedNotFlagged(t *testing.T) {
	// A hard diagnosis/refactor run on Opus is the model it warranted: no flag.
	if _, ok := evaluateSession(row("p:1", "refactor the snapshot pipeline to cache per-source results", "Opus")); ok {
		t.Fatal("a hard task on Opus must not be flagged (it matches)")
	}
}

// TestEvaluateSession_UnderspendNotFlagged is the key discrimination test: waste
// is OVERSPEND only. A hard task run on a CHEAP model is underspend, and a
// detector that flagged any tier mismatch -- or that inverted the comparison --
// would wrongly flag it. The correct result is NO flag.
func TestEvaluateSession_UnderspendNotFlagged(t *testing.T) {
	for _, label := range []string{
		"debug the deadlock in the queue store",
		"optimize the startup time, it takes 3 seconds to first paint",
	} {
		if _, ok := evaluateSession(row("p:1", label, "Haiku")); ok {
			t.Fatalf("a hard task on Haiku is underspend and must NOT flag: %q", label)
		}
		if _, ok := evaluateSession(row("p:1", label, "Sonnet")); ok {
			t.Fatalf("a hard task on Sonnet is underspend and must NOT flag: %q", label)
		}
	}
}

func TestEvaluateSession_UnknownFamilySkipped(t *testing.T) {
	for _, fam := range []string{"Other", "", "gpt-4o"} {
		if _, ok := evaluateSession(row("p:1", "fix the typo in the readme", fam)); ok {
			t.Fatalf("a non-rankable family %q must be skipped, not flagged", fam)
		}
	}
}

func TestEvaluateSession_ShortLabelSkipped(t *testing.T) {
	// A bare session-id stub (tokens.Build's fallback when there is no title)
	// carries no judgeable task text and must be skipped even on Opus.
	for _, label := range []string{"a7ecfd87", "", "   ", "summarize"} {
		if _, ok := evaluateSession(row("p:1", label, "Opus")); ok {
			t.Fatalf("a sub-%d-word label %q must be skipped, not flagged", minTaskWords, label)
		}
	}
}

func TestEvaluateSession_Gap1MediumConfidence(t *testing.T) {
	// Trivial task on Sonnet: expect Haiku, gap 1 -> medium confidence.
	f, ok := evaluateSession(row("p:1", "rename foo to bar", "Sonnet"))
	if !ok {
		t.Fatal("trivial-on-Sonnet should flag")
	}
	if f.Confidence != ConfidenceMedium {
		t.Fatalf("gap-1 overspend should be medium confidence, got %s", f.Confidence)
	}
}

func TestAnalyze_SortsByWastedDescAndSkips(t *testing.T) {
	rep := tokens.Report{BySession: []tokens.Row{
		row("p:a", "rename foo to bar", "Sonnet"),              // flag, small waste (gap 1)
		row("p:b", "fix the typo in the readme", "Opus"),       // flag, bigger waste (gap 2)
		row("p:c", "refactor the queue for a race", "Opus"),    // match -> skipped
		row("p:d", "add a --json flag to the status", "Other"), // unknown -> skipped
	}}
	findings := Analyze(rep)
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings, got %d", len(findings))
	}
	if findings[0].WastedUSD < findings[1].WastedUSD {
		t.Fatalf("findings must be sorted by wasted desc: %.4f then %.4f", findings[0].WastedUSD, findings[1].WastedUSD)
	}
	// The gap-2 Opus session should be the most wasteful, first.
	if findings[0].SessionKey != "p:b" {
		t.Fatalf("expected the Opus overspend first, got %s", findings[0].SessionKey)
	}
}

// TestEvaluateSession_WastedClampedAtZero covers the defensive clamp the
// package doc documents: row.CostUSD is the session's REAL (possibly
// mixed-model) cost, not tokens.Cost(row.Usage, row.Model), so repricing at
// the warranted family can legitimately come out above the real cost. The
// estimate must floor at zero rather than report negative "waste".
func TestEvaluateSession_WastedClampedAtZero(t *testing.T) {
	r := row("p:1", "fix the typo in the readme", "Opus")
	r.CostUSD = 0.01 // far below tokens.Cost(r.Usage, "Haiku")
	f, ok := evaluateSession(r)
	if !ok {
		t.Fatal("expected a flag")
	}
	if f.WastedUSD != 0 {
		t.Fatalf("expected WastedUSD clamped to 0, got %v", f.WastedUSD)
	}
}

func TestClaudeFamilyRank_EdgeCases(t *testing.T) {
	cases := map[string]int{
		"Haiku": 1, "Sonnet": 2, "Opus": 3,
		"":       0,
		"Other":  0,
		"gpt-4o": 0,
		"haiku":  0, // case-sensitive: lowercase does not match
	}
	for in, want := range cases {
		if got := claudeFamilyRank(in); got != want {
			t.Errorf("claudeFamilyRank(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFamilyForQuality_EdgeCases(t *testing.T) {
	cases := map[string]string{
		"low": "Haiku", "LOW": "Haiku", "Low": "Haiku",
		"medium": "Sonnet", "MEDIUM": "Sonnet",
		"high": "Opus", "": "Opus", "unknown": "Opus",
		" low": "Opus", // leading whitespace is not trimmed, so this falls to the default
	}
	for in, want := range cases {
		if got := familyForQuality(in); got != want {
			t.Errorf("familyForQuality(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLooksLikeNonTask_EdgeCases(t *testing.T) {
	cases := map[string]bool{
		"":             false,
		"   ":          false,
		"fix the typo": false,
		"--- Continuing From Previous Session ebd7 ---\nkeep going on the refactor": true,
		"<system-reminder>hello</system-reminder>":                                  true,
		"<a>": true, // minimal tag: "<" + [a-z] + an immediate "[ >\n]" terminator
	}
	for in, want := range cases {
		if got := looksLikeNonTask(in); got != want {
			t.Errorf("looksLikeNonTask(%q) = %v, want %v", in, got, want)
		}
	}
}
