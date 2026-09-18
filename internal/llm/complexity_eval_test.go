package llm

import "testing"

// evalCase is one labeled prompt: realistic messages a user actually types,
// labeled with the tier band they should land in. min/max express tolerance
// (some prompts are legitimately borderline); a case where min==max demands
// the exact tier.
type evalCase struct {
	prompt   string
	min, max string // acceptable tier range on the trivial<simple<moderate<hard scale
}

func tierRank(t string) int {
	switch t {
	case "trivial":
		return 0
	case "simple":
		return 1
	case "moderate":
		return 2
	default:
		return 3
	}
}

// The corpus. Sources: real messages from this project's own sessions (bug
// reports, feature asks) plus canonical simple/mechanical asks.
var evalCorpus = []evalCase{
	{"fix the typo in README", "trivial", "trivial"},
	{"add a label", "simple", "simple"},
	{"refactor concurrency with tests", "hard", "hard"},
	// --- genuinely cheap: mechanical transforms, lookups, one-liners ---
	{"fix the typo in the readme", "trivial", "simple"},
	{"rename foo to bar", "trivial", "simple"},
	{"bump the version to 1.2.0", "trivial", "simple"},
	{"summarize this diff", "trivial", "simple"},
	{"reformat this file", "trivial", "simple"},
	{"capitalize the section headers", "trivial", "simple"},
	{"list the files in the registry package", "trivial", "simple"},
	{"translate this comment to english", "trivial", "simple"},
	{"what does this flag do", "trivial", "simple"},
	{"reword the error message to be friendlier", "trivial", "simple"},

	// --- moderate: a contained feature or edit, one file or one concern ---
	{"add a --json flag to the status command", "simple", "moderate"},
	{"write a unit test for parseIssueNumber", "simple", "moderate"},
	{"add a confirmation prompt before deleting a project", "simple", "moderate"},
	{"update the install docs and add a homebrew section", "simple", "moderate"},
	{"add a keyboard shortcut for toggling the sidebar", "simple", "moderate"},
	{"the button label should say Dismiss instead of Ack", "trivial", "moderate"},

	// --- hard: diagnosis / bug reports (something behaves wrong; root-cause work) ---
	{"all i did is change the model in commandem and this caused the chat session to reload and a massive amount of app lag. also, commandem incorrectly flagged this as a simple message that should be routed through haiku", "hard", "hard"},
	{"why is commandem laggy", "moderate", "hard"},
	{"the / button still isn't fixed. why does it behave differently than the + button?", "moderate", "hard"},
	{"the app freezes when i switch projects with a chat streaming", "moderate", "hard"},
	{"clicking snooze does nothing, the project stays in the attention list", "moderate", "hard"},
	{"the stream reconnects every 30 seconds and i don't know why", "moderate", "hard"},
	{"deploy succeeded but the monitor shows the site as down", "moderate", "hard"},
	{"this crashes on launch after the update", "moderate", "hard"},
	{"the feed is slow when there are 50 projects", "moderate", "hard"},
	{"sending a message sometimes drops the first character", "moderate", "hard"},
	{"the sidebar shows stale data until i click a project", "moderate", "hard"},
	{"tests pass locally but the pre-commit hook fails", "moderate", "hard"},

	// --- hard: deep work by nature ---
	{"refactor the snapshot pipeline to cache per-source results", "hard", "hard"},
	{"debug the deadlock in the queue store", "hard", "hard"},
	{"design a migration path from json state files to sqlite", "hard", "hard"},
	{"there's a race condition between the runner and kill", "hard", "hard"},
	{"optimize the startup time, it takes 3 seconds to first paint", "hard", "hard"},
	{"why does the attention hash invalidate when an editor opens", "moderate", "hard"},
}

// TestComplexityEvalScore scores the estimator against the corpus and reports
// accuracy. It FAILS if in-band accuracy drops below the floor, or if any
// diagnosis/deep-work case lands 2+ tiers below its minimum (the failure mode
// that routed a bug report to the cheapest model).
func TestComplexityEvalScore(t *testing.T) {
	inBand := 0
	grossUnder := 0
	for _, c := range evalCorpus {
		got := EstimateComplexity(c.prompt)
		r, lo, hi := tierRank(got.Tier), tierRank(c.min), tierRank(c.max)
		if r >= lo && r <= hi {
			inBand++
		} else {
			t.Logf("MISS  want %s..%s  got %-8s (score %2d)  %q", c.min, c.max, got.Tier, got.Score, c.prompt)
		}
		if lo-r >= 2 {
			grossUnder++
			t.Logf("GROSS UNDERESTIMATE (%d tiers): %q -> %s", lo-r, c.prompt, got.Tier)
		}
	}
	pct := 100 * inBand / len(evalCorpus)
	t.Logf("SCORE: %d/%d in-band (%d%%), %d gross underestimates", inBand, len(evalCorpus), pct, grossUnder)
	if pct < 90 {
		t.Errorf("in-band accuracy %d%% below the 90%% floor", pct)
	}
	if grossUnder > 0 {
		t.Errorf("%d gross underestimate(s): a hard task routed to the cheapest tier", grossUnder)
	}
}
