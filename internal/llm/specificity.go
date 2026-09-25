package llm

import (
	"regexp"
	"strings"
)

// Specificity is a deterministic, token-free flag on a DRAFT message: is it
// specific enough to send, or likely to cost a clarifying turn? Mirrors
// EstimateComplexity's doctrine (length + structure + wording, no model
// call) applied to the "review your message before sending" usage-limit
// practice instead of complexity-based routing.
type Specificity struct {
	Vague  bool   `json:"vague"`
	Score  int    `json:"score"` // count of distinct vague signals matched (0-3)
	Reason string `json:"reason"`
}

var (
	quotedRE         = regexp.MustCompile(`["'][^"']{2,}["']`)
	numericRE        = regexp.MustCompile(`\b\d+\b`)
	comparisonRE     = regexp.MustCompile(`(?i)\b(vs\.?|versus|compare|trade-?offs?|differences? between)\b`)
	pronounRE        = regexp.MustCompile(`(?i)\b(it|this|that|these|those)\b`)
	codingSignalRE   = regexp.MustCompile(`(?i)\b(fix|debug|broken|crash\w*|bugs?|error|exception|panic|fails?|failing|failed|wrong|flaky|doesn'?t work|not working|isn'?t working)\b`)
	researchSignalRE = regexp.MustCompile(`(?i)\b(research|investigate|look into|explore|survey)\b`)
)

// hasConcreteContext reports whether the prompt already grounds itself: a
// code fence, a file path, quoted text (an error string, a literal), or a
// numeric/comparison detail. Reuses codeFenceRE/pathRE from complexity.go --
// same package, same signals, no duplication.
func hasConcreteContext(prompt, lower string) bool {
	return codeFenceRE.MatchString(prompt) ||
		pathRE.MatchString(lower) ||
		quotedRE.MatchString(prompt) ||
		numericRE.MatchString(prompt) ||
		comparisonRE.MatchString(lower)
}

// EstimateSpecificity flags a draft as vague via three signal classes named
// in mission 556: a bare pronoun ("it"/"this"/"that") carrying the whole ask
// with no antecedent grounding it, a coding ask (fix/debug/error/bug wording)
// with no file/code/error context, or a research ask (research/investigate/
// look into) with no defined question or scope. Deterministic; no model, no
// tokens. An empty draft is never flagged (nothing to judge yet).
func EstimateSpecificity(prompt string) Specificity {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return Specificity{Vague: false, Score: 0, Reason: "empty draft"}
	}
	lower := strings.ToLower(trimmed)
	words := len(strings.Fields(lower))
	ctx := hasConcreteContext(trimmed, lower)

	pronounVague := pronounRE.MatchString(lower) && words <= 12 && !ctx
	codingVague := codingSignalRE.MatchString(lower) && !ctx
	researchVague := researchSignalRE.MatchString(lower) && !ctx && words <= 10

	score := 0
	for _, v := range []bool{pronounVague, codingVague, researchVague} {
		if v {
			score++
		}
	}

	switch {
	case pronounVague:
		return Specificity{Vague: true, Score: score, Reason: "refers to \"it\"/\"this\"/\"that\" with no antecedent or file/error context in the message"}
	case codingVague:
		return Specificity{Vague: true, Score: score, Reason: "coding ask with no file path, code block, or quoted error text"}
	case researchVague:
		return Specificity{Vague: true, Score: score, Reason: "research ask with no defined question or scoped topic"}
	default:
		return Specificity{Vague: false, Score: 0, Reason: ""}
	}
}
