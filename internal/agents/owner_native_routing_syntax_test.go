package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// These are native-wall routing and literal-policy controls, not shell
// execution tests. A qualified broad Deny routes repair Ask to the live gate.
func TestOwnerSpecificAllowUnqualifiedChildReachesRepairGate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		allow       string
		wantVerdict string
	}{
		{"comma", "make release,extra", "ask"},
		{"at", "make release@extra", "ask"},
		{"colon", "make release:extra", "ask"},
		{"equals", "make release=extra", "ask"},
		{"star", "make release*", "ask"},
		{"quote", "make release'quoted'", "ask"},
		{"unicode", "make releaseé", "ask"},
		{"qualified_ascii_child", "make release", "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff := policy.EffectiveMerge(policy.Policy{
				Deny:  []string{"make"},
				Allow: []string{tc.allow},
			}, policy.Policy{})
			if verdict, _ := eff.Test(tc.allow); verdict != tc.wantVerdict {
				t.Errorf("OWNER_NATIVE_REPAIR_VERDICT: literal child %q got %s, want %s", tc.allow, verdict, tc.wantVerdict)
			}
			for _, wall := range []struct {
				name    string
				entries []string
			}{
				{"standard_live_gate", policyChatWall(eff, true, false, true)},
				{"guarded_live_gate", policyTierWall(eff, AutonomyGuarded, true)},
			} {
				hasWall := false
				for _, entry := range wall.entries {
					if entry == "Bash(make:*)" {
						hasWall = true
						break
					}
				}
				if hasWall {
					t.Errorf("OWNER_REPAIR_GATE_UNREACHABLE: %s child %q is still behind the qualified broad make wall", wall.name, tc.allow)
				}
			}
		})
	}
}

func TestOwnerSpecificAllowUnqualifiedBroadDenyStaysNativeWalled(t *testing.T) {
	for _, broad := range []string{"make,extra", "make@extra", "make:extra", "make=extra", "make*", "make'quoted'", "makeé"} {
		t.Run(broad, func(t *testing.T) {
			eff := policy.EffectiveMerge(policy.Policy{Deny: []string{broad}, Allow: []string{broad + " release"}}, policy.Policy{})
			for _, wall := range [][]string{
				policyChatWall(eff, true, false, true),
				policyTierWall(eff, AutonomyGuarded, true),
			} {
				found := false
				for _, entry := range wall {
					found = found || entry == policy.NormalizeEntry(broad)
				}
				if !found {
					t.Errorf("UNQUALIFIED_BROAD_DENY_ROUTED: broad owner Deny %q disappeared from native wall", broad)
				}
			}
		})
	}
}

func TestOwnerSpecificAllowRepairWithoutGateStaysNativeWalled(t *testing.T) {
	eff := policy.EffectiveMerge(policy.Policy{Deny: []string{"make"}, Allow: []string{"make release*"}}, policy.Policy{})
	for name, wall := range map[string][]string{
		"standard": policyChatWall(eff, false, false, false),
		"guarded":  policyTierWall(eff, AutonomyGuarded, false),
	} {
		found := false
		for _, entry := range wall {
			found = found || entry == policy.NormalizeEntry("make")
		}
		if !found {
			t.Errorf("REPAIR_ROUTE_WITHOUT_GATE: %s broad owner Deny disappeared", name)
		}
	}
}
