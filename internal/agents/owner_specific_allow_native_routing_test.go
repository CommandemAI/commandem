package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// This inspects actual production argv and then uses the actual owned serve /
// socket / nonce fixture. It does not start Claude or execute a Git command.
func TestOwnerSpecificAllowKeepsNativeAndGateException(t *testing.T) {
	f := newOwnerRuleGateFixture(t, "deny = [\"git push\"]\nallow = [\"git push origin main\"]", "", AutonomyGuarded, false)
	target := policy.NormalizeEntry("git push")
	for _, tc := range []struct {
		name, mode string
		tier       AutonomyTier
		elevated   bool
	}{
		{"standard_live_elevated_gate", "default", AutonomyStandard, true},
		{"guarded_live_gate", "bypassPermissions", AutonomyGuarded, false},
	} {
		argv := chatArgs(f.effective, tc.mode, "", false, "", "", f.settings, tc.elevated, false, tc.tier)
		for i, arg := range argv {
			if arg == "--disallowedTools" && i+1 < len(argv) && strings.Contains(argv[i+1], target) {
				t.Errorf("OWNER_SPECIFIC_ALLOW_HIDDEN_BY_NATIVE_WALL: %s still walls %s despite a live gate and strictly more-specific explicit owner Allow", tc.name, target)
			}
		}
	}
	ownerRuleObserveRequest(t, f, "git push origin main", "allow")
	ownerRuleObserveRequest(t, f, "git push origin other", "deny")
	ownerRuleObserveRequest(t, f, "git push origin mainline", "deny")
}

func TestOwnerSpecificAllowNeverRoutesRepositoryDeny(t *testing.T) {
	f := newOwnerRuleGateFixture(t, "deny = [\"git push\"]\nallow = [\"git push origin main\"]", `deny = ["git push"]`, AutonomyGuarded, false)
	target := policy.NormalizeEntry("git push")
	for _, wall := range [][]string{
		policyChatWall(f.effective, true, false, true),
		policyTierWall(f.effective, AutonomyGuarded, true),
	} {
		if !ownerRuleHas(wall, target) {
			t.Errorf("repository Deny disappeared while routing an owner exception: %v", wall)
		}
	}
	ownerRuleObserveRequest(t, f, "git push origin main", "deny")
}

func TestOwnerSpecificAllowNoGateRetainsBroadWall(t *testing.T) {
	eff := policy.EffectiveMerge(policy.Policy{Deny: []string{"git push"}, Allow: []string{"git push origin main"}}, policy.Policy{})
	target := policy.NormalizeEntry("git push")
	for _, wall := range [][]string{
		policyChatWall(eff, false, false, false),
		policyTierWall(eff, AutonomyGuarded, false),
	} {
		if !ownerRuleHas(wall, target) {
			t.Errorf("OWNER_EXCEPTION_REQUIRES_LIVE_GATE: broad Deny missing without any hook receiver: %v", wall)
		}
	}
}

func TestOwnerSpecificAllowNeverLiftsUnarmedHardFloor(t *testing.T) {
	eff := policy.EffectiveMerge(policy.Policy{Deny: []string{"ssh"}, Allow: []string{"ssh fixture-host"}}, policy.Policy{})
	target := policy.NormalizeEntry("ssh")
	for _, wall := range [][]string{
		policyChatWall(eff, true, false, true),
		policyTierWall(eff, AutonomyGuarded, true),
	} {
		if !ownerRuleHas(wall, target) {
			t.Errorf("plain owner Allow silently lifted an unarmed hard floor: %v", wall)
		}
	}
}
