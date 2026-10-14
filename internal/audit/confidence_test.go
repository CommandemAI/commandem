package audit

import (
	"errors"
	"strings"
	"testing"
)

// fakeScorer is a fake Querier standing in for a cheap/free-routed model:
// tests must never spend real tokens (CLAUDE.md's secrets/spend doctrine),
// so every confidence-pass test drives this instead of a real provider.
type fakeScorer struct {
	out string
	err error
}

func (f fakeScorer) Query(prompt string, maxTokens int) (string, error) { return f.out, f.err }

func TestSplitFindingsParsesNumberedList(t *testing.T) {
	raw := "1. Race in store\nevidence: unlocked map write\n2. Minor naming nit\n"
	got := SplitFindings(raw)
	if len(got) != 2 {
		t.Fatalf("SplitFindings = %v (want 2)", got)
	}
	if !strings.Contains(got[0], "Race in store") || !strings.Contains(got[0], "unlocked map write") {
		t.Errorf("finding 1 lost its evidence line: %q", got[0])
	}
	if !strings.Contains(got[1], "Minor naming nit") {
		t.Errorf("finding 2 = %q", got[1])
	}
}

func TestSplitFindingsNoSignificantFindingsIsEmpty(t *testing.T) {
	if got := SplitFindings("NO SIGNIFICANT FINDINGS"); len(got) != 0 {
		t.Errorf("sentinel must yield zero findings, got %v", got)
	}
	if got := SplitFindings("  \n\t"); len(got) != 0 {
		t.Errorf("blank input must yield zero findings, got %v", got)
	}
}

func TestSplitFindingsUnstructuredFallsBackToOneFinding(t *testing.T) {
	got := SplitFindings("the model just rambled with no numbered list")
	if len(got) != 1 {
		t.Fatalf("unstructured output should score as one finding, not be dropped: %v", got)
	}
}

// TestConfidencePromptRubric pins the false-positive rubric text so a
// future prompt edit can't silently loosen (or tighten) it without the
// diff showing -- the acceptance criterion from roadmap Mission 841.
func TestConfidencePromptRubric(t *testing.T) {
	p := ConfidencePrompt([]string{"1. some finding"})
	for _, want := range []string{
		"pre-existing", "linter or formatter", "inline ignore comment",
		"did not actually touch", "80 or above", "JSON only",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("confidence prompt rubric missing %q:\n%s", want, p)
		}
	}
}

// TestScoreFindingsHidesLowConfidenceAndCounts is the Mission-841
// acceptance test: a high-confidence real bug and a low-confidence
// stylistic nitpick must both survive scoring, but only the nitpick is
// marked Hidden, and the hidden count is reported -- never a silent drop.
func TestScoreFindingsHidesLowConfidenceAndCounts(t *testing.T) {
	findings := []string{"1. real race condition on shared map", "2. pre-existing style nit"}
	scorer := fakeScorer{out: "[92, 40]"}
	scored, hidden := ScoreFindings(scorer, "claude", findings, DefaultMinConfidence)
	if len(scored) != 2 {
		t.Fatalf("ScoreFindings must never drop a finding: got %d, want 2", len(scored))
	}
	if scored[0].Confidence != 92 || scored[0].Hidden {
		t.Errorf("high-confidence finding wrongly hidden or mis-scored: %+v", scored[0])
	}
	if scored[1].Confidence != 40 || !scored[1].Hidden {
		t.Errorf("low-confidence finding must be marked Hidden: %+v", scored[1])
	}
	if hidden != 1 {
		t.Errorf("hidden count = %d, want 1", hidden)
	}
}

// TestScoreFindingsMinConfidenceZeroShowsEverything matches the documented
// "--min-confidence 0 to show" escape hatch.
func TestScoreFindingsMinConfidenceZeroShowsEverything(t *testing.T) {
	findings := []string{"1. a", "2. b"}
	scorer := fakeScorer{out: "[10, 5]"}
	scored, hidden := ScoreFindings(scorer, "claude", findings, 0)
	for _, sf := range scored {
		if sf.Hidden {
			t.Errorf("--min-confidence 0 must show everything, got Hidden=%+v", sf)
		}
	}
	if hidden != 0 {
		t.Errorf("hidden = %d, want 0 at threshold 0", hidden)
	}
}

// TestScoreFindingsScorerFailureFailsOpen: a broken/unreachable scorer must
// never hide a finding -- it marks everything Unscored and visible instead
// of guessing, the same "fail open, disclose, never silently drop" shape
// the rest of the codebase holds (forge/hook posture, policy refusals).
func TestScoreFindingsScorerFailureFailsOpen(t *testing.T) {
	findings := []string{"1. a", "2. b"}
	for name, scorer := range map[string]Querier{
		"query error":    fakeScorer{err: errors.New("down")},
		"garbage output": fakeScorer{out: "not json at all"},
		"wrong count":    fakeScorer{out: "[90]"},
		"out of range":   fakeScorer{out: "[90, 150]"},
		"nil scorer":     nil,
	} {
		scored, hidden := ScoreFindings(scorer, "claude", findings, DefaultMinConfidence)
		if len(scored) != 2 {
			t.Fatalf("%s: must never drop findings, got %d", name, len(scored))
		}
		for _, sf := range scored {
			if sf.Hidden || !sf.Unscored {
				t.Errorf("%s: a scoring failure must fail open (Unscored, never Hidden): %+v", name, sf)
			}
		}
		if hidden != 0 {
			t.Errorf("%s: hidden = %d, want 0 on a scoring failure", name, hidden)
		}
	}
}

// TestApplyConfidenceAcrossPanelSkipsAbstainedJudges exercises the whole
// committee shape: an abstained judge contributes no findings, and the
// hidden count aggregates across every judge that did answer.
func TestApplyConfidenceAcrossPanelSkipsAbstainedJudges(t *testing.T) {
	verdicts := []Verdict{
		{Judge: "claude", Findings: "1. real bug\n2. pre-existing nit"},
		{Judge: "local", Err: "server down"},
		{Judge: "gemini", Findings: "NO SIGNIFICANT FINDINGS"},
	}
	scorer := fakeScorer{out: "[88, 30]"}
	scored, filtered := ApplyConfidence(verdicts, scorer, DefaultMinConfidence)
	if len(scored) != 2 {
		t.Fatalf("scored = %+v, want 2 findings (abstained + empty judges contribute none)", scored)
	}
	if filtered != 1 {
		t.Errorf("filtered_count = %d, want 1", filtered)
	}
	for _, sf := range scored {
		if sf.Judge != "claude" {
			t.Errorf("only claude answered with findings, got judge %q", sf.Judge)
		}
	}
}
