package quick

import "strings"

// transientSystemPrefixes are known harness-generated turns that land in a
// transcript as if the user typed them. Matching is START-anchored on the
// lowercased, whitespace-trimmed text so a real question that merely mentions
// the same words ("why was the model temporarily unavailable?") survives.
var transientSystemPrefixes = []string{
	// Exact continuation prompt agents.turnRetry injects after a transient
	// provider outage.
	"the model was temporarily unavailable. please continue the previously accepted request",
}

// IsNoise reports whether a harvested prompt is an AUTOMATED message the
// Frequent section must not offer back to the user: the "⟳ commandem
// automatic" wire marker, an "[operator]" note (steer/announce delivery), or
// known transient system text. Anchored at the start of the text on purpose:
// a lookalike real prompt ("operator precedence is wrong", "what does the
// automatic retry do") must survive (see TestIsNoiseCorpus).
func IsNoise(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	if low == "" {
		return false
	}
	if strings.HasPrefix(low, "⟳ commandem") {
		return true
	}
	if strings.HasPrefix(low, "[operator]") || strings.HasPrefix(low, "[note from @") {
		return true
	}
	for _, p := range transientSystemPrefixes {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}
