package memory

import (
	"strings"
	"testing"
)

func TestBuildGraphSemanticAndTopicEdges(t *testing.T) {
	t.Setenv("COMMANDEM_EMBED_MODEL", "synthetic-graph")
	t.Setenv("COMMANDEM_EMBED_URL", "http://unused.invalid/graph/v1")
	configured, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	space, err := configured.WithDimensions(3)
	if err != nil {
		t.Fatal(err)
	}
	// a~b: near-parallel embeddings (cosine ~0.998) -> a "similar" edge.
	// c: orthogonal embedding + different tag -> unconnected.
	entries := []Entry{
		{ID: "a", Project: "p1", Kind: "fix", Text: "mutex on stdin queue", Tags: []string{"concurrency"}, Embedding: []float32{1, 0, 0}},
		{ID: "b", Project: "p2", Kind: "fix", Text: "race in the queue", Tags: []string{"concurrency"}, Embedding: []float32{0.95, 0.05, 0}},
		{ID: "c", Project: "p3", Kind: "note", Text: "unrelated ui thing", Tags: []string{"ui"}, Embedding: []float32{0, 1, 0}},
	}
	for i := range entries {
		entries[i].EmbeddingSpace = &space
	}
	g := BuildGraph(entries)
	if len(g.Nodes) != 3 {
		t.Fatalf("nodes = %d, want 3", len(g.Nodes))
	}
	if len(g.Edges) != 1 || g.Edges[0].Kind != "similar" {
		t.Fatalf("want one 'similar' edge, got %+v", g.Edges)
	}

	// No embeddings: a TOPIC edge forms from shared tags (perf), and the
	// ui-only entry stays unconnected.
	noEmbed := []Entry{
		{ID: "x", Project: "p1", Text: "slow query", Tags: []string{"db", "perf"}},
		{ID: "y", Project: "p2", Text: "n+1 calls", Tags: []string{"perf"}},
		{ID: "z", Project: "p3", Text: "button color", Tags: []string{"ui"}},
	}
	g2 := BuildGraph(noEmbed)
	if len(g2.Edges) != 1 || g2.Edges[0].Kind != "topic" {
		t.Fatalf("want one 'topic' edge, got %+v", g2.Edges)
	}

	// Renderers don't panic + carry the structure.
	if !strings.Contains(g.DOT(), "graph memory {") {
		t.Error("DOT output malformed")
	}
	if !strings.Contains(g2.Text(), "~ ") {
		t.Error("Text should render an adjacency link")
	}
	if !strings.Contains(BuildGraph(nil).Text(), "no relationships") {
		t.Error("empty graph should explain itself")
	}
}

func TestSharedTags(t *testing.T) {
	if sharedTags([]string{"A", "b"}, []string{"a", "c"}) != 1 { // case-insensitive
		t.Error("expected 1 shared tag (case-insensitive)")
	}
	if sharedTags([]string{"x"}, []string{"y"}) != 0 {
		t.Error("expected 0 shared tags")
	}
}
