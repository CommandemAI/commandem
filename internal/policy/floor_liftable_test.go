package policy

import (
	"strings"
	"testing"
)

// Mission m-f3cedb8a (owner decision 2026-12-06, restoring 2026-07-18): there
// is no never-liftable tier. Every floor entry lifts from the owner's own
// policy, with no floor_mode switch. A repository's commandem.toml can never
// lift anything (an agent in that repo can write it), and says so.

func hasLift(eff Effective, entry string) bool {
	for _, l := range eff.Lifts {
		if l.Entry == entry {
			return true
		}
	}
	return false
}

func TestOwnerUnsafeAllowLiftsEveryFloorEntry(t *testing.T) {
	for _, entry := range DefaultFloor() {
		friendly := FriendlyName(entry)
		eff := EffectiveMerge(Policy{UnsafeAllow: []string{friendly}}, Policy{})
		if !hasLift(eff, entry) {
			t.Errorf("owner unsafe_allow of %q was not honored; lifts=%+v refused=%+v", friendly, eff.Lifts, eff.RefusedLifts)
			continue
		}
		if len(eff.RefusedLifts) != 0 {
			t.Errorf("owner lift of %q left refusals: %+v", friendly, eff.RefusedLifts)
		}
		disclosed := false
		for _, line := range eff.DisclosureLines() {
			if strings.Contains(line, "floor lifted") && strings.Contains(line, friendly) {
				disclosed = true
			}
		}
		if !disclosed {
			t.Errorf("owner lift of %q is not disclosed: %v", friendly, eff.DisclosureLines())
		}
	}
}

func TestOwnerLiftOfSSHPermitsTheCommand(t *testing.T) {
	eff := EffectiveMerge(Policy{UnsafeAllow: []string{"ssh"}}, Policy{})
	if verdict, _ := eff.Test("ssh build-host uptime"); verdict != "allow" {
		t.Fatalf("lifted ssh = %q, want allow", verdict)
	}
	if verdict, _ := EffectiveMerge(Policy{}, Policy{}).Test("ssh build-host uptime"); verdict != "deny" {
		t.Fatalf("unlifted ssh = %q, want deny", verdict)
	}
}

func TestRepositoryUnsafeAllowIsRefusedAndDisclosed(t *testing.T) {
	for _, entry := range []string{"ssh", "git push", "claude"} {
		eff := EffectiveMerge(Policy{}, Policy{UnsafeAllow: []string{entry}})
		if len(eff.Lifts) != 0 {
			t.Fatalf("repository lift of %q was honored: %+v", entry, eff.Lifts)
		}
		if verdict, _ := eff.Test(entry + " x"); verdict != "deny" {
			t.Fatalf("repository lift of %q changed the verdict to %q", entry, verdict)
		}
		said := false
		for _, line := range eff.DisclosureLines() {
			if strings.Contains(line, "IGNORED") && strings.Contains(line, entry) && strings.Contains(line, "repository") {
				said = true
			}
		}
		if !said {
			t.Errorf("repository lift of %q was ignored silently: %v", entry, eff.DisclosureLines())
		}
	}
}

func TestFloorModeNoLongerGatesOwnerLifts(t *testing.T) {
	// A stale floor_mode = (owner request) in an owner's file must not block a lift.
	eff := EffectiveMerge(Policy{FloorMode: "hard", UnsafeAllow: []string{"aws"}}, Policy{})
	if !hasLift(eff, "Bash(aws:*)") {
		t.Fatalf("floor_mode=hard still blocks an owner lift: %+v", eff.RefusedLifts)
	}
}
