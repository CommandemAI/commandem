package policy

import "testing"

// floor_mode is retired (owner decision 2026-12-06): the owner's global
// unsafe_allow lifts every floor entry whatever the key says, and a PROJECT
// manifest can never lift or set the mode.
func TestFloorModeDisclosedLiftsHardFloor(t *testing.T) {
	g := Policy{UnsafeAllow: []string{"ssh"}}
	eff := EffectiveMerge(g, Policy{})
	if len(eff.RefusedLifts) != 0 || !hasLift(eff, "Bash(ssh:*)") {
		t.Fatalf("default mode: an owner ssh lift must be honored, refused=%+v", eff.RefusedLifts)
	}

	g.FloorMode = "disclosed"
	eff = EffectiveMerge(g, Policy{})
	if len(eff.RefusedLifts) != 0 {
		t.Fatalf("disclosed mode: refusals remain: %+v", eff.RefusedLifts)
	}
	found := false
	for _, l := range eff.Lifts {
		if l.Entry == "Bash(ssh:*)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("disclosed mode: ssh not lifted; lifts=%+v", eff.Lifts)
	}
	if eff.FloorMode != "disclosed" {
		t.Error("Effective must carry the resolved mode for layer 2 + UI")
	}

	// A PROJECT manifest must NEVER set the mode (the 2026-07-24 hole).
	eff = EffectiveMerge(Policy{UnsafeAllow: []string{"ssh"}}, Policy{FloorMode: "disclosed"})
	if eff.FloorMode == "disclosed" {
		t.Fatal("project-level floor_mode was honored -- the repository set owner posture")
	}
}

// Committee audit C2: disclosed mode must not honor a PROJECT-sourced hard-
// floor lift -- global floor_mode + a repo manifest's unsafe_allow was the
// 2026-07-24 self-escalation with an extra step.
func TestDisclosedModeRefusesProjectSourcedHardLift(t *testing.T) {
	g := Policy{FloorMode: "disclosed"}
	proj := Policy{UnsafeAllow: []string{"ssh"}}
	eff := EffectiveMerge(g, proj)
	for _, l := range eff.Lifts {
		if l.Entry == "Bash(ssh:*)" {
			t.Fatal("project-sourced hard-floor lift honored in disclosed mode")
		}
	}
	if len(eff.RefusedLifts) != 1 || eff.RefusedLifts[0].Source != "project" {
		t.Fatalf("refusal not recorded: %+v", eff.RefusedLifts)
	}
	// The GLOBAL source still lifts under disclosed (the owner's posture).
	eff = EffectiveMerge(Policy{FloorMode: "disclosed", UnsafeAllow: []string{"ssh"}}, Policy{})
	found := false
	for _, l := range eff.Lifts {
		if l.Entry == "Bash(ssh:*)" {
			found = true
		}
	}
	if !found {
		t.Error("global-sourced lift refused in disclosed mode")
	}
}
