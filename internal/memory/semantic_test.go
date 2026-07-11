package memory

import (
	"math"
	"testing"
	"time"
)

func TestCosine(t *testing.T) {
	cases := []struct {
		a, b []float32
		want float64
	}{
		{[]float32{1, 0, 0}, []float32{1, 0, 0}, 1},
		{[]float32{1, 0, 0}, []float32{0, 1, 0}, 0},
		{[]float32{1, 0}, []float32{-1, 0}, -1},
		{[]float32{1, 2, 3}, []float32{2, 4, 6}, 1}, // same direction, scaled
		{[]float32{1, 0}, []float32{1, 0, 0}, 0},    // length mismatch -> 0
		{[]float32{0, 0}, []float32{1, 1}, 0},       // zero vector -> 0
	}
	for i, c := range cases {
		if got := cosine(c.a, c.b); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("case %d: cosine = %v, want %v", i, got, c.want)
		}
	}
}

func TestRankSemanticOrdersByCosineWithKeywordFallback(t *testing.T) {
	now := time.Now()
	pool := []Entry{
		{ID: "exact", Text: "exact", Embedding: []float32{1, 0, 0}, CreatedAt: now},
		{ID: "close", Text: "close", Embedding: []float32{0.9, 0.1, 0}, CreatedAt: now},
		{ID: "orthogonal", Text: "orthogonal", Embedding: []float32{0, 1, 0}, CreatedAt: now},
		{ID: "keyword", Text: "retry race condition", CreatedAt: now}, // no embedding
	}
	qv := []float32{1, 0, 0}
	got := rankSemantic(pool, qv, []string{"retry"}, now, 10)

	// orthogonal (cosine 0 < floor) is dropped; the rest survive.
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	want := []string{"exact", "close", "keyword"}
	if len(ids) != len(want) {
		t.Fatalf("got %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("rank %d: got %s, want %s (full: %v)", i, ids[i], want[i], ids)
		}
	}
	// The keyword fallback must rank below any real semantic match.
	if got[len(got)-1].ID != "keyword" {
		t.Errorf("keyword fallback should rank last, got order %v", ids)
	}
}

func TestRankSemanticLimitAndFloor(t *testing.T) {
	now := time.Now()
	pool := []Entry{
		{ID: "a", Embedding: []float32{1, 0}, CreatedAt: now},
		{ID: "b", Embedding: []float32{0.95, 0.05}, CreatedAt: now},
		{ID: "weak", Embedding: []float32{0.1, 0.99}, CreatedAt: now}, // cosine ~0.1 < floor
	}
	got := rankSemantic(pool, []float32{1, 0}, nil, now, 1)
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("limit/floor: got %v, want [a]", got)
	}
}

func TestEmbedAvailableEnv(t *testing.T) {
	t.Setenv("COMMANDEM_EMBED_URL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	if EmbedAvailable() {
		t.Error("no config -> not available")
	}
	t.Setenv("COMMANDEM_EMBED_URL", "http://localhost:1234/v1")
	t.Setenv("COMMANDEM_EMBED_MODEL", "nomic-embed-text")
	if !EmbedAvailable() {
		t.Error("url+model -> available")
	}
}
