package memory

// The memory GRAPH (the "cross-session memory graph" from the v2 roadmap
// brainstorm): the flat recall store, viewed as nodes + edges. Each lesson is a
// node; edges connect related lessons -- a SEMANTIC edge when their embeddings
// are close (cosine), else a TOPIC edge when they share tags. It turns "a list
// of lessons" into "how my lessons relate ACROSS projects", which is the moat
// made visible. Pure transform over the existing entries; rendered as text
// (terminal) or DOT (pipe to graphviz to actually see it).

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/strutil"
)

// graphSimilarThreshold is the cosine floor for a "similar" (semantic) edge.
// Below it, two embedded lessons are treated as unrelated (a topic edge may
// still link them if they share tags).
const graphSimilarThreshold = 0.55

// GraphNode is one memory entry as a node.
type GraphNode struct {
	ID      string   `json:"id"`
	Project string   `json:"project"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Tags    []string `json:"tags,omitempty"`
}

// GraphEdge links two related entries. Kind is "similar" (semantic, cosine) or
// "topic" (shared tags); Weight is the cosine, or the shared-tag count.
type GraphEdge struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Kind   string  `json:"kind"`
	Weight float64 `json:"weight"`
}

// Graph is the node/edge view of the memory store.
type Graph struct {
	Nodes          []GraphNode `json:"nodes"`
	Edges          []GraphEdge `json:"edges"`
	RebuildCommand string      `json:"rebuild_command,omitempty"`
}

// BuildGraph turns entries into a relationship graph: one edge per related pair,
// SEMANTIC preferred (both embedded + cosine >= threshold), else TOPIC when they
// share tags. Pure (no I/O) -- unit-tested with fixture entries. O(n^2) over a
// sparse store is fine.
func BuildGraph(entries []Entry) Graph {
	g := Graph{Nodes: make([]GraphNode, 0, len(entries))}
	for _, e := range entries {
		if len(e.Embedding) > 0 && (e.EmbeddingSpace == nil || !e.EmbeddingSpace.Compatible(*e.EmbeddingSpace) ||
			ValidateVector(e.Embedding, e.EmbeddingSpace.Dimensions) != nil) {
			g.RebuildCommand = "commandem recall --reindex"
		}
		g.Nodes = append(g.Nodes, GraphNode{
			ID: e.ID, Project: e.Project, Kind: e.Kind, Text: e.Text, Tags: e.Tags,
		})
	}
	for i := 0; i < len(entries); i++ {
		for j := i + 1; j < len(entries); j++ {
			a, b := entries[i], entries[j]
			if len(a.Embedding) > 0 && len(b.Embedding) > 0 {
				compatible := a.EmbeddingSpace != nil && b.EmbeddingSpace != nil &&
					a.EmbeddingSpace.Compatible(*b.EmbeddingSpace) &&
					ValidateVector(a.Embedding, a.EmbeddingSpace.Dimensions) == nil &&
					ValidateVector(b.Embedding, b.EmbeddingSpace.Dimensions) == nil
				if !compatible {
					g.RebuildCommand = "commandem recall --reindex"
				} else if c := cosine(a.Embedding, b.Embedding); c >= graphSimilarThreshold {
					g.Edges = append(g.Edges, GraphEdge{From: a.ID, To: b.ID, Kind: "similar", Weight: c})
					continue
				}
			}
			if n := sharedTags(a.Tags, b.Tags); n > 0 {
				g.Edges = append(g.Edges, GraphEdge{From: a.ID, To: b.ID, Kind: "topic", Weight: float64(n)})
			}
		}
	}
	return g
}

func sharedTags(a, b []string) int {
	set := map[string]bool{}
	for _, t := range a {
		set[strings.ToLower(strings.TrimSpace(t))] = true
	}
	n := 0
	for _, t := range b {
		if set[strings.ToLower(strings.TrimSpace(t))] {
			n++
		}
	}
	return n
}

// Text renders a readable adjacency view for the terminal: each lesson, then the
// lessons it relates to (with the edge kind). Grouped nothing-fancy; the DOT
// form is for real visualization.
func (g Graph) Text() string {
	adj := map[string][]string{}
	byID := map[string]GraphNode{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}
	link := func(from, to, kind string) {
		t := byID[to]
		adj[from] = append(adj[from], fmt.Sprintf("[%s] %s (%s)", t.Project, strutil.Ellipsis(t.Text, 50), kind))
	}
	for _, e := range g.Edges {
		link(e.From, e.To, e.Kind)
		link(e.To, e.From, e.Kind)
	}
	var b strings.Builder
	for _, n := range g.Nodes {
		fmt.Fprintf(&b, "• [%s · %s] %s\n", n.Project, n.Kind, strutil.Ellipsis(n.Text, 80))
		for _, l := range adj[n.ID] {
			fmt.Fprintf(&b, "    ~ %s\n", l)
		}
	}
	if len(g.Edges) == 0 {
		b.WriteString("\n(no relationships found -- add more lessons or `recall --reindex` for semantic links)\n")
	}
	if g.RebuildCommand != "" {
		fmt.Fprintf(&b, "\nStored embeddings are unbound, incompatible or invalid; explicitly rebuild with `%s` for compatible semantic links.\n", g.RebuildCommand)
	}
	return b.String()
}

// DOT renders the graph in graphviz DOT, clustered by project, so it can be SEEN:
//
//	commandem recall --graph --format dot | dot -Tpng > memory.png
//
// Semantic edges are solid, topic edges dashed.
func (g Graph) DOT() string {
	var b strings.Builder
	b.WriteString("graph memory {\n  node [shape=box, style=rounded, fontsize=10];\n")
	byProj := map[string][]GraphNode{}
	var projOrder []string
	for _, n := range g.Nodes {
		if _, ok := byProj[n.Project]; !ok {
			projOrder = append(projOrder, n.Project)
		}
		byProj[n.Project] = append(byProj[n.Project], n)
	}
	sort.Strings(projOrder)
	for ci, proj := range projOrder {
		fmt.Fprintf(&b, "  subgraph cluster_%d {\n    label=%q; style=rounded; color=gray;\n", ci, proj)
		for _, n := range byProj[proj] {
			fmt.Fprintf(&b, "    %q [label=%q];\n", n.ID, n.Kind+": "+strutil.Ellipsis(n.Text, 40))
		}
		b.WriteString("  }\n")
	}
	for _, e := range g.Edges {
		style := "solid"
		if e.Kind == "topic" {
			style = "dashed"
		}
		fmt.Fprintf(&b, "  %q -- %q [style=%s];\n", e.From, e.To, style)
	}
	b.WriteString("}\n")
	return b.String()
}
