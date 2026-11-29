package squadron

import (
	"strings"
	"testing"
)

// The 2026-11-28 collision: two workbench lanes edited internal/admiral/steps.go
// and only one was on the squadron, so nothing was flagged.
func TestOutsideLaneOverlapFlagsNonMember(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "claude-4", Dir: "/wb/claude-4", Paths: []string{"internal/admiral/steps.go", "docs/a.md"}}, t0)
	lanes := func(string) []LaneTouch {
		return []LaneTouch{
			{Lane: "claude-5", Dir: "/wb/claude-5", Paths: []string{"internal/admiral/steps.go"}},
			{Lane: "claude-6", Dir: "/wb/claude-6", Paths: []string{"menubar/x.swift"}}, // disjoint control
		}
	}
	v := Derive(s, t0, Deps{ProjectLanes: lanes})
	if len(v.Overlaps) != 1 {
		t.Fatalf("want exactly the claude-5 collision: %+v", v.Overlaps)
	}
	o := v.Overlaps[0]
	if o.OtherKind != OverlapOutsideLane || o.OtherLane != "claude-5" || len(o.Paths) != 1 || o.Paths[0] != "internal/admiral/steps.go" {
		t.Fatalf("overlap: %+v", o)
	}
	for _, want := range []string{"claude-4", "outside lane claude-5", "internal/admiral/steps.go"} {
		if !strings.Contains(o.Reason, want) {
			t.Fatalf("reason %q lacks %q", o.Reason, want)
		}
	}
	if v.Summary.Overlap != 1 {
		t.Fatalf("summary must count the outside overlap: %+v", v.Summary)
	}
	// Control: without the project-lane hook the old member-only result stands.
	if v := Derive(s, t0, Deps{}); len(v.Overlaps) != 0 {
		t.Fatalf("no observation, no outside overlap: %+v", v.Overlaps)
	}
}

func TestOutsideLaneThatIsAMemberIsNotOutside(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Dir: "/wb/a", Paths: []string{"x.go"}}, t0)
	lanes := func(string) []LaneTouch { return []LaneTouch{{Lane: "a", Dir: "/wb/a", Paths: []string{"x.go"}}} }
	if ov := Derive(s, t0, Deps{ProjectLanes: lanes}).Overlaps; len(ov) != 0 {
		t.Fatalf("a member's own workbench is not an outside lane: %+v", ov)
	}
}

func TestOutsideLaneReservedFilesCollideOnDifferentFiles(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Paths: []string{"internal/agents/x.go"}}, t0)
	lanes := func(string) []LaneTouch {
		return []LaneTouch{{Lane: "codex-1", Dir: "/wb/c1", Paths: []string{"internal/agents/y.go"}}}
	}
	ov := Derive(s, t0, Deps{ProjectLanes: lanes}).Overlaps
	if len(ov) != 1 || len(ov[0].Reserved) != 2 || !strings.Contains(ov[0].Reason, "one lane at a time") {
		t.Fatalf("reserved collision: %+v", ov)
	}
}

func TestOutsideOverlapSkipsLeftMembers(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Paths: []string{"x.go"}}, t0)
	_ = s.Leave("a", true, "", t0)
	lanes := func(string) []LaneTouch { return []LaneTouch{{Lane: "z", Dir: "/wb/z", Paths: []string{"x.go"}}} }
	if ov := Derive(s, t0, Deps{ProjectLanes: lanes}).Overlaps; len(ov) != 0 {
		t.Fatalf("a lane that left holds nothing: %+v", ov)
	}
}
