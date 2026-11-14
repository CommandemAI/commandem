package policy_test

import (
	"github.com/CommandemAI/commandem/internal/policy"
	"testing"
)

// Repository restrictions intersect the owner baseline. A more-specific owner
// grant is still a grant, not permission to discard the repository restriction.
func TestRepositoryRestrictionsIntersectOwnerBaseline(t *testing.T) {
	tests := []struct {
		name                     string
		owner, repo              policy.Policy
		command, verdict, source string
	}{
		{"broad_repo_ask_specific_owner_allow", policy.Policy{Allow: []string{"make publish staging"}}, policy.Policy{Ask: []string{"make publish"}}, "make publish staging", "ask", "project"},
		{"broad_repo_deny_specific_owner_allow", policy.Policy{Allow: []string{"make publish staging"}}, policy.Policy{Deny: []string{"make publish"}}, "make publish staging", "deny", "project"},
		{"duplicate_deny_cannot_hide_repo_restriction", policy.Policy{Deny: []string{"make publish"}, Allow: []string{"make publish staging"}}, policy.Policy{Deny: []string{"make publish"}}, "make publish staging", "deny", "project"},
		{"duplicate_ask_cannot_hide_repo_restriction", policy.Policy{Ask: []string{"make publish"}, Allow: []string{"make publish staging"}}, policy.Policy{Ask: []string{"make publish"}}, "make publish staging", "ask", "project"},
		{"repo_ask_cannot_weaken_owner_deny", policy.Policy{Deny: []string{"make publish"}}, policy.Policy{Ask: []string{"make publish staging"}}, "make publish staging", "deny", "global"},
		{"repo_specific_ask_cannot_weaken_repo_deny", policy.Policy{Allow: []string{"make publish staging"}}, policy.Policy{Deny: []string{"make publish"}, Ask: []string{"make publish staging"}}, "make publish staging", "deny", "project"},
		{"explicit_repo_deny_keeps_authority_over_default_floor", policy.Policy{}, policy.Policy{Deny: []string{"git push"}}, "git push origin main", "deny", "project"},
		{"owner_only_specific_allow_keeps_existing_meaning", policy.Policy{Ask: []string{"make publish"}, Allow: []string{"make publish staging"}}, policy.Policy{}, "make publish staging", "allow", "global"},
		{"repo_same_allow_cannot_relabel_owner_grant", policy.Policy{Allow: []string{"make publish"}}, policy.Policy{Allow: []string{"make publish"}}, "make publish staging", "allow", "global"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			effective := policy.EffectiveMerge(tt.owner, tt.repo)
			got, rule := effective.Test(tt.command)
			if got != tt.verdict || rule.Source != tt.source {
				t.Fatalf("Test(%q) = %s/%s (%s), want %s/%s", tt.command, got, rule.Source, rule.Entry, tt.verdict, tt.source)
			}
		})
	}
}
