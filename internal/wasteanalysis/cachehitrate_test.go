package wasteanalysis

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// cacheRow builds a session Row with a given turn count and cache-hit-rate
// shape: hitTokens come back as CacheRead, missTokens as fresh Input. Cost is
// priced at Sonnet like the real pipeline would for a Claude session.
func cacheRow(key string, turns int, hitTokens, missTokens int64) tokens.Row {
	usage := tokens.Usage{Input: missTokens, Output: 5_000, CacheRead: hitTokens}
	return tokens.Row{
		Key: key, Label: "label", Project: "p", Model: "Sonnet",
		Turns: turns, Usage: usage, CostUSD: tokens.Cost(usage, "Sonnet"),
	}
}

func TestEvaluateCacheHitRate_LowRateFlagged(t *testing.T) {
	// 10 turns, 5% hit rate: ideal is (9/11)=~81.8%, miles below the 50% floor
	// -> high confidence (well under the 25%-of-ideal threshold too).
	f, ok := evaluateCacheHitRate(cacheRow("p:1", 10, 5_000, 95_000))
	if !ok {
		t.Fatal("expected a 10-turn, 5% hit-rate session to be flagged")
	}
	if f.Kind != KindLowCacheHitRate {
		t.Fatalf("unexpected kind %q", f.Kind)
	}
	if f.Confidence != ConfidenceHigh {
		t.Fatalf("expected high confidence, got %s", f.Confidence)
	}
	if f.WastedUSD <= 0 {
		t.Fatalf("expected a positive wasted estimate, got %.4f", f.WastedUSD)
	}
	if f.CacheHitRate <= 0 || f.CacheHitRate >= 0.5 {
		t.Fatalf("unexpected cache hit rate %.4f", f.CacheHitRate)
	}
}

func TestEvaluateCacheHitRate_HealthyRateNotFlagged(t *testing.T) {
	// 15 turns, 85% hit rate: ideal is (14/16)=87.5%, well above the 50% floor
	// (43.75%). The "high hit rate must score clean" control.
	if _, ok := evaluateCacheHitRate(cacheRow("p:1", 15, 85_000, 15_000)); ok {
		t.Fatal("a healthy high cache-hit-rate session must not be flagged")
	}
}

func TestEvaluateCacheHitRate_PlausibleNotLowNotFlagged(t *testing.T) {
	// 4 turns, 35% hit rate: ideal is (3/5)=60%, floor is 30%. 35% clears the
	// floor -- "plausible, not actually low" must not false-positive.
	if _, ok := evaluateCacheHitRate(cacheRow("p:1", 4, 35_000, 65_000)); ok {
		t.Fatal("a plausible-but-not-low hit rate must not be flagged")
	}
}

func TestEvaluateCacheHitRate_InsufficientTurnsAbstains(t *testing.T) {
	// A session below minTurnsForCacheJudgment hasn't had the chance to build
	// up a cache yet; even a 0% hit rate must abstain, not flag.
	for _, turns := range []int{0, 1, 2, 3} {
		if _, ok := evaluateCacheHitRate(cacheRow("p:1", turns, 0, 100_000)); ok {
			t.Fatalf("turns=%d must abstain regardless of hit rate", turns)
		}
	}
}

func TestEvaluateCacheHitRate_NoUsageSkipped(t *testing.T) {
	row := tokens.Row{Key: "p:1", Label: "label", Project: "p", Model: "Sonnet", Turns: 10}
	if _, ok := evaluateCacheHitRate(row); ok {
		t.Fatal("a row with no recorded context usage must be skipped")
	}
}

func TestEvaluateCacheHitRate_MediumConfidenceBetweenQuarterAndHalf(t *testing.T) {
	// 8 turns: ideal is (7/9)=~77.8%, floor is ~38.9%, quarter-of-ideal is
	// ~19.4%. 30% sits between the two -> medium confidence.
	f, ok := evaluateCacheHitRate(cacheRow("p:1", 8, 30_000, 70_000))
	if !ok {
		t.Fatal("expected a flag")
	}
	if f.Confidence != ConfidenceMedium {
		t.Fatalf("expected medium confidence, got %s", f.Confidence)
	}
}

func TestAnalyze_IncludesBothDetectorKinds(t *testing.T) {
	rep := tokens.Report{BySession: []tokens.Row{
		cacheRow("p:a", 10, 5_000, 95_000),               // low cache hit rate -> flag
		row("p:b", "fix the typo in the readme", "Opus"), // model-tier overspend -> flag
	}}
	findings := Analyze(rep)
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings across both detectors, got %d", len(findings))
	}
	var sawTier, sawCache bool
	for _, f := range findings {
		switch f.Kind {
		case KindModelTierOverspend:
			sawTier = true
		case KindLowCacheHitRate:
			sawCache = true
		}
	}
	if !sawTier || !sawCache {
		t.Fatalf("expected both kinds present, got tier=%v cache=%v", sawTier, sawCache)
	}
}
