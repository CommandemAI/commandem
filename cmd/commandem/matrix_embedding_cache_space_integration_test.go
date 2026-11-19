package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Candidate-only integration coverage; this is separate from the unchanged
// existing-API baseline. Real production graph generation creates the cache.
// Only then is one known-space persisted row damaged in the private fixture.
func TestMatrixEmbeddingCacheSpaceIntegrationMalformedRowHasLocalFallbackWithoutRetry(t *testing.T) {
	for _, kind := range []string{"wrong_dimension", "empty_vector", "zero_vector", "missing_bound_space", "foreign_bound_space"} {
		t.Run(kind, func(t *testing.T) {
			f := newMatrixEmbeddingSpaceBaseline(t)
			data := matrixEmbeddingSpaceIntegrationData()
			first := matrixEmbeddingSpaceIntegrationBuild(data)
			matrixEmbeddingSpaceIntegrationAssertHealthy(t, first, 3, 0)
			if f.calls(t) != 3 {
				t.Fatalf("INVALID_FIXTURE: initial real helper deliveries=%d, want3", f.calls(t))
			}
			path := filepath.Join(f.state, "session_graph_embeddings.json")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var disk map[string]json.RawMessage
			if err := json.Unmarshal(original, &disk); err != nil {
				t.Fatal(err)
			}
			var schema int
			var configured memory.EmbeddingSpace
			if err := json.Unmarshal(disk["schema_version"], &schema); err != nil || schema != 2 {
				t.Fatalf("INVALID_FIXTURE: cache not explicit-space v2: schema=%d err=%v", schema, err)
			}
			if err := json.Unmarshal(disk["configured_space"], &configured); err != nil || configured.Dimensions != 0 || !configured.SameConfiguration(f.space(t)) {
				t.Fatalf("INVALID_FIXTURE: cache header does not retain the configured snapshot: %v", err)
			}
			descriptor, err := json.Marshal(configured)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte("configured-space-v2:" + string(descriptor) + "\x00" + data[0].Summary))
			key := hex.EncodeToString(sum[:])
			var rows map[string]json.RawMessage
			if err := json.Unmarshal(disk["entries"], &rows); err != nil || len(rows) != 3 {
				t.Fatalf("INVALID_FIXTURE: private cache does not hold all3 generated summaries: entries=%d err=%v", len(rows), err)
			}
			var bad map[string]json.RawMessage
			if err := json.Unmarshal(rows[key], &bad); err != nil {
				t.Fatalf("INVALID_FIXTURE: computed key did not select the real first summary: %v", err)
			}
			var bound memory.EmbeddingSpace
			if err := json.Unmarshal(bad["embedding_space"], &bound); err != nil || bound.Dimensions != 2 || !configured.SameConfiguration(bound) {
				t.Fatalf("INVALID_FIXTURE: actual generated row is not bound to observed dimensions2: %v", err)
			}
			switch kind {
			case "wrong_dimension":
				bad["vector"] = json.RawMessage(`[1]`)
			case "empty_vector":
				bad["vector"] = json.RawMessage(`[]`)
			case "zero_vector":
				bad["vector"] = json.RawMessage(`[0,0]`)
			case "missing_bound_space":
				delete(bad, "embedding_space")
			case "foreign_bound_space":
				bound.ModelHash = "sha256:" + strings.Repeat("e", 64)
				if bound.SameConfiguration(configured) {
					t.Fatal("INVALID_FIXTURE: foreign model hash collided")
				}
				bad["embedding_space"], err = json.Marshal(bound)
				if err != nil {
					t.Fatal(err)
				}
			}
			rows[key], err = json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}
			disk["entries"], err = json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			poisoned, err := json.Marshal(disk)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, poisoned, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			got := matrixEmbeddingSpaceIntegrationBuild(data)
			if f.calls(t) != 0 {
				t.Errorf("malformed known row triggered a forbidden backend retry: calls=%d", f.calls(t))
			}
			if got.Stats == nil || got.Stats.EmbeddingHits != 2 || got.Stats.EmbeddingMisses != 0 {
				t.Errorf("only two admitted rows may count as hits, none as regenerated misses: %+v", got.Stats)
			}
			observation := got.Stats.EmbeddingCache
			wantRefusal := "cached_vector_invalid"
			if kind == "missing_bound_space" || kind == "foreign_bound_space" {
				wantRefusal = "cached_space_mismatch"
			}
			if observation == nil || observation.SchemaVersion != 1 || observation.NamespaceState != "compatible" || observation.Refusals != 1 || observation.LastRefusal != wantRefusal {
				t.Fatalf("actual graph cache observation lost the categorical refusal: %+v", observation)
			}
			scorer := got.Scorer
			if scorer == nil || scorer.CosinePairs != 1 || scorer.LexicalPairs != 2 || scorer.FallbackPairs != 2 || scorer.UsableEmbeddings != 2 || scorer.EmbeddingCallbackAttempts != 3 || scorer.ItemFailureCauses["embedding_error"] != 1 || len(scorer.ItemFailureCauses) != 1 || scorer.PairFallbackCauses["unusable_embedding"] != 2 || len(scorer.PairFallbackCauses) != 1 || scorer.EffectiveBackend != "mixed" {
				t.Fatalf("malformed row must affect exactly its2 pairs while the independent good pair stays cosine: %+v", scorer)
			}
			expected := sessiongraph.BackendDescriptor{Backend: "unknown", Model: "unknown", Revision: "unknown"}
			if scorer.EmbeddingBackend != expected {
				t.Errorf("configured snapshot was misrepresented as actual runtime identity: %+v", scorer.EmbeddingBackend)
			}
			// This is a per-project graph. Only global graphs hash native IDs.
			for i, node := range got.Nodes {
				if node.ID != data[i].ID || node.Source != data[i].Source || node.Project != "SyntheticSpace" || node.SessionID != "" {
					t.Fatalf("INVALID_FIXTURE: per-project node identity contract changed: %+v", node)
				}
			}
			a, b := data[1].ID, data[2].ID
			goodEdge := false
			for _, edge := range got.Edges {
				if edge.Kind == "similar" && ((edge.Parent == a && edge.Child == b) || (edge.Parent == b && edge.Child == a)) {
					goodEdge = true
				}
			}
			if !goodEdge {
				t.Errorf("independent valid pair edge witness: expected=(%s,%s) nodes=%+v edges=%+v", a, b, got.Nodes, got.Edges)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{f.helper, f.root, configured.ModelHash, configured.HelperHash, bound.ModelHash} {
				if private != "" && bytes.Contains(encoded, []byte(private)) {
					t.Errorf("graph output leaked a private configured-space value")
				}
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(poisoned, after) {
				t.Error("read/refusal-only graph build mutated or repaired the malformed persisted row")
			}
			// Exact healthy opposite, same configured snapshot and same cache file:
			// restore the original valid bytes, not the malformed row or a backend.
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			healthy := matrixEmbeddingSpaceIntegrationBuild(data)
			matrixEmbeddingSpaceIntegrationAssertHealthy(t, healthy, 0, 3)
			if f.calls(t) != 0 {
				t.Errorf("restored healthy cache unexpectedly executed helper: %d", f.calls(t))
			}
		})
	}
}

func matrixEmbeddingSpaceIntegrationData() []sessiongraph.SessionData {
	return []sessiongraph.SessionData{
		{ID: "synthetic-bad", Source: "claude", Summary: "cache-a parser boundary selected component"},
		{ID: "synthetic-good-one", Source: "codex", Summary: "cache-b scheduler execution memory window"},
		{ID: "synthetic-good-two", Source: "gemini", Summary: "cache-b compiler storage queue receipt"},
	}
}

func matrixEmbeddingSpaceIntegrationBuild(data []sessiongraph.SessionData) sessiongraph.Graph {
	return buildSessionGraph("SyntheticSpace", data, nil, &sessiongraph.BuildStats{}, 0, 0)
}

func matrixEmbeddingSpaceIntegrationAssertHealthy(t *testing.T, g sessiongraph.Graph, misses, hits int) {
	t.Helper()
	if len(g.Nodes) != 3 || g.Stats == nil || g.Stats.EmbeddingMisses != misses || g.Stats.EmbeddingHits != hits || g.Scorer == nil || g.Scorer.CosinePairs != 3 || g.Scorer.LexicalPairs != 0 || g.Scorer.FallbackPairs != 0 || g.Scorer.UsableEmbeddings != 3 || len(g.Scorer.ItemFailureCauses) != 0 || len(g.Scorer.PairFallbackCauses) != 0 {
		t.Fatalf("INVALID_FIXTURE: healthy actual graph did not score all3 pairs with valid cached/helper vectors: stats=%+v scorer=%+v nodes=%d", g.Stats, g.Scorer, len(g.Nodes))
	}
}
