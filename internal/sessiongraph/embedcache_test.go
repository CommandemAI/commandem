package sessiongraph

import (
	"path/filepath"
	"testing"
)

func TestEmbeddingCacheReusesUnchangedSummaryAcrossReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "embeddings.json")
	calls := 0
	backend := func(string) ([]float32, error) { calls++; return []float32{1, 2, 3}, nil }
	cache := LoadEmbeddingCache(path, "apple:v1")
	if _, err := cache.Embed("same summary", backend); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Embed("same summary", backend); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || cache.Hits != 1 || cache.Misses != 1 {
		t.Fatalf("calls/hits/misses = %d/%d/%d", calls, cache.Hits, cache.Misses)
	}
	if err := cache.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded := LoadEmbeddingCache(path, "apple:v1")
	if _, err := reloaded.Embed("same summary", backend); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || reloaded.Hits != 1 {
		t.Fatalf("disk cache missed: calls=%d hits=%d", calls, reloaded.Hits)
	}

	changedModel := LoadEmbeddingCache(path, "apple:v2")
	if _, err := changedModel.Embed("same summary", backend); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("model namespace reused stale vector: calls=%d", calls)
	}
}
