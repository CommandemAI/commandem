package llm

import "testing"

func TestInputCharBudgetOnDeviceFitsWindow(t *testing.T) {
	apple := InputCharBudget(appleProvider{}, 1200)
	claude := InputCharBudget(claudeProvider{}, 1200)
	if apple >= claude {
		t.Errorf("apple budget (%d) should be far smaller than claude (%d)", apple, claude)
	}
	// input tokens (~budget/2.5) + 1200 output + 256 overhead must fit 4096.
	inTok := float64(apple) / 2.5
	if inTok+1200+256 > 4096 {
		t.Errorf("apple budget %d chars (~%.0f tok) + output + overhead exceeds 4096", apple, inTok)
	}
}

func TestContextTokensLocalEnvOverride(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_CONTEXT", "16000")
	if got := ContextTokens(localProvider{}); got != 16000 {
		t.Errorf("local context = %d, want 16000 from env", got)
	}
}

func TestContextTokensAppleIsSmall(t *testing.T) {
	if ContextTokens(appleProvider{}) != 4096 {
		t.Errorf("apple context = %d, want 4096", ContextTokens(appleProvider{}))
	}
	if ContextTokens(claudeProvider{}) <= ContextTokens(appleProvider{}) {
		t.Error("cloud context window should dwarf the on-device one")
	}
}
