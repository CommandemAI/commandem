package audit

// Confidence-scored finding filter (roadmap Mission 841). A committee
// panel's raw findings reach the synthesis step undifferentiated today --
// a noisy judge's low-confidence guess counts the same as a high-confidence
// real bug. This adds a SECOND, cheap scoring pass: split each judge's raw
// numbered-list output into individual findings, ask a cheap/free-routed
// model to score each 0-100 against an explicit false-positive rubric, and
// mark (never silently drop) anything under the active threshold.
//
// The idea generalizes the marketplace plugin `code-review`'s own
// second-pass confidence filter (see
// the 2026 10 14 plugin deepdive claude code note (internal)); the rubric text
// and prompt below are written independently for Commandem -- no prose or
// code from that (Apache-2.0) plugin is reused.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// ScoredFinding is one judge's finding after the confidence pass. It is
// NEVER dropped from a result set -- a finding below the active threshold
// is marked Hidden, not removed, so a JSON consumer can always recover it
// (--min-confidence 0 shows everything in the human-readable view).
type ScoredFinding struct {
	Judge      string `json:"judge"`
	Text       string `json:"text"`
	Confidence int    `json:"confidence"` // 0-100; meaningless when Unscored
	Unscored   bool   `json:"unscored,omitempty"`
	Hidden     bool   `json:"hidden"`
}

// findingHeadRe matches the start of one numbered finding ("1. ..." or
// "1) ..."), the shape Prompt's own contract asks every judge for.
var findingHeadRe = regexp.MustCompile(`(?m)^\s*\d+[.)]\s+`)

// SplitFindings parses a judge's raw findings block into individual finding
// strings (the numbered header line plus any indented/continuation evidence
// line that follows it, up to the next numbered item). The "NO SIGNIFICANT
// FINDINGS" sentinel yields no findings at all, not one giant finding. A
// judge that didn't follow the numbered-list format returns its whole block
// as a single finding, rather than being silently dropped from scoring.
func SplitFindings(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(strings.ToUpper(raw), "NO SIGNIFICANT FINDINGS") {
		return nil
	}
	locs := findingHeadRe.FindAllStringIndex(raw, -1)
	if len(locs) == 0 {
		return []string{raw}
	}
	var out []string
	for i, loc := range locs {
		start := loc[0]
		end := len(raw)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		if item := strings.TrimSpace(raw[start:end]); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// ConfidencePrompt asks a cheap judge to score each already-split finding
// against an explicit false-positive rubric. The rubric wording is pinned
// by TestConfidencePromptRubric so a future prompt edit cannot silently
// loosen (or tighten) it without the diff showing.
func ConfidencePrompt(findings []string) string {
	var b strings.Builder
	b.WriteString("You are scoring code-review findings for confidence that each is a REAL, actionable issue rather than a false positive.\n")
	b.WriteString("Score each finding from 0 to 100. Score it LOW (well under 80) when any of these false-positive signals applies:\n")
	b.WriteString("  - the pattern already exists elsewhere in the codebase (pre-existing, not introduced by this change)\n")
	b.WriteString("  - a linter or formatter would already catch it\n")
	b.WriteString("  - the code explicitly silences it with an inline ignore comment (nolint, eslint-disable, # noqa, or similar)\n")
	b.WriteString("  - it concerns a line this change did not actually touch\n")
	b.WriteString("Score it 80 or above only when you are confident this is a real, newly introduced issue a reviewer should act on.\n")
	b.WriteString("Respond with STRICT JSON only, no prose and no code fences: a single array of integers, one score per finding, in the same order. Example shape: [92, 40, 15]\n\nFindings:\n")
	for i, f := range findings {
		fmt.Fprintf(&b, "%d. %s\n", i+1, f)
	}
	return b.String()
}

const confidenceMaxTokens = 400

// DefaultMinConfidence is the --min-confidence floor applied when the
// caller doesn't override it: a finding scored below this is hidden by
// default but always counted and never dropped from --json.
const DefaultMinConfidence = 80

// parseConfidenceScores extracts a JSON int array from a model's response,
// tolerating surrounding prose/fences the way parseStructuredReview does.
// It REFUSES (returns an error) rather than guesses on a malformed or
// miscounted response, so the caller can fail open (never hide on a
// scoring failure) instead of fabricating confidence.
func parseConfidenceScores(out string, want int) ([]int, error) {
	s := strings.TrimSpace(out)
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start < 0 || end <= start {
		return nil, fmt.Errorf("confidence response had no JSON array: %q", s)
	}
	var scores []int
	if err := json.Unmarshal([]byte(s[start:end+1]), &scores); err != nil {
		return nil, fmt.Errorf("confidence response was not a JSON integer array: %w", err)
	}
	if len(scores) != want {
		return nil, fmt.Errorf("confidence response had %d scores, want %d", len(scores), want)
	}
	for _, sc := range scores {
		if sc < 0 || sc > 100 {
			return nil, fmt.Errorf("confidence score %d is out of the 0-100 range", sc)
		}
	}
	return scores, nil
}

// ScoreFindings runs the confidence pass over an already-split list of
// findings via scorer (a cheap/free-routed Querier) and marks each Hidden
// when its score is below threshold. threshold<=0 shows everything
// regardless of score. A scorer failure (unreachable provider, malformed
// response) NEVER hides a finding: every finding comes back Unscored with
// Hidden=false -- failing open to visible, matching the project's "never
// silently fewer findings with no explanation" doctrine. Returns the scored
// findings (len == len(findings), always) and the count hidden.
func ScoreFindings(scorer Querier, judge string, findings []string, threshold int) ([]ScoredFinding, int) {
	scored := make([]ScoredFinding, len(findings))
	if len(findings) == 0 {
		return scored, 0
	}
	var scores []int
	var scoreErr error
	if scorer != nil {
		out, err := scorer.Query(ConfidencePrompt(findings), confidenceMaxTokens)
		if err != nil {
			scoreErr = err
		} else if scores, scoreErr = parseConfidenceScores(out, len(findings)); scoreErr != nil {
			scores = nil
		}
	} else {
		scoreErr = fmt.Errorf("no scorer configured")
	}
	hidden := 0
	for i, f := range findings {
		sf := ScoredFinding{Judge: judge, Text: f}
		if scoreErr != nil || scores == nil {
			sf.Confidence = -1
			sf.Unscored = true
		} else {
			sf.Confidence = scores[i]
			if threshold > 0 && sf.Confidence < threshold {
				sf.Hidden = true
				hidden++
			}
		}
		scored[i] = sf
	}
	return scored, hidden
}

// ApplyConfidence runs ScoreFindings per verdict (splitting its raw text
// first) across a whole committee panel. An abstained judge (Err set)
// contributes no findings. Returns every scored finding across every judge
// (order preserved: judges in panel order, findings in each judge's own
// order) and the total hidden count -- the "filtered_count" the audit --json
// contract discloses so a smaller result set is always explained, never a
// silent shrink.
func ApplyConfidence(verdicts []Verdict, scorer Querier, threshold int) ([]ScoredFinding, int) {
	var all []ScoredFinding
	total := 0
	for _, v := range verdicts {
		if v.Err != "" {
			continue
		}
		findings := SplitFindings(v.Findings)
		if len(findings) == 0 {
			continue
		}
		scored, hidden := ScoreFindings(scorer, v.Judge, findings, threshold)
		all = append(all, scored...)
		total += hidden
	}
	return all, total
}
