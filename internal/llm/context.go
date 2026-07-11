package llm

import (
	"os"
	"strconv"
)

// Context-window awareness. The on-device Apple model has a SMALL window (4096
// tokens total), unlike the cloud providers -- so a verb that sends a 16 KB
// diff overflows it ("exceededContextWindowSize"). These helpers let callers
// size their input to the chosen provider so on-device generation actually
// works (the point of routing to it), while the large-context providers keep
// their existing behavior.

// ContextTokens returns a provider's total context window in tokens (input +
// output). apple is 4096; a local server is env-tunable
// (COMMANDEM_LOCAL_LLM_CONTEXT, default 8192); the cloud providers are
// effectively large for commandem's diff-sized prompts.
func ContextTokens(p Provider) int {
	switch p.Name() {
	case "apple":
		return 4096
	case "local":
		if v := os.Getenv("COMMANDEM_LOCAL_LLM_CONTEXT"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
		return 8192
	default:
		return 200000
	}
}

// InputCharBudget returns a conservative cap (in characters) for the INPUT text
// a verb sends, so that input + reservedOutputTokens fits the provider's
// context window. It deliberately UNDERESTIMATES chars-per-token (~2.5) so dense
// code / diffs -- which tokenize more heavily than prose (empirically ~2.8
// chars/token for a git diff) -- still fit with headroom. Callers usually clamp
// this with their own hard max, e.g. min(16000, budget), so the large-context
// cloud providers keep their existing cap unchanged.
func InputCharBudget(p Provider, reservedOutputTokens int) int {
	inTok := ContextTokens(p) - reservedOutputTokens - 256 // instruction overhead
	if inTok < 256 {
		inTok = 256
	}
	budget := int(float64(inTok) * 2.5)
	if budget < 1000 {
		budget = 1000
	}
	return budget
}
