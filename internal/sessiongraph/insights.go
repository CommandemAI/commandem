package sessiongraph

// Classic, deterministic graph-algorithm insights over the session graph. NOT
// machine learning: cheap, explainable, stdlib-only, O(V+E). Two metrics:
//   - DEGREE CENTRALITY: each node's undirected multigraph incidence (in+out), and the
//     hub flag for the highest-degree node(s) -- ties all flag true. Parallel
//     relations count separately; a self-loop contributes two. Not unique neighbors.
//   - COMMUNITY CLUSTERING: weakly-connected components (union-find over the
//     undirected adjacency), a stable 0-based community id per node, numbered
//     by first-appearance order so the output is deterministic.
//
// Annotate runs after the nodes/edges are built and mutates Node.Degree,
// Node.Hub, and Node.Community in place. It is called by both Generate and
// BuildGraph; callers adding relationships must run it again after attachment.
// All retained edge kinds/weights connect weak components. Community is not
// a topic-confidence label; Root remains separate lineage-only information.

// Annotate computes degree centrality + weakly-connected communities and writes
// them onto g.Nodes. Idempotent given the same graph. Nodes referenced only by
// an edge (never in g.Nodes) are ignored for annotation.
func Annotate(g *Graph) {
	if g == nil || len(g.Nodes) == 0 {
		return
	}
	// Index nodes by id; an edge to an unknown id is skipped (defensive).
	idx := make(map[string]int, len(g.Nodes))
	for i := range g.Nodes {
		idx[g.Nodes[i].ID] = i
	}

	// Union-find over node indices for weakly-connected components. Every edge
	// is treated as undirected for BOTH degree and connectivity.
	parent := make([]int, len(g.Nodes))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]] // path compression
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}

	degree := make([]int, len(g.Nodes))
	for _, e := range g.Edges {
		pi, pok := idx[e.Parent]
		ci, cok := idx[e.Child]
		if !pok || !cok {
			continue
		}
		degree[pi]++
		degree[ci]++
		union(pi, ci)
	}

	// Assign 0-based community ids by FIRST-APPEARANCE order of each root, so
	// the numbering is stable regardless of map iteration.
	community := make([]int, len(g.Nodes))
	rootCommunity := make(map[int]int, len(g.Nodes))
	next := 0
	for i := range g.Nodes {
		r := find(i)
		c, ok := rootCommunity[r]
		if !ok {
			c = next
			next++
			rootCommunity[r] = c
		}
		community[i] = c
	}

	// Hub: the max-degree node(s). Ties all flag true. A graph with no edges
	// has max degree 0 -- flag nothing (an isolated set has no hub).
	maxDeg := 0
	for _, d := range degree {
		if d > maxDeg {
			maxDeg = d
		}
	}
	for i := range g.Nodes {
		g.Nodes[i].Degree = degree[i]
		g.Nodes[i].Community = community[i]
		g.Nodes[i].Hub = maxDeg > 0 && degree[i] == maxDeg
	}
}
