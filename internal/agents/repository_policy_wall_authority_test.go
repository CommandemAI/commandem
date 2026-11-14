package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// A floor exception is not an exception to an explicit repository restriction.
// These pure-function controls execute no tool, process or provider.
func TestRepositoryDenySurvivesChatWallFloorLifts(t *testing.T) {
	for _, tc := range []struct {
		name, target, command       string
		owner                       policy.Policy
		repositoryDeny              []string
		elevated, override, hasGate bool
		wantWalled                  bool
	}{
		{"configured_owner_allow_does_not_remove_repo_deny", "git push", "git push origin main", policy.Policy{Allow: []string{"git push"}}, []string{"git push"}, false, false, true, true},
		{"elevated_does_not_remove_repo_deny", "git push", "git push origin main", policy.Policy{}, []string{"git push"}, true, false, true, true},
		{"override_does_not_remove_repo_deny", "git push", "git push origin main", policy.Policy{}, []string{"git push"}, false, true, true, true},
		{"override_does_not_remove_explicit_hard_floor_deny", "ssh", "ssh fixture-host uptime", policy.Policy{}, []string{"ssh"}, false, true, true, true},
		{"owner_allow_with_default_floor_only_keeps_existing_lift", "git push", "git push origin main", policy.Policy{Allow: []string{"git push"}}, nil, false, false, true, false},
		{"elevated_default_floor_only_keeps_existing_lift", "git push", "git push origin main", policy.Policy{}, nil, true, false, true, false},
		{"override_default_hard_floor_only_keeps_existing_lift", "ssh", "ssh fixture-host uptime", policy.Policy{}, nil, false, true, true, false},
		{"non_floor_repo_deny_still_walled", "make publish", "make publish staging", policy.Policy{}, []string{"make publish"}, true, true, true, true},
		{"default_floor_without_lift_still_walled", "git push", "git push origin main", policy.Policy{}, nil, false, false, true, true},
		{"configured_owner_allow_without_gate_does_not_remove_repo_deny", "git push", "git push origin main", policy.Policy{Allow: []string{"git push"}}, []string{"git push"}, false, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			effective := policy.EffectiveMerge(tc.owner, policy.Policy{Deny: tc.repositoryDeny})
			if len(tc.repositoryDeny) != 0 {
				if verdict, rule := effective.Test(tc.command); verdict != "deny" || rule.Source != "project" {
					t.Fatalf("fixture did not deliver explicit repository Deny: %s/%s", verdict, rule.Source)
				}
			}
			entry := policy.NormalizeEntry(tc.target)
			if entry == "" {
				t.Fatal("fixture target did not normalize")
			}
			wall := policyChatWall(effective, tc.elevated, tc.override, tc.hasGate)
			found := false
			for _, item := range wall {
				found = found || item == entry
			}
			if found != tc.wantWalled {
				t.Fatalf("policyChatWall contains %q = %v, want %v; explicit repository authority must survive floor-only lifts: %v", entry, found, tc.wantWalled, wall)
			}
		})
	}
}

func TestRepositoryDenySurvivesTierWallFloorLifts(t *testing.T) {
	for _, tc := range []struct {
		name, target, command string
		owner                 policy.Policy
		repositoryDeny        []string
		tier                  AutonomyTier
		wantWalled            bool
	}{
		{"guarded_retains_explicit_liftable_floor_deny", "git push", "git push origin main", policy.Policy{}, []string{"git push"}, AutonomyGuarded, true},
		{"owner_floor_lift_does_not_remove_repo_deny", "git push", "git push origin main", policy.Policy{UnsafeAllow: []string{"git push"}}, []string{"git push"}, AutonomyGuarded, true},
		{"guarded_default_floor_only_keeps_existing_lift", "git push", "git push origin main", policy.Policy{}, nil, AutonomyGuarded, false},
		{"full_retains_explicit_liftable_floor_deny", "git push", "git push origin main", policy.Policy{}, []string{"git push"}, AutonomyFull, true},
		{"guarded_retains_explicit_hard_floor_deny", "ssh", "ssh fixture-host uptime", policy.Policy{}, []string{"ssh"}, AutonomyGuarded, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			effective := policy.EffectiveMerge(tc.owner, policy.Policy{Deny: tc.repositoryDeny})
			if len(tc.repositoryDeny) != 0 {
				if verdict, rule := effective.Test(tc.command); verdict != "deny" || rule.Source != "project" {
					t.Fatalf("fixture did not deliver explicit repository Deny: %s/%s", verdict, rule.Source)
				}
			}
			entry := policy.NormalizeEntry(tc.target)
			if entry == "" {
				t.Fatal("fixture target did not normalize")
			}
			wall := policyTierWall(effective, tc.tier, true)
			found := false
			for _, item := range wall {
				found = found || item == entry
			}
			if found != tc.wantWalled {
				t.Fatalf("policyTierWall contains %q = %v, want %v; explicit repository authority must survive floor-only lifts: %v", entry, found, tc.wantWalled, wall)
			}
		})
	}
}
