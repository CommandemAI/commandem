package llm

import "testing"

// Preserve the existing family's approximate planning estimate when audit
// defaults select an exact version. This is not a current billing-price test.
func TestPinnedClaudeAuditModelKeepsFamilyCostEstimate(t *testing.T) {
	for _, pair := range [][2]string{
		{"opus", "claude-opus-5-5"}, {"sonnet", "claude-sonnet-5-5"},
		{"haiku", "claude-haiku-5-5"}, {"fable", "claude-fable-5-1"},
	} {
		t.Run(pair[0], func(t *testing.T) {
			want := (claudeProvider{model: pair[0]}).CostPerMillionTokens()
			if got := (claudeProvider{model: pair[1]}).CostPerMillionTokens(); got != want {
				t.Errorf("pinned family estimate=%v, want existing family estimate%v", got, want)
			}
		})
	}
}
