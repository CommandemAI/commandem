package agents

import (
	"reflect"
	"testing"
)

func TestAutonomyTierParseString(t *testing.T) {
	for _, tc := range []struct {
		s string
		w AutonomyTier
	}{
		{"guarded", AutonomyGuarded},
		{"guarded-web", AutonomyGuardedWeb},
		{"full", AutonomyFull},
		{"standard", AutonomyStandard},
		{"", AutonomyStandard},
		{"bogus", AutonomyStandard},
	} {
		if got := ParseAutonomyTier(tc.s); got != tc.w {
			t.Errorf("ParseAutonomyTier(%q)=%v want %v", tc.s, got, tc.w)
		}
		if tc.w != AutonomyStandard && tc.w.String() != tc.s {
			t.Errorf("%v.String()=%q want %q", tc.w, tc.w.String(), tc.s)
		}
	}
}

func TestShouldPrompt(t *testing.T) {
	cases := []struct {
		name string
		tier AutonomyTier
		tool string
		cmd  string
		want bool
	}{
		// Reversible/local -> never prompt in any tier.
		{"guarded local ls", AutonomyGuarded, "Bash", "ls -la", false},
		{"guarded local build", AutonomyGuarded, "Bash", "go build ./...", false},
		{"guarded edit", AutonomyGuarded, "Edit", "", false},
		{"guarded commit", AutonomyGuarded, "Bash", "git commit -m x", false},

		// Liftable outward -> prompt under Guarded.
		{"guarded git push", AutonomyGuarded, "Bash", "git push origin main", true},
		{"guarded gh", AutonomyGuarded, "Bash", "gh pr create", true},
		{"guarded curl", AutonomyGuarded, "Bash", "curl https://x", true},
		{"guarded wget", AutonomyGuarded, "Bash", "wget https://x", true},
		{"guarded WebFetch", AutonomyGuarded, "WebFetch", "", true},

		// GuardedWeb: web reads auto-approve, mutating outward still prompts.
		{"web curl auto", AutonomyGuardedWeb, "Bash", "curl https://x", false},
		{"web wget auto", AutonomyGuardedWeb, "Bash", "wget https://x", false},
		{"web WebFetch auto", AutonomyGuardedWeb, "WebFetch", "", false},
		{"web git push prompts", AutonomyGuardedWeb, "Bash", "git push", true},
		{"web gh prompts", AutonomyGuardedWeb, "Bash", "gh release", true},

		// Hard floor: never classified as prompt here (walled via blockedTools).
		{"guarded git reset not-prompt", AutonomyGuarded, "Bash", "git reset --hard", false},
		{"guarded ssh not-prompt", AutonomyGuarded, "Bash", "ssh host", false},
		{"guarded aws not-prompt", AutonomyGuarded, "Bash", "aws s3 cp x y", false},
		{"guarded npm publish not-prompt", AutonomyGuarded, "Bash", "npm publish", false},

		// Standard + Full never prompt via this path.
		{"standard git push", AutonomyStandard, "Bash", "git push", false},
		{"full git push", AutonomyFull, "Bash", "git push", false},
		{"full anything", AutonomyFull, "Bash", "aws s3 cp", false},
	}
	for _, tc := range cases {
		if got := tc.tier.ShouldPrompt(tc.tool, tc.cmd); got != tc.want {
			t.Errorf("%s: ShouldPrompt(%q,%q) tier=%v = %v want %v",
				tc.name, tc.tool, tc.cmd, tc.tier, got, tc.want)
		}
	}
}

func TestBlockedToolsIsHardFloor(t *testing.T) {
	// Guarded / GuardedWeb wall exactly the hard floor.
	var wantFloor []string
	for _, e := range RiskyToolDenylist {
		if denylistProtectedFloor[e] {
			wantFloor = append(wantFloor, e)
		}
	}
	for _, tier := range []AutonomyTier{AutonomyGuarded, AutonomyGuardedWeb} {
		if got := tier.blockedTools(); !reflect.DeepEqual(got, wantFloor) {
			t.Errorf("%v.blockedTools()=%v want hard floor %v", tier, got, wantFloor)
		}
	}
	// Full blocks nothing (true full auto); Standard uses the legacy path (nil).
	if got := AutonomyFull.blockedTools(); got != nil {
		t.Errorf("Full.blockedTools()=%v want nil", got)
	}
	if got := AutonomyStandard.blockedTools(); got != nil {
		t.Errorf("Standard.blockedTools()=%v want nil", got)
	}
}

// Safety invariant: no hard-floor command is EVER auto-approvable through a
// classification that would let it reach claude un-walled. A guarded tier must
// return ShouldPrompt=false for hard-floor commands (they don't prompt), which
// is only safe BECAUSE blockedTools walls them -- assert both halves together.
func TestHardFloorNeverReachesAgentInGuarded(t *testing.T) {
	floorSamples := []string{
		"git reset --hard", "git rebase -i", "git remote add x y", "git tag v1",
		"ssh host", "scp a b", "rsync -a a b", "nc -l 1", "npm publish",
		"cargo publish", "aws s3 cp x y", "gcloud auth", "az login",
	}
	walled := map[string]bool{}
	for _, e := range AutonomyGuarded.blockedTools() {
		walled[e] = true
	}
	// A hard-floor command must NEVER be routed to a prompt: it is walled by
	// --disallowedTools (blockedTools) and never reaches the hook. ShouldPrompt
	// returning false here is only SAFE because of that wall -- assert both.
	for _, cmd := range floorSamples {
		if AutonomyGuarded.ShouldPrompt("Bash", cmd) {
			t.Errorf("hard-floor %q must not be routed to a prompt (it must be walled)", cmd)
		}
		if AutonomyGuardedWeb.ShouldPrompt("Bash", cmd) {
			t.Errorf("hard-floor %q must not be routed to a prompt under GuardedWeb", cmd)
		}
	}
	// The canonical walled entries are present in the wall.
	for _, e := range []string{"Bash(git reset:*)", "Bash(ssh:*)", "Bash(aws:*)", "Bash(npm publish:*)"} {
		if !walled[e] {
			t.Errorf("expected %q walled in Guarded.blockedTools()", e)
		}
	}
}
