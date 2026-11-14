package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// These are native-wall routing controls, not shell execution tests. Unknown
// native-prefix syntax must retain the broad owner Deny even with a live gate.
func TestOwnerSpecificAllowUnqualifiedSyntaxStaysNativeWalled(t *testing.T) {
	for _, tc := range []struct {
		name     string
		allow    string
		wantWall bool
	}{
		{"comma", "make release,extra", true},
		{"at", "make release@extra", true},
		{"colon", "make release:extra", true},
		{"equals", "make release=extra", true},
		{"star", "make release*", true},
		{"quote", "make release'quoted'", true},
		{"unicode", "make releaseé", true},
		{"qualified_ascii_child", "make release", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff := policy.EffectiveMerge(policy.Policy{
				Deny:  []string{"make"},
				Allow: []string{tc.allow},
			}, policy.Policy{})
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
				if hasWall != tc.wantWall {
					t.Errorf("OWNER_NATIVE_SYNTAX_BOUNDARY: %s Allow %q has broad make wall = %v, want %v; only qualified literal syntax may route the owner exception", wall.name, tc.allow, hasWall, tc.wantWall)
				}
			}
		})
	}
}
