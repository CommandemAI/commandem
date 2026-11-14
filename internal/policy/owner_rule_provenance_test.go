package policy

import "testing"

// This existing-API control pins the clarified owner specificity contract.
// It performs no file, provider, grant or shell access.
func TestOwnerRuleMoreSpecificOwnerAllowRemainsAuthoritative(t *testing.T) {
	for _, tc := range []struct {
		name, deny, allow, command string
	}{
		{"ordinary_owner_deny", "make", "make deploy", "make deploy fixture"},
		{"owner_deny_equal_to_floor", "ssh", "ssh fixture-host", "ssh fixture-host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff := EffectiveMerge(Policy{Deny: []string{tc.deny}, Allow: []string{tc.allow}}, Policy{})
			verdict, rule := eff.Test(tc.command)
			if verdict != "allow" || rule.Source != "global" || rule.Entry != NormalizeEntry(tc.allow) {
				t.Fatalf("OWNER_SPECIFIC_ALLOW: got %s/%s/%q; the more-specific explicit owner Allow %q must retain precedence over broad owner Deny %q", verdict, rule.Source, rule.Entry, tc.allow, tc.deny)
			}
		})
	}
	t.Run("configured_allow_without_conflict", func(t *testing.T) {
		eff := EffectiveMerge(Policy{Allow: []string{"make deploy"}}, Policy{})
		if verdict, rule := eff.Test("make deploy fixture"); verdict != "allow" || rule.Source != "global" {
			t.Fatalf("unconflicted configured owner Allow must remain effective: %s/%s", verdict, rule.Source)
		}
	})
	t.Run("real_owner_unsafe_allow_lift", func(t *testing.T) {
		eff := EffectiveMerge(Policy{UnsafeAllow: []string{"curl"}}, Policy{})
		if verdict, rule := eff.Test("curl https://fixture.invalid"); verdict != "allow" {
			t.Fatalf("a legitimate owner lift must remain effective: %s/%s", verdict, rule.Source)
		}
		want := NormalizeEntry("curl")
		found := false
		for _, rule := range eff.Lifts {
			if rule.Entry == want && rule.Source == "global" && rule.Tier == "lift" {
				found = true
			}
		}
		if !found {
			t.Fatal("healthy opposite did not deliver an actual owner unsafe_allow lift")
		}
		for _, rule := range eff.Deny {
			if rule.Entry == want && rule.Source == "floor" {
				t.Fatal("legitimately lifted floor entry remained denied")
			}
		}
	})
}

func TestOwnerRuleMergeRetainsSourceAndTierProvenance(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner Policy
		want  []Rule
	}{
		{"deny_equal_to_floor", Policy{Deny: []string{"curl"}}, []Rule{
			{Entry: NormalizeEntry("curl"), Tier: "deny", Source: "floor"},
			{Entry: NormalizeEntry("curl"), Tier: "deny", Source: "global"},
		}},
		{"ask_equal_to_floor", Policy{Ask: []string{"curl"}}, []Rule{
			{Entry: NormalizeEntry("curl"), Tier: "deny", Source: "floor"},
			{Entry: NormalizeEntry("curl"), Tier: "ask", Source: "global"},
		}},
		{"ask_and_allow_same_entry", Policy{Ask: []string{"make deploy"}, Allow: []string{"make deploy"}}, []Rule{
			{Entry: NormalizeEntry("make deploy"), Tier: "ask", Source: "global"},
			{Entry: NormalizeEntry("make deploy"), Tier: "allow", Source: "global"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff := EffectiveMerge(tc.owner, Policy{})
			var rules []Rule
			rules = append(rules, eff.Deny...)
			rules = append(rules, eff.Ask...)
			rules = append(rules, eff.Allow...)
			for _, want := range tc.want {
				found := false
				for _, got := range rules {
					if got == want {
						found = true
					}
				}
				if !found {
					t.Errorf("OWNER_RULE_PROVENANCE_LOST: missing %#v from actual EffectiveMerge", want)
				}
			}
		})
	}
}

func TestOwnerRuleEqualDenyKeepsExplicitOwnerProvenance(t *testing.T) {
	eff := EffectiveMerge(Policy{Deny: []string{"curl"}, Allow: []string{"curl"}}, Policy{})
	if verdict, rule := eff.Test("curl https://fixture.invalid"); verdict != "deny" || rule.Source != "global" {
		t.Fatalf("OWNER_DENY_TIE_PROVENANCE: got %s/%s; equal explicit owner Deny must beat Allow and retain its source over the shipped floor", verdict, rule.Source)
	}
}
