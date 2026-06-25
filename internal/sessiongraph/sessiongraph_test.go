package sessiongraph

import (
	"strings"
	"testing"
	"time"
)

// TestGenerateInfersBranchAndSimilar is the "process existing sessions ->
// edges" core: a shared UUID prefix becomes a branch edge (parent = earlier
// divergence), and related summaries become a similar edge -- with NO recorded
// lineage and NO embed model (keyword-overlap fallback).
func TestGenerateInfersBranchAndSimilar(t *testing.T) {
	now := time.Now()
	a := SessionData{ID: "aaa", Title: "fix the retry race",
		Summary: "fix the retry race missing mutex stdin queue",
		UUIDs:   []string{"u1", "u2", "u3a"},
		Times:   []time.Time{now, now.Add(time.Minute), now.Add(2 * time.Minute)}}
	b := SessionData{ID: "bbb", Title: "fix the retry race edited",
		Summary: "fix the retry race missing mutex stdin queue edited again",
		UUIDs:   []string{"u1", "u2", "u3b"},
		Times:   []time.Time{now, now.Add(time.Minute), now.Add(5 * time.Minute)}}
	c := SessionData{ID: "ccc", Title: "design the parser",
		Summary: "design the recursive descent parser grammar tokens",
		UUIDs:   []string{"x1", "x2"}, Times: []time.Time{now, now}}

	g := Generate("P", []SessionData{a, b, c}, nil, nil) // nil embed -> keyword overlap
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(g.Nodes))
	}
	branch, similar := 0, 0
	for _, e := range g.Edges {
		switch e.Kind {
		case "branch":
			branch++
			if e.Parent != "aaa" || e.Child != "bbb" || e.BranchPoint != 2 {
				t.Errorf("branch edge = %+v, want aaa->bbb @2 (a diverged earlier)", e)
			}
		case "similar":
			similar++
		}
	}
	if branch != 1 {
		t.Errorf("branch edges = %d, want 1 (the a/b rewind)", branch)
	}
	if similar < 1 {
		t.Errorf("similar edges = %d, want >=1 (a~b share a topic)", similar)
	}
}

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
	if Text(g) != "(no sessions)\n" {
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
