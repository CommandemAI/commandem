package llm

import "testing"

type specificityEvalCase struct {
	prompt    string
	wantVague bool
	category  string // documentation only, not asserted
}

// The corpus: 13 genuinely vague drafts (pronoun/coding/research
// under-specification, per mission 556) and 13 genuinely fine ones (short-
// but-clear mechanical asks, and asks with real file/error/quantitative
// grounding). One case per side is a deliberately hard edge case, kept in
// to prove the floor below is a real gate and not tuned to 100%.
var specificityEvalCorpus = []specificityEvalCase{
	// --- vague: missing-antecedent pronoun ---
	{"it's broken, can you fix it?", true, "pronoun"},
	{"this doesn't work anymore", true, "pronoun"},
	{"why is it doing that", true, "pronoun"},
	{"help me with this", true, "pronoun"},
	{"something's wrong with the thing we discussed", true, "pronoun"},

	// --- vague: under-specified coding ask (no file/error context) ---
	{"please fix the bug", true, "coding"},
	{"there's an error, can you take a look", true, "coding"},
	{"the app is crashing, please fix", true, "coding"},

	// --- vague: under-specified research ask (no defined question) ---
	{"research this for me", true, "research"},
	{"can you look into that issue from earlier", true, "research"},
	{"look into that and get back to me", true, "research"},
	{"can you investigate the performance issue", true, "research"},

	// --- vague: deliberately hard (numeric filler wrongly reads as context) ---
	{"the deploy pipeline has been really flaky lately and I think it's related to the migration script but I'm not 100% sure", true, "hard-miss-expected"},

	// --- fine: short but genuinely clear/mechanical ---
	{"summarize the git log since v1.0.0", false, "clear-short"},
	{"what does resolveProject do in cmd/commandem/verbs.go", false, "clear-short"},
	{"rename the ackHash function to ackFingerprint across internal/rules and its callers", false, "clear-short"},

	// --- fine: coding ask WITH file/error/quoted context ---
	{"fix the nil pointer panic in internal/llm/complexity.go when EstimateComplexity receives an empty string", false, "grounded-coding"},
	{"add a --dry-run flag to commandem doctor, following the --check pattern in health.go", false, "grounded-coding"},
	{"the roadmap command panics with 'index out of range [556] with length 530' in cmd/commandem/roadmap.go, see the --set path", false, "grounded-coding"},
	{"write a unit test for parseIssueNumber that covers a malformed input like 'abc'", false, "grounded-coding"},
	{"the pre-commit hook fails with 'gofmt: exit status 1' on internal/llm/specificity.go, line 42 has a trailing tab", false, "grounded-coding"},
	{"add a --json flag to commandem status, following the pattern in health.go's --json output", false, "grounded-coding"},

	// --- fine: research ask WITH a defined question/scope ---
	{"research locally-run embedding models under 1GB that run well on Apple Silicon, and report throughput vs quality tradeoffs for at least 3 candidates", false, "grounded-research"},
	{"compare sqlite and json state files for the agents.json store: write throughput, crash-safety, and migration cost", false, "grounded-research"},
	{"investigate why the local model's grade cache leaks across HOME dirs in model_grades.json, per the EffectiveLocalTier test note", false, "grounded-research"},

	// --- fine: pronoun-heavy phrasing rescued by real context ---
	{"this test -- TestEstimateComplexityBands in internal/llm/complexity_test.go -- fails after the syscap refactor; can you fix it", false, "grounded-pronoun"},
}

// TestSpecificityEvalScore scores EstimateSpecificity against the labelled
// corpus and asserts a real accuracy floor -- this is the gate mission 556
// requires before the classifier is trusted to nudge anyone. 80%, not 90%
// like EstimateComplexity's tier eval: this is a strict binary judgment over
// an inherently softer call than a 4-band tier estimate with tolerance
// ranges, and a false positive here costs nothing (dismissable nudge, never
// blocks Send) -- so a lower but still real floor is the honest bar. One
// corpus case is a known-hard miss (see "hard-miss-expected" above), kept in
// deliberately so the floor is a genuine gate, not tuned to a hollow 100%.
func TestSpecificityEvalScore(t *testing.T) {
	correct := 0
	for _, c := range specificityEvalCorpus {
		got := EstimateSpecificity(c.prompt)
		if got.Vague == c.wantVague {
			correct++
		} else {
			t.Logf("MISS [%s] want vague=%v got vague=%v (score %d, %q)  %q",
				c.category, c.wantVague, got.Vague, got.Score, got.Reason, c.prompt)
		}
	}
	pct := 100 * correct / len(specificityEvalCorpus)
	t.Logf("SCORE: %d/%d correct (%d%%)", correct, len(specificityEvalCorpus), pct)
	if pct < 80 {
		t.Errorf("accuracy %d%% below the 80%% floor", pct)
	}
}
