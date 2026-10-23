package sessiongraph

import (
	"reflect"
	"testing"
)

// These controls preserve existing annotation meaning while the CLI repairs
// when it annotates the final evidence-backed graph. They use existing APIs
// only and do not require transcripts, providers, stores, or learned models.
func TestFinalTopologyPreservesMultigraphIncidence(t *testing.T) {
	g := Graph{
		Nodes: []Node{{ID: "a"}, {ID: "b"}, {ID: "isolated"}},
		Edges: []Edge{
			{Parent: "a", Child: "b", Kind: "branch"},
			{Parent: "a", Child: "b", Kind: "similar", Weight: 0.01},
			// Distinct shared paths are parallel relationships, even though
			// their current display weights and endpoints are identical.
			{Parent: "a", Child: "b", Kind: "shared-file", Weight: 1},
			{Parent: "a", Child: "b", Kind: "shared-file", Weight: 1},
		},
	}
	Annotate(&g)
	for _, node := range g.Nodes {
		wantDegree, wantHub := 4, true
		if node.ID == "isolated" {
			wantDegree, wantHub = 0, false
		}
		if node.Degree != wantDegree || node.Hub != wantHub {
			t.Errorf("multigraph incidence for %s: degree=%d hub=%v, want %d/%v", node.ID, node.Degree, node.Hub, wantDegree, wantHub)
		}
	}
	if g.Nodes[0].Community != g.Nodes[1].Community || g.Nodes[0].Community == g.Nodes[2].Community {
		t.Fatalf("parallel relationships must connect only their endpoints: %+v", g.Nodes)
	}
	if g.Nodes[0].Community != 0 || g.Nodes[2].Community != 1 {
		t.Errorf("community numbering must follow first node appearance: %+v", g.Nodes)
	}
}

func TestFinalTopologyWeakSimilarityBridgeKeepsLineageRoots(t *testing.T) {
	// Disjoint summaries and absent UUID prefixes prevent accidental generated
	// relatedness or inferred lineage. The two branch edges are explicit.
	data := []SessionData{
		{ID: "a", Title: "Cobalt", Summary: "cobalt nebula orbit"},
		{ID: "b", Title: "Tundra", Summary: "tundra quartz glacier"},
		{ID: "c", Title: "Saffron", Summary: "saffron violin tapestry"},
		{ID: "d", Title: "Copper", Summary: "copper meadow lantern"},
	}
	g := Generate("Synthetic", data, []Branch{
		{Project: "Synthetic", Parent: "a", Child: "b", Kind: "branch"},
		{Project: "Synthetic", Parent: "c", Child: "d", Kind: "handoff"},
	}, nil)
	if len(g.Nodes) != 4 || len(g.Edges) != 2 {
		t.Fatalf("invalid control: want exactly two isolated lineage pairs, got %+v", g)
	}
	for _, edge := range g.Edges {
		if edge.Kind != "branch" && edge.Kind != "handoff" {
			t.Fatalf("invalid control: unrequested generated relationship %+v", edge)
		}
	}
	before := map[string]Node{}
	for _, node := range g.Nodes {
		before[node.ID] = node
		wantRoot := node.ID == "a" || node.ID == "c"
		if node.Root != wantRoot || node.Degree != 1 || !node.Hub {
			t.Fatalf("invalid lineage control for %s: %+v", node.ID, node)
		}
	}
	if before["a"].Community != before["b"].Community || before["c"].Community != before["d"].Community || before["a"].Community == before["c"].Community {
		t.Fatalf("invalid control: two lineage components not established: %+v", before)
	}
	// This is an admitted graph relationship, not a Generate threshold test.
	// Even a weak similarity edge joins weak components without creating a
	// lineage parent for c or altering either lineage root.
	g.Edges = append(g.Edges, Edge{Parent: "b", Child: "c", Kind: "similar", Weight: 0.01})
	Annotate(&g)
	community := g.Nodes[0].Community
	for _, node := range g.Nodes {
		wantDegree := 1
		wantHub := node.ID == "b" || node.ID == "c"
		if wantHub {
			wantDegree = 2
		}
		if node.Community != community || node.Root != before[node.ID].Root || node.Degree != wantDegree || node.Hub != wantHub {
			t.Errorf("weak bridge changed annotation/lineage contract for %s: got %+v, previous root=%v, want degree=%d hub=%v community=%d", node.ID, node, before[node.ID].Root, wantDegree, wantHub, community)
		}
	}
}

func TestFinalTopologyMissingEndpointsDoNotContribute(t *testing.T) {
	g := Graph{
		Nodes: []Node{{ID: "a"}, {ID: "b"}, {ID: "isolated"}},
		Edges: []Edge{
			{Parent: "a", Child: "b", Kind: "shared-file", Weight: 1},
			{Parent: "a", Child: "missing", Kind: "branch"},
			{Parent: "missing", Child: "b", Kind: "similar", Weight: 1},
			{Parent: "isolated", Child: "missing", Kind: "shared-file", Weight: 1},
			{Parent: "missing", Child: "also-missing", Kind: "shared-file", Weight: 1},
		},
	}
	Annotate(&g)
	for _, node := range g.Nodes {
		wantDegree, wantHub := 1, true
		if node.ID == "isolated" {
			wantDegree, wantHub = 0, false
		}
		if node.Degree != wantDegree || node.Hub != wantHub {
			t.Errorf("dangling edge contributed for %s: degree=%d hub=%v, want %d/%v", node.ID, node.Degree, node.Hub, wantDegree, wantHub)
		}
	}
	if g.Nodes[0].Community != g.Nodes[1].Community || g.Nodes[0].Community == g.Nodes[2].Community {
		t.Errorf("missing endpoint changed weak components: %+v", g.Nodes)
	}
}

func TestFinalTopologyAnnotationIsIdempotent(t *testing.T) {
	g := Graph{
		Nodes: []Node{
			{ID: "a", Root: true, Degree: 999, Hub: false, Community: 99},
			{ID: "b", Degree: 999, Hub: false, Community: 98},
			{ID: "isolated", Root: true, Degree: 999, Hub: true, Community: 97},
		},
		Edges: []Edge{
			{Parent: "a", Child: "b", Kind: "branch"},
			{Parent: "a", Child: "b", Kind: "shared-file", Weight: 1},
		},
	}
	edgesBefore := append([]Edge(nil), g.Edges...)
	Annotate(&g)
	if g.Nodes[0].Degree != 2 || g.Nodes[1].Degree != 2 || g.Nodes[2].Degree != 0 || !g.Nodes[0].Hub || !g.Nodes[1].Hub || g.Nodes[2].Hub || g.Nodes[0].Community != 0 || g.Nodes[1].Community != 0 || g.Nodes[2].Community != 1 {
		t.Fatalf("stale annotation was not replaced: %+v", g.Nodes)
	}
	nodesOnce := append([]Node(nil), g.Nodes...)
	Annotate(&g)
	if !reflect.DeepEqual(g.Nodes, nodesOnce) || !reflect.DeepEqual(g.Edges, edgesBefore) {
		t.Fatalf("repeat annotation changed nodes or relationships: nodes=%+v edges=%+v", g.Nodes, g.Edges)
	}
	if !g.Nodes[0].Root || g.Nodes[1].Root || !g.Nodes[2].Root {
		t.Errorf("annotation changed lineage-only roots: %+v", g.Nodes)
	}
}
