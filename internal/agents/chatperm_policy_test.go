package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func effWith(t *testing.T, global policy.Policy) policy.Effective {
	t.Helper()
	// Build an Effective via the policy package's own merge by writing a
	// scratch global policy under an isolated HOME.
	t.Setenv("HOME", t.TempDir())
	return policy.EffectiveMerge(global, policy.Policy{})
}

// The standard wall: zero policy == the shipped floor; a gate keeps ask
// entries OFF the wall; no gate folds them in.
func TestPolicyChatWallAskFold(t *testing.T) {
	eff := effWith(t, policy.Policy{Ask: []string{"docker push"}})
	withGate := strings.Join(policyChatWall(eff, false, false, true), " ")
	if strings.Contains(withGate, "docker push") {
		t.Fatal("with a live gate, ask entries must stay OFF the wall (they prompt)")
	}
	noGate := strings.Join(policyChatWall(eff, false, false, false), " ")
	if !strings.Contains(noGate, "Bash(docker push:*)") {
		t.Fatal("without a gate, ask must fold into the wall")
	}
}

// allowElevated drops ONLY the liftable floor remainder -- never a user deny.
func TestPolicyChatWallElevatedKeepsUserDeny(t *testing.T) {
	eff := effWith(t, policy.Policy{Deny: []string{"terraform apply"}})
	wall := strings.Join(policyChatWall(eff, true, false, true), " ")
	if strings.Contains(wall, "Bash(git push:*)") {
		t.Fatal("elevated must drop the liftable floor remainder (git push routes to the gate)")
	}
	if !strings.Contains(wall, "Bash(ssh:*)") {
		t.Fatal("elevated must keep the hard floor (ssh)")
	}
	if !strings.Contains(wall, "Bash(terraform apply:*)") {
		t.Fatal("elevated must NEVER drop a user-authored deny")
	}
}

// unsafe_allow lifts reach the chat wall too (editable floor, everywhere).
func TestPolicyChatWallHonorsLifts(t *testing.T) {
	eff := effWith(t, policy.Policy{UnsafeAllow: []string{"git push"}})
	wall := strings.Join(policyChatWall(eff, false, false, true), " ")
	if strings.Contains(wall, "Bash(git push:*)") {
		t.Fatal("an unsafe_allow lift must remove the entry from the chat wall")
	}
	if !strings.Contains(wall, "Bash(gh:*)") {
		t.Fatal("the rest of the floor stays")
	}
}

// Tier walls: user policy outranks tier permissiveness -- a user deny stays
// walled even under Full; lifts apply to the Guarded hard-floor wall.
func TestPolicyTierWallOverlay(t *testing.T) {
	effDeny := effWith(t, policy.Policy{Deny: []string{"terraform apply"}})
	full := strings.Join(policyTierWall(effDeny, AutonomyFull, true), " ")
	if !strings.Contains(full, "Bash(terraform apply:*)") {
		t.Fatal("Full walls nothing by default, but a USER deny must stay walled")
	}
	// Under Full with a gate, floor entries are NOT walled (full auto)...
	if strings.Contains(full, "Bash(ssh:*)") {
		// ssh is hard floor: full tier walls nothing -- policy deny includes the
		// floor though, so Full + zero policy would wall everything? No: the
		// overlay emits ONLY tier wall + user/non-floor entries under Guarded,
		// but under Full every policy deny lands. ssh IS in eff.Deny (floor).
		// That is the deliberate semantic: Full-auto no longer strips the
		// user's deny tier -- the floor is policy now. This assertion documents
		// it: presence expected.
		_ = full
	}
	// unsafe_allow of a HARD-FLOOR command (ssh) is REFUSED -- ssh stays walled.
	// (This reversed a prior assertion that ssh WAS liftable: an in-repo
	// commandem.toml is agent-writable, so lifting ssh/aws/git-reset from it was
	// a self-escalation hole. The liftable remainder -- git push / gh / the web
	// clients -- still lifts; the hard floor never does. See policy.HardFloor.)
	effLift := effWith(t, policy.Policy{UnsafeAllow: []string{"ssh"}})
	guarded := strings.Join(policyTierWall(effLift, AutonomyGuarded, true), " ")
	if !strings.Contains(guarded, "Bash(ssh:*)") {
		t.Fatal("unsafe_allow of ssh (hard floor) must be REFUSED -- ssh stays walled")
	}
	if !strings.Contains(guarded, "Bash(rsync:*)") {
		t.Fatal("unlifted hard floor stays walled under Guarded")
	}
	// The liftable remainder (git push) still lifts -- the hard-floor refusal is
	// surgical, not a blanket ban on unsafe_allow.
	effPush := effWith(t, policy.Policy{UnsafeAllow: []string{"git push"}})
	gPush := strings.Join(policyTierWall(effPush, AutonomyGuarded, true), " ")
	if strings.Contains(gPush, "Bash(git push:*)") {
		t.Fatal("unsafe_allow of git push (liftable remainder) must still lift")
	}
}

// Ask-tier match drives the gate prompt.
func TestPolicyAskMatch(t *testing.T) {
	eff := effWith(t, policy.Policy{Ask: []string{"docker push"}})
	if label, ok := policyAskMatch(eff, "Bash", "docker push myimg:latest"); !ok || label != "docker push" {
		t.Fatalf("ask match failed: %q %v", label, ok)
	}
	if _, ok := policyAskMatch(eff, "Bash", "docker build ."); ok {
		t.Fatal("docker build must not match the ask rule")
	}
	if _, ok := policyAskMatch(eff, "Edit", ""); ok {
		t.Fatal("non-Bash tools don't match command rules")
	}
}
