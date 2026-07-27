package policy

import "testing"

// The persona-scoped hardness contract (owner decision 2026-07-27):
// "hard" (default) refuses hard-floor lifts; "disclosed" honors them --
// disclosure machinery intact either way.
func TestFloorModeDisclosedLiftsHardFloor(t *testing.T) {
	g := Policy{UnsafeAllow: []string{"ssh"}}
	eff := EffectiveMerge(g, Policy{})
	if len(eff.RefusedLifts) != 1 {
		t.Fatalf("default mode: ssh lift should be REFUSED, got %+v", eff.RefusedLifts)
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
	if len(eff.RefusedLifts) != 1 {
		t.Fatal("project-level floor_mode was honored -- self-escalation hole reopened")
	}
}
