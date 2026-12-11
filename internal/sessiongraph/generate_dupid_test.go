package sessiongraph

import "testing"

// A session discovered under two accounts must yield one node per id.
func TestGenerateNeverEmitsDuplicateNodeIDs(t *testing.T) {
	data := []SessionData{
		{ID: "s1", Title: "first", Source: "claude", Account: "a", Summary: "alpha beta"},
		{ID: "s1", Title: "second", Source: "claude", Account: "b", Summary: "alpha beta"},
		{ID: "s2", Title: "other", Source: "claude", Account: "a", Summary: "gamma"},
	}
	for _, project := range []string{"P", ""} {
		g := Generate(project, data, nil, nil)
		seen := map[string]bool{}
		for _, n := range g.Nodes {
			if seen[n.ID] {
				t.Fatalf("project %q: duplicate node id %s", project, n.ID)
			}
			seen[n.ID] = true
		}
		if project == "P" && len(g.Nodes) != 2 {
			t.Fatalf("want 2 nodes, got %d", len(g.Nodes))
		}
	}
}
