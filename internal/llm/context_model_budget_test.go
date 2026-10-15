package llm

import (
	"strings"
	"testing"
)

func isolateContextBudgetEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK",
		"CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST",
		"CLAUDE_CODE_DISABLE_1M_CONTEXT", "ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_MODEL",
		"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL",
		"COMMANDEM_LOCAL_LLM_CONTEXT"} {
		t.Setenv(key, "")
	}
}

func TestContextTokensKnownExplicitClaudeModels(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	// Independently authored expected values: do not loop over production map.
	for _, model := range []string{"claude-opus-4-7", "claude-opus-4-8", "claude-opus-5",
		"claude-opus-5-5", "claude-sonnet-5", "claude-sonnet-5-5", "claude-fable-5",
		"claude-fable-5-1", "claude-haiku-5-5"} {
		t.Run(model, func(t *testing.T) {
			if got := ContextTokens(claudeProvider{model: model}); got != 1000000 {
				t.Fatalf("explicit documented model context = %d, want 1000000", got)
			}
		})
	}
}

func TestInputCharBudgetRetainsOriginalAuditMaterialTail(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	// Literal dimensions are from the retained sample, not from the budget.
	const size = 1314482
	const markerOffset = 717077
	const marker = "replacement-InboxItem-Marshaler-witness"
	material := strings.Repeat("x", markerOffset) + marker
	material += strings.Repeat("y", size-len(material))
	provider := guardedProvider{base: configuredProvider{
		base: claudeProvider{}, agent: "claude", opts: QueryOptions{Model: "claude-sonnet-5-5"}}}
	budget := InputCharBudget(provider, 1600)
	retained := material
	if len(retained) > budget {
		retained = retained[:budget]
	}
	if len(retained) != size {
		t.Errorf("budget truncated sample from %d to %d characters", size, len(retained))
	}
	if !strings.Contains(retained, marker) {
		t.Errorf("budget dropped independently positioned replacement marker at %d", markerOffset)
	}
	if budget != 2495360 {
		t.Errorf("known native budget with existing reservations = %d, want 2495360", budget)
	}
	// This is a pure budget/slice control, NOT a CLI launch or audit run.
}

func TestContextTokensUnknownOlderAndMutableAliasesStayConservative(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	for _, model := range []string{"", "default", "sonnet", "opus", "haiku", "fable", "best",
		"opusplan", "sonnet[1m]", "opus[1m]", "claude-opus-4-6", "claude-sonnet-4-6",
		"claude-sonnet-4-5", "claude-haiku-4-5", "claude-sonnet-99", "claude-sonnet-99[1m]",
		"gateway/claude-sonnet-5-5", "claude-sonnet-5-5-extra", "CLAUDE-SONNET-5-5"} {
		t.Run(model, func(t *testing.T) {
			if got := ContextTokens(claudeProvider{model: model}); got != 200000 {
				t.Errorf("unresolved/earlier selection context = %d, want 200000", got)
			}
		})
	}
}

func TestContextTokensClaudeModelSelectionFollowsQueryWrappers(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	cases := []struct {
		name     string
		provider Provider
		want     int
	}{
		{"configured-known-over-old-base", configuredProvider{base: claudeProvider{model: "claude-sonnet-4-5"}, agent: "claude", opts: QueryOptions{Model: "claude-sonnet-5-5"}}, 1000000},
		{"configured-old-over-known-base", configuredProvider{base: claudeProvider{model: "claude-sonnet-5-5"}, agent: "claude", opts: QueryOptions{Model: "claude-sonnet-4-5"}}, 200000},
		{"empty-configured-is-real-default", configuredProvider{base: claudeProvider{model: "claude-sonnet-5-5"}, agent: "claude"}, 200000},
		{"guarded-model-does-not-rebind-query", guardedProvider{base: claudeProvider{model: "claude-sonnet-4-5"}, opts: QueryOptions{Model: "claude-sonnet-5-5"}}, 200000},
		{"guarded-known-survives-privacy-opts", guardedProvider{base: claudeProvider{model: "claude-sonnet-5-5"}, opts: QueryOptions{Model: "claude-sonnet-4-5"}}, 1000000},
		{"guarded-configured-named-account-explicit", guardedProvider{base: configuredProvider{base: claudeProvider{}, agent: "claude", opts: QueryOptions{Model: "claude-sonnet-5-5", Account: "fixture", agentHome: "/fixture/not-read"}}}, 1000000},
		{"guarded-configured-named-account-alias", guardedProvider{base: configuredProvider{base: claudeProvider{}, agent: "claude", opts: QueryOptions{Model: "sonnet", Account: "fixture", agentHome: "/fixture/not-read"}}}, 200000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ContextTokens(tc.provider); got != tc.want {
				t.Errorf("context = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestContextTokensAliasEnvironmentPinsCannotInventCapacity(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	for _, override := range []string{"claude-sonnet-5-5", "claude-sonnet-4-5", "custom-deployment"} {
		t.Run(override, func(t *testing.T) {
			t.Setenv("ANTHROPIC_DEFAULT_SONNET_MODEL", override)
			if got := ContextTokens(configuredProvider{base: claudeProvider{}, agent: "claude", opts: QueryOptions{Model: "sonnet"}}); got != 200000 {
				t.Errorf("unresolved account alias context = %d, want conservative 200000", got)
			}
			if got := ContextTokens(configuredProvider{base: claudeProvider{}, agent: "claude", opts: QueryOptions{Model: "claude-sonnet-5-5"}}); got != 1000000 {
				t.Errorf("explicit model rebound by alias env: %d, want 1000000", got)
			}
		})
	}
}

func TestContextTokensClaudeDisabledAndAmbiguousRoutesStayConservative(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	cases := []struct{ key, value string }{
		{"CLAUDE_CODE_DISABLE_1M_CONTEXT", "1"},
		{"ANTHROPIC_BASE_URL", "https://gateway.invalid"},
		{"CLAUDE_CODE_USE_BEDROCK", "1"},
		{"CLAUDE_CODE_USE_VERTEX", "1"},
		{"CLAUDE_CODE_USE_FOUNDRY", "1"},
		{"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if got := ContextTokens(claudeProvider{model: "claude-sonnet-5-5"}); got != 200000 {
				t.Errorf("disabled/ambiguous route context = %d, want 200000", got)
			}
		})
	}
}

// This provider intentionally cannot make a model call; budget computation
// must remain metadata-only even when a name resembles a built-in provider.
type contextNameOnlyProvider string

func (p contextNameOnlyProvider) Name() string                { return string(p) }
func (contextNameOnlyProvider) Available() bool               { panic("budget must not query availability") }
func (contextNameOnlyProvider) CostPerMillionTokens() float64 { panic("budget must not query price") }
func (contextNameOnlyProvider) Query(string, int) (string, error) {
	panic("budget must never call provider")
}

func TestContextTokensOtherProvidersAppleAndLocalRemainUnchanged(t *testing.T) {
	isolateContextBudgetEnvironment(t)
	for _, p := range []Provider{contextNameOnlyProvider("claude"), contextNameOnlyProvider("profile:fixture"), openaiProvider{}, geminiProvider{}} {
		if got := ContextTokens(p); got != 200000 {
			t.Errorf("unrelated provider context = %d, want 200000", got)
		}
	}
	if got := ContextTokens(appleProvider{}); got != 4096 {
		t.Errorf("Apple = %d, want 4096", got)
	}
	if got := ContextTokens(localProvider{}); got != 8192 {
		t.Errorf("local default = %d, want 8192", got)
	}
	t.Setenv("COMMANDEM_LOCAL_LLM_CONTEXT", "16000")
	if got := ContextTokens(localProvider{}); got != 16000 {
		t.Errorf("local configured = %d, want 16000", got)
	}
	t.Setenv("COMMANDEM_LOCAL_LLM_CONTEXT", "invalid")
	if got := ContextTokens(localProvider{}); got != 8192 {
		t.Errorf("invalid local fallback = %d, want 8192", got)
	}
}
