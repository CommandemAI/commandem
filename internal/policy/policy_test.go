package policy

import (
	"strings"
	"testing"
)

func TestNormalizeEntry(t *testing.T) {
	cases := map[string]string{
		"git push":         "Bash(git push:*)",
		" gh ":             "Bash(gh:*)",
		"WebFetch":         "WebFetch",
		"webfetch":         "WebFetch",
		"Bash(git push:*)": "Bash(git push:*)",
		"terraform apply":  "Bash(terraform apply:*)",
		"":                 "",
	}
	for in, want := range cases {
		if got := NormalizeEntry(in); got != want {
			t.Errorf("NormalizeEntry(%q) = %q, want %q", in, got, want)
		}
	}
}

// The floor ships intact with zero user policy.
func TestZeroPolicyIsTheFloor(t *testing.T) {
	eff := effective(Policy{}, Policy{})
	if len(eff.Deny) != len(DefaultFloor()) {
		t.Fatalf("zero policy: %d deny entries, want the %d-entry floor",
			len(eff.Deny), len(DefaultFloor()))
	}
	if len(eff.Lifts) != 0 || len(eff.Ask) != 0 {
		t.Fatal("zero policy must have no lifts and no ask entries")
	}
	v, r := eff.Test("git push origin main")
	if v != "deny" || r.Source != "floor" {
		t.Fatalf("git push under zero policy = %s/%s, want deny/floor", v, r.Source)
	}
}

// unsafe_allow lifts a floor entry -- and the lift carries provenance for the
// disclosure (the invariant that replaced immutability).
func TestUnsafeAllowLiftsFloorWithDisclosure(t *testing.T) {
	eff := effective(Policy{UnsafeAllow: []string{"git push"}}, Policy{})
	v, _ := eff.Test("git push origin dev")
	if v != "allow" {
		t.Fatalf("lifted git push = %s, want allow", v)
	}
	if len(eff.Lifts) != 1 || eff.Lifts[0].Entry != "Bash(git push:*)" || eff.Lifts[0].Source != "global" {
		t.Fatalf("lift provenance wrong: %+v", eff.Lifts)
	}
	lines := eff.DisclosureLines()
	if len(lines) != 1 || !strings.Contains(lines[0], "git push") || !strings.Contains(lines[0], "unsafe_allow") {
		t.Fatalf("disclosure must name the lift: %v", lines)
	}
	// The rest of the floor is untouched.
	if v, _ := eff.Test("gh pr merge"); v != "deny" {
		t.Fatal("an unrelated floor entry must stay denied")
	}
}

// An unsafe_allow does NOT lift a USER deny -- lifts reach only the shipped
// floor; to un-deny your own rule you remove the rule.
func TestUnsafeAllowCannotLiftUserDeny(t *testing.T) {
	eff := effective(Policy{
		Deny:        []string{"terraform apply"},
		UnsafeAllow: []string{"terraform apply"},
	}, Policy{})
	if v, r := eff.Test("terraform apply -auto-approve"); v != "deny" || r.Source != "global" {
		t.Fatalf("user deny must survive unsafe_allow, got %s/%s", v, r.Source)
	}
}

// Ask tier: asks interactively, folds into deny for unattended runs.
func TestAskTierFoldsIntoUnattendedDeny(t *testing.T) {
	eff := effective(Policy{Ask: []string{"docker push"}}, Policy{})
	if v, _ := eff.Test("docker push myimg"); v != "ask" {
		t.Fatal("docker push should be ask-tier")
	}
	joined := strings.Join(eff.UnattendedDenyEntries(), " ")
	if !strings.Contains(joined, "Bash(docker push:*)") {
		t.Fatal("unattended deny set must include ask entries (no human to ask)")
	}
	if strings.Contains(strings.Join(eff.DenyEntries(), " "), "docker push") {
		t.Fatal("the plain deny set must NOT include ask entries (interactive gates them)")
	}
}

// Repository restrictions intersect the owner baseline; only owner grants widen.
func TestMergePrecedence(t *testing.T) {
	global := Policy{Ask: []string{"make deploy"}, Allow: []string{"make deploy staging"}}
	project := Policy{
		Deny:  []string{"make deploy prod"},
		Allow: []string{"make deploy staging"},
	}
	eff := effective(global, project)
	if v, _ := eff.Test("make deploy prod"); v != "deny" {
		t.Fatal("project deny must win")
	}
	if v, r := eff.Test("make deploy staging"); v != "allow" || r.Source != "global" {
		t.Fatalf("specific owner allow must beat the broader owner ask, got %s/%s", v, r.Source)
	}
	if v, _ := eff.Test("make deploy"); v != "ask" {
		t.Fatal("the broad ask must still gate the bare command")
	}
}

// Token-prefix matching: no substring false positives.
func TestTokenPrefixMatching(t *testing.T) {
	eff := effective(Policy{}, Policy{})
	if v, _ := eff.Test("git pushy-helper"); v != "allow" {
		t.Fatal("'git pushy-helper' must NOT match 'git push' (token boundary)")
	}
	if v, _ := eff.Test("GIT PUSH origin"); v != "deny" {
		t.Fatal("matching must be case-insensitive")
	}
	if v, _ := eff.Test("webfetch"); v != "deny" {
		t.Fatal("the WebFetch tool entry must match")
	}
}
