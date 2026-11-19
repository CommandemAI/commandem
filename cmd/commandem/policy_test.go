package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// applyFloorLift is the core of `policy disable-floor` / `restore-floor`:
// disable unions the whole shipped floor into unsafe_allow; restore removes
// it. Non-floor entries are preserved either way.
func TestApplyFloorLift(t *testing.T) {
	floor := policy.DefaultFloor()

	// Disable from empty: unsafe_allow becomes exactly the floor.
	got := applyFloorLift(nil, true)
	if len(got) != len(floor) {
		t.Fatalf("disable from empty: got %d entries, want %d", len(got), len(floor))
	}
	// Every floor entry must now be present (order-independent check).
	set := map[string]bool{}
	for _, e := range got {
		set[e] = true
	}
	for _, f := range floor {
		if !set[f] {
			t.Errorf("disable: floor entry %q missing from result", f)
		}
	}

	// Restore from a fully-disabled list returns to empty.
	if back := applyFloorLift(got, false); len(back) != 0 {
		t.Errorf("restore from full-lift: got %v, want empty", back)
	}

	// A user's NON-floor unsafe_allow entry survives both operations.
	const custom = "docker push" // not in the floor
	dis := applyFloorLift([]string{custom}, true)
	if !sliceHas(dis, custom) {
		t.Errorf("disable dropped the custom entry %q", custom)
	}
	if len(dis) != len(floor)+1 {
		t.Errorf("disable: got %d, want floor+1 (%d)", len(dis), len(floor)+1)
	}
	res := applyFloorLift(dis, false)
	if !sliceHas(res, custom) {
		t.Errorf("restore dropped the custom entry %q", custom)
	}
	if len(res) != 1 {
		t.Errorf("restore: got %d entries, want just the custom one", len(res))
	}

	// Idempotent: disabling an already-disabled list adds no duplicates.
	if again := applyFloorLift(got, true); len(again) != len(got) {
		t.Errorf("disable is not idempotent: %d -> %d", len(got), len(again))
	}
}

func sliceHas(s []string, want string) bool {
	for _, v := range s {
		if v == want {
			return true
		}
	}
	return false
}

// The decision-log export's "why" mapping (Gartner transparency lever): each
// internal gate kind renders as a plain, disclosed reason -- a disclosed
// hard-floor lift reads differently from an un-lifted denial, and an
// auto-approve reads as reversible/local.
func TestAuditWhyReadsAsPlainReason(t *testing.T) {
	cases := []struct {
		kind, decision, want string
	}{
		{"override", "allow", "hard-floor lift"},
		{"override", "deny", "not lifted"},
		{"elevated", "allow", "liftable-floor tool, permitted"},
		{"ask", "deny", "ask-tier"},
		{"session-allow", "allow", "always-allowed this session"},
		{"gate", "allow", "auto-approved"},
		{"", "deny", "gated"},
	}
	for _, c := range cases {
		got := auditWhy(c.kind, c.decision)
		if !strings.Contains(got, c.want) {
			t.Errorf("auditWhy(%q,%q) = %q; want it to contain %q", c.kind, c.decision, got, c.want)
		}
	}
}
