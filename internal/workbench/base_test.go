package workbench

import "testing"

func TestIsTagged(t *testing.T) {
	if IsTagged(nil) {
		t.Fatal("nil tags must not report tagged")
	}
	if IsTagged([]string{"other"}) {
		t.Fatal("an unrelated tag must not report tagged")
	}
	if !IsTagged([]string{"other", Tag}) {
		t.Fatal("a tag set containing the workbench marker must report tagged")
	}
}

func TestBaseOfLongestPrefixWins(t *testing.T) {
	// a-b-codex must resolve to "a-b", not "a", when both are registered --
	// the same rule SidebarTree.swift and snapshot.mergeWorkbenchState use.
	bases := []string{"a", "a-b"}
	if got := BaseOf("a-b-codex", []string{Tag}, bases); got != "a-b" {
		t.Fatalf("BaseOf = %q, want %q", got, "a-b")
	}
}

func TestBaseOfRequiresTheTag(t *testing.T) {
	// A non-workbench project whose name happens to be dash-prefixed by
	// another registered project must never be folded into it.
	if got := BaseOf("a-b", nil, []string{"a"}); got != "" {
		t.Fatalf("BaseOf on an untagged project = %q, want \"\"", got)
	}
}

func TestBaseOfNoMatchingBase(t *testing.T) {
	if got := BaseOf("orphan-codex", []string{Tag}, []string{"unrelated"}); got != "" {
		t.Fatalf("BaseOf with no matching base = %q, want \"\"", got)
	}
}

func TestBaseOfNeverMatchesItself(t *testing.T) {
	// baseNames may legitimately include the workbench's own name (a caller
	// that didn't pre-filter); it must never be treated as its own base.
	if got := BaseOf("Commandem-codex", []string{Tag}, []string{"Commandem-codex"}); got != "" {
		t.Fatalf("BaseOf matched itself: %q", got)
	}
}

func TestNormalizeProject(t *testing.T) {
	all := []Tagged{
		{Name: "Commandem"},
		{Name: "Commandem-claude-a2aroute", Tags: []string{Tag}},
	}
	if got := NormalizeProject("Commandem-claude-a2aroute", all); got != "Commandem" {
		t.Fatalf("NormalizeProject = %q, want %q", got, "Commandem")
	}
	// A non-workbench project (or a workbench with no registered base)
	// normalizes to itself.
	if got := NormalizeProject("Commandem", all); got != "Commandem" {
		t.Fatalf("NormalizeProject of a base project = %q, want itself", got)
	}
	if got := NormalizeProject("orphan-workbench-claude", all); got != "orphan-workbench-claude" {
		t.Fatalf("NormalizeProject of an orphan workbench = %q, want itself", got)
	}
}

// TestNormalizeProjectNeverPicksAnotherWorkbenchAsBase is Opus audit finding
// 7 on 02d4f03b (PLAUSIBLE): with both "Commandem-codex" and
// "Commandem-codex-hang-audit" registered, the longest dash-prefix match is
// "Commandem-codex" -- itself a workbench, not "Commandem". Only a
// NON-workbench project may serve as a base, matching
// snapshot.mergeWorkbenchState's "bases := non-workbench projects" rule
// (internal/snapshot/snapshot.go) and SidebarTree.swift's parent(of:),
// neither of which consider a workbench a valid base.
func TestNormalizeProjectNeverPicksAnotherWorkbenchAsBase(t *testing.T) {
	all := []Tagged{
		{Name: "Commandem"},
		{Name: "Commandem-codex", Tags: []string{Tag}},
		{Name: "Commandem-codex-hang-audit", Tags: []string{Tag}},
	}
	if got := NormalizeProject("Commandem-codex-hang-audit", all); got != "Commandem" {
		t.Fatalf("NormalizeProject = %q, want the real base %q (not another workbench)", got, "Commandem")
	}
}
