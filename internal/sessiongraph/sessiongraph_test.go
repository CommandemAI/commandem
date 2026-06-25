package sessiongraph

import (
	"strings"
	"testing"
)

func TestBuildGraphTreeAndRoots(t *testing.T) {
	branches := []Branch{
		{Project: "P", Parent: "root", Child: "a", BranchPoint: 3},
		{Project: "P", Parent: "a", Child: "b", BranchPoint: 7},
		{Project: "P", Parent: "root", Child: "c", BranchPoint: 5},
		{Project: "Other", Parent: "x", Child: "y", BranchPoint: 1}, // other project: excluded
	}
	g := BuildGraph("P", branches, nil)

	if len(g.Nodes) != 4 { // root, a, b, c
		t.Fatalf("nodes = %d, want 4: %+v", len(g.Nodes), g.Nodes)
	}
	if len(g.Edges) != 3 {
		t.Fatalf("edges = %d, want 3", len(g.Edges))
	}
	roots := 0
	for _, n := range g.Nodes {
		if n.Root {
			roots++
			if n.ID != "root" {
				t.Errorf("unexpected root %q", n.ID)
			}
		}
	}
	if roots != 1 {
		t.Errorf("roots = %d, want 1 (only 'root')", roots)
	}
	txt := Text(g)
	if !strings.Contains(txt, "root") || !strings.Contains(txt, "└─") {
		t.Errorf("Text missing tree structure:\n%s", txt)
	}
}

func TestBuildGraphEmpty(t *testing.T) {
	g := BuildGraph("P", nil, nil)
	if len(g.Nodes) != 0 || len(g.Edges) != 0 {
		t.Error("empty branches -> empty graph")
	}
	if Text(g) != "(no branches recorded yet)\n" {
		t.Errorf("empty Text = %q", Text(g))
	}
}

func TestDOTValid(t *testing.T) {
	g := BuildGraph("P", []Branch{{Project: "P", Parent: "root", Child: "a", BranchPoint: 2}}, nil)
	dot := DOT(g)
	if !strings.Contains(dot, "digraph sessions") || !strings.Contains(dot, `"root" -> "a"`) {
		t.Errorf("DOT invalid:\n%s", dot)
	}
}

func TestTitleOfLabels(t *testing.T) {
	titleOf := func(id string) string {
		if id == "root" {
			return "the original chat"
		}
		return ""
	}
	g := BuildGraph("P", []Branch{{Project: "P", Parent: "root", Child: "a", BranchPoint: 1}}, titleOf)
	if !strings.Contains(Text(g), "the original chat") {
		t.Errorf("title not applied to node label:\n%s", Text(g))
	}
}
