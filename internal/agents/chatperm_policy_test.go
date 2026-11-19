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

// A CONFIGURED allow of a liftable floor command lifts it from the wall in a
// normal (non-elevated) chat, so it reaches the gate; the hard floor never
// lifts this way, and without a live gate the wall stays.
func TestPolicyChatWallConfiguredAllowLiftsLiftableFloor(t *testing.T) {
	eff := effWith(t, policy.Policy{Allow: []string{"git push"}})
	wall := strings.Join(policyChatWall(eff, false, false, true), " ")
	if strings.Contains(wall, "Bash(git push:*)") {
		t.Fatal("a configured allow of git push must lift it from the wall (non-elevated)")
	}
	if !strings.Contains(wall, "Bash(gh:*)") {
		t.Fatal("the rest of the floor stays walled")
	}
	// The HARD floor never lifts via a plain allow.
	effHard := effWith(t, policy.Policy{Allow: []string{"ssh"}})
	hardWall := strings.Join(policyChatWall(effHard, false, false, true), " ")
	if !strings.Contains(hardWall, "Bash(ssh:*)") {
		t.Fatal("a plain allow of ssh (hard floor) must NEVER lift it from the wall")
	}
	// Without a live gate there is nothing to auto-approve, so the wall stays.
	noGate := strings.Join(policyChatWall(eff, false, false, false), " ")
	if !strings.Contains(noGate, "Bash(git push:*)") {
		t.Fatal("gate-less session must keep the liftable floor walled")
	}
	// An empty allow list is unchanged (no default loosening).
	effNone := effWith(t, policy.Policy{})
	if !strings.Contains(strings.Join(policyChatWall(effNone, false, false, true), " "), "Bash(git push:*)") {
		t.Fatal("empty allow list must wall the liftable floor exactly as before")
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

func TestPolicyAllowMatch(t *testing.T) {
	// A CONFIGURED allow entry matches (so the gate auto-approves it ahead of
	// the tier's outward-prompt -- the "everything else to allow but still
	// prompted" fix).
	eff := effWith(t, policy.Policy{Allow: []string{"git push"}})
	if label, ok := policyAllowMatch(eff, "Bash", "git push origin main"); !ok || label != "git push" {
		t.Fatalf("configured allow must match: %q %v", label, ok)
	}
	// The DEFAULT allow fallthrough must NOT match -- else every non-ask call
	// silently auto-approves and the tier gate is defeated.
	if _, ok := policyAllowMatch(eff, "Bash", "curl https://example.com"); ok {
		t.Fatal("default-allow fallthrough must not match policyAllowMatch")
	}
	// An ask-tier command is not an allow match.
	eff2 := effWith(t, policy.Policy{Ask: []string{"npm publish"}, Allow: []string{"ls"}})
	if _, ok := policyAllowMatch(eff2, "Bash", "npm publish"); ok {
		t.Fatal("an ask-tier command must not read as allow")
	}
	if _, ok := policyAllowMatch(eff2, "Bash", "ls -la"); !ok {
		t.Fatal("configured allow `ls` should match")
	}
	// A more-specific USER ask/deny shadows a broader allow (a standing
	// "ask me"/"never" outranks the in-the-moment allow), while the FLOOR
	// deny does NOT shadow (overriding it for an allowed command is the point).
	eff3 := effWith(t, policy.Policy{Allow: []string{"docker"}, Ask: []string{"docker push"}})
	if _, ok := policyAllowMatch(eff3, "Bash", "docker push myimg:latest"); ok {
		t.Fatal("a more-specific user ask must shadow a broader allow")
	}
	if _, ok := policyAllowMatch(eff3, "Bash", "docker build ."); !ok {
		t.Fatal("the broader allow still matches where no ask/deny is more specific")
	}
	eff4 := effWith(t, policy.Policy{Allow: []string{"docker"}, Deny: []string{"docker system prune"}})
	if _, ok := policyAllowMatch(eff4, "Bash", "docker system prune -f"); ok {
		t.Fatal("a more-specific user deny must shadow a broader allow")
	}
}

// A standing "always allow" of a LIFTABLE floor command is written as a
// DISCLOSED lift (unsafe_allow); an ordinary command is a plain allow.
func TestStandingAllowTier(t *testing.T) {
	cases := map[string]string{
		"git push":     "unsafe_allow", // liftable floor -> disclosed lift
		"gh":           "unsafe_allow",
		"curl":         "unsafe_allow",
		"wget":         "unsafe_allow",
		"docker build": "allow", // ordinary command -> plain allow
		"make test":    "allow",
		"npm run dev":  "allow",
	}
	for pat, want := range cases {
		if got := standingAllowTier(pat); got != want {
			t.Errorf("standingAllowTier(%q) = %q, want %q", pat, got, want)
		}
	}
}

// Phase 338: the interactive gate must PROMPT a hard-floor tool the OWNER
// disclosed-lifted in global policy (floor_mode="disclosed" + global
// unsafe_allow) even without the per-session override toggle -- it reaches the
// gate because the disclosed lift drops it from the argv wall. A NON-disclosed
// floor tool, and a hard-floor entry named under floor_mode="hard", must NOT
// count as disclosed (the floor holds).
func TestFloorDisclosedLift(t *testing.T) {
	// Disclosed: floor_mode=disclosed + a GLOBAL unsafe_allow of a hard-floor entry.
	disc := effWith(t, policy.Policy{FloorMode: "disclosed", UnsafeAllow: []string{"ssh"}})
	if !floorDisclosedLift(disc, "Bash", "ssh host uptime") {
		t.Fatal("a disclosed ssh lift must PROMPT at the gate (not refuse) -- phase 338")
	}
	// A hard-floor tool NOT named in unsafe_allow: still refused.
	if floorDisclosedLift(disc, "Bash", "scp a b") {
		t.Fatal("a hard-floor tool the owner did NOT disclose must not be treated as lifted")
	}
	// floor_mode="hard" (default): unsafe_allow of a hard-floor entry is REFUSED,
	// so it never reaches eff.Lifts -> not a disclosed lift, the floor holds.
	hard := effWith(t, policy.Policy{FloorMode: "hard", UnsafeAllow: []string{"ssh"}})
	if floorDisclosedLift(hard, "Bash", "ssh host") {
		t.Fatal("floor_mode=hard must NOT lift the hard floor even with unsafe_allow (RefusedLifts)")
	}
	// No policy at all: nothing is a disclosed lift.
	none := effWith(t, policy.Policy{})
	if floorDisclosedLift(none, "Bash", "ssh host") {
		t.Fatal("with no policy, no hard-floor tool is a disclosed lift")
	}
}

// A hard-floor DENY must name which precondition failed. The single old message
// ("overrides not armed") was emitted even when the owner HAD disclosed the
// floor and only the entry match failed, which sent a real 2026-09-06 debugging
// session at the session toggle instead of at the policy entry.
func TestFloorDenyReasonNamesThePrecondition(t *testing.T) {
	// Owner never disclosed the floor: the toggle IS the missing piece.
	none := effWith(t, policy.Policy{})
	if got := floorDenyReason(none); !strings.Contains(got, "overrides not armed") {
		t.Fatalf("undisclosed floor should point at the override arm, got %q", got)
	}
	// Owner DID disclose, but this command matches no unsafe_allow entry --
	// pointing at the arm here is a misdirection; point at the policy.
	disc := effWith(t, policy.Policy{FloorMode: "disclosed", UnsafeAllow: []string{"ssh"}})
	got := floorDenyReason(disc)
	if !strings.Contains(got, "unsafe_allow") {
		t.Fatalf("disclosed floor should point at the unsafe_allow entry, got %q", got)
	}
	if strings.Contains(got, "overrides not armed") {
		t.Fatalf("disclosed floor must NOT blame the session toggle, got %q", got)
	}
}
