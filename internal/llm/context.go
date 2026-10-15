package llm

import (
	"os"
	"strconv"
	"strings"
)

// ContextEstimate is a conservative planning estimate, not a live entitlement
// or a discovery of every selected account/project/managed Claude setting.
// Model is the explicit Claude Query selection, not a credential or account.
type ContextEstimate struct {
	Tokens int
	Model  string
	Reason string
}

const conservativeCloudContext = 200000

// defaultClaudeAuditModels is the one canonical table for audit default pins.
// Verified 2026-10-15 against Claude Code's direct Anthropic alias table:
// https://code.claude.com/docs/en/model-config
// Explicit caller aliases are NOT resolved by ContextWindow; the audit caller
// must disclose when it replaces its own default alias with one of these pins.
var defaultClaudeAuditModels = map[string]string{
	"opus":   "claude-opus-5-5",
	"sonnet": "claude-sonnet-5-5",
	"haiku":  "claude-haiku-5-5",
	"fable":  "claude-fable-5-1",
}

// DefaultClaudeAuditModel returns an exact version for a known audit default
// alias. It does not resolve account/provider overrides or change a selection.
func DefaultClaudeAuditModel(alias string) (string, bool) {
	model, ok := defaultClaudeAuditModels[alias]
	return model, ok
}

// claudeNativeContextWindows is an exact-ID table, verified 2026-10-15 against:
// https://platform.claude.com/docs/en/build-with-claude/context-windows
// https://code.claude.com/docs/en/model-config
// Current default IDs come from the pin table above, avoiding a second source
// for which native models the audit defaults actually select. Do not infer
// capacity from a family substring, unknown suffix or mutable alias.
var claudeNativeContextWindows = map[string]int{
	"claude-opus-4-7":                  1000000,
	"claude-opus-4-8":                  1000000,
	"claude-opus-5":                    1000000,
	defaultClaudeAuditModels["opus"]:   1000000,
	"claude-sonnet-5":                  1000000,
	defaultClaudeAuditModels["sonnet"]: 1000000,
	"claude-fable-5":                   1000000,
	defaultClaudeAuditModels["fable"]:  1000000,
	defaultClaudeAuditModels["haiku"]:  1000000,
}

// ContextWindow reports the window used to size input. Claude aliases remain
// conservative because their actual resolution can depend on provider route,
// family pins, selected-account settings and managed policy. Callers that need
// a documented native capacity should select an exact model ID explicitly.
func ContextWindow(p Provider) ContextEstimate {
	switch selected := p.(type) {
	case guardedProvider:
		return ContextWindow(selected.base)
	case configuredProvider:
		if selected.agent == "claude" {
			// Query uses opts even when empty; the base model is only a price
			// estimate and must not override the model actually sent to CLI.
			return claudeContextWindow(selected.opts.Model)
		}
		return ContextWindow(selected.base)
	case guardedStructured:
		return ContextWindow(selected.guarded)
	case configuredStructured:
		return ContextWindow(selected.configured)
	case claudeProvider:
		return claudeContextWindow(selected.model)
	}
	switch p.Name() {
	case "apple":
		return ContextEstimate{Tokens: 4096, Reason: "on-device context window"}
	case "local":
		if v := os.Getenv("COMMANDEM_LOCAL_LLM_CONTEXT"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return ContextEstimate{Tokens: n, Reason: "configured local context window"}
			}
		}
		return ContextEstimate{Tokens: 8192, Reason: "default local context window"}
	default:
		return ContextEstimate{Tokens: conservativeCloudContext,
			Reason: "conservative: provider context not resolved"}
	}
}

func claudeContextWindow(model string) ContextEstimate {
	out := ContextEstimate{Tokens: conservativeCloudContext, Model: model,
		Reason: "conservative: model context not recognized"}
	switch model {
	case "", "default", "sonnet", "opus", "haiku", "fable", "best", "opusplan",
		"sonnet[1m]", "opus[1m]", "fable[1m]":
		out.Reason = "conservative: alias not resolvable"
		return out
	}
	tokens, known := claudeNativeContextWindows[model]
	if !known {
		return out
	}
	// The CLI inherits these variables through CleanEnvAt. A custom endpoint
	// or provider may reinterpret an otherwise native-looking ID. No raw
	// endpoint, account path or environment value is included in the reason.
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv("ANTHROPIC_BASE_URL")), "/"); base != "" && base != "https://api.anthropic.com" {
		out.Reason = "conservative: provider route not resolved"
		return out
	}
	for _, key := range []string{"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" && value != "0" && !strings.EqualFold(value, "false") {
			out.Reason = "conservative: provider route not resolved"
			return out
		}
	}
	if value := strings.TrimSpace(os.Getenv("CLAUDE_CODE_DISABLE_1M_CONTEXT")); value != "" && value != "0" && !strings.EqualFold(value, "false") {
		out.Reason = "conservative: 1M context disabled or ambiguous"
		return out
	}
	out.Tokens = tokens
	out.Reason = "documented native context window"
	return out
}

// ContextTokens returns the planning window in tokens (input plus output).
// Apple/local retain their existing behavior. Known explicit Claude model IDs
// may use their documented native window; unresolved models remain at 200K.
func ContextTokens(p Provider) int { return ContextWindow(p).Tokens }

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
