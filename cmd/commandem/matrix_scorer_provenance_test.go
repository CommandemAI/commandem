package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestMatrixScorerProvenanceSurvivesFreshBuildStatsAssignment(t *testing.T) {
	// Explicitly disabled: this arm cannot inspect a helper, call a provider,
	// or load/save the embedding cache, regardless of inherited endpoint vars.
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	stats := &sessiongraph.BuildStats{
		DurationMS: 42, RootsScanned: 3, IndexHits: 5,
		EmbeddingHits: 7, EmbeddingMisses: 11,
	}
	data := []sessiongraph.SessionData{
		{ID: "synthetic-scorer-a", Summary: "parser boundary native glyph"},
		{ID: "synthetic-scorer-b", Summary: "parser runtime window capture"},
	}
	got := buildSessionGraph("synthetic-scorer-project", data, nil, stats, 13, 17)
	if got.Stats != stats {
		t.Fatal("fresh build must retain the caller's exact stats identity")
	}
	if stats.DurationMS != 42 || stats.RootsScanned != 3 || stats.IndexHits != 5 ||
		stats.EmbeddingHits != 7 || stats.EmbeddingMisses != 11 ||
		stats.FeatureHits != 13 || stats.FeatureMisses != 17 {
		t.Fatalf("fresh build changed unrelated stats or lost supplied cache counts: %+v", stats)
	}
	if got.Scorer == nil {
		t.Fatal("GenerateWithOptions provenance was lost when buildSessionGraph assigned caller stats")
	}
	scorer := got.Scorer
	if scorer.Revision != sessiongraph.SimilarityScorerRevision ||
		scorer.ConfiguredBackend != "lexical_weighted_jaccard" ||
		scorer.AttemptedBackend != "lexical_weighted_jaccard" ||
		scorer.EffectiveBackend != "lexical_weighted_jaccard" ||
		scorer.LexicalPairs != 1 || scorer.CosinePairs != 0 ||
		scorer.EmbeddingCallbackAttempts != 0 || scorer.UsableEmbeddings != 0 || scorer.FallbackPairs != 0 {
		t.Fatalf("fresh graph provenance misstates the actual no-embedding pair scorer: %+v", scorer)
	}
	unknown := sessiongraph.BackendDescriptor{Backend: "unknown", Model: "unknown", Revision: "unknown"}
	if scorer.EmbeddingBackend != unknown {
		t.Fatalf("disabled backend must not invent a runtime/model identity: %+v", scorer.EmbeddingBackend)
	}
	if len(scorer.ItemFailureCauses) != 0 || len(scorer.PairFallbackCauses) != 0 {
		t.Fatalf("ordinary lexical scoring is not an embedding failure: %+v", scorer)
	}
	payload, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(payload, &wire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"nodes", "edges", "build_stats", "scorer"} {
		if _, ok := wire[key]; !ok {
			t.Fatalf("additive graph JSON lost %q: %s", key, payload)
		}
	}
	var decoded sessiongraph.ScorerProvenance
	if err := json.Unmarshal(wire["scorer"], &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, *scorer) {
		t.Fatalf("scorer JSON changed provenance: got %+v, want %+v", decoded, *scorer)
	}
}

func TestMatrixScorerCachedProjectionKeepsOriginalProvenanceAndReplacesOnlyStats(t *testing.T) {
	at := time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC)
	scorer := &sessiongraph.ScorerProvenance{
		Revision:          sessiongraph.SimilarityScorerRevision,
		ConfiguredBackend: "embedding_cosine", AttemptedBackend: "embedding_cosine", EffectiveBackend: "mixed",
		EmbeddingBackend:          sessiongraph.BackendDescriptor{Backend: "synthetic-local", Model: "fixture-v1", Revision: "fixture-revision"},
		EmbeddingCallbackAttempts: 3, UsableEmbeddings: 2,
		ItemFailureCauses: map[string]int{"embedding_error": 1},
		CosinePairs:       1, LexicalPairs: 2, FallbackPairs: 2,
		PairFallbackCauses: map[string]int{"unusable_embedding": 2},
	}
	before, err := json.Marshal(scorer)
	if err != nil {
		t.Fatal(err)
	}
	originalStats := &sessiongraph.BuildStats{DurationMS: 900, RootsScanned: 4,
		FilesScanned: 99, TranscriptParses: 8, EmbeddingHits: 2, EmbeddingMisses: 1}
	idx := MatrixIndex{
		Schema: matrixIndexSchema, UpdatedAt: at,
		Entries: map[string]matrixIndexEntry{"synthetic-entry": {}},
		Projection: &matrixGraphProjection{
			EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: at,
			Graph:               sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "synthetic-node"}}, Stats: originalStats, Scorer: scorer},
			ProjectsWithSession: 2, Truncated: true,
		},
	}
	got, projects, truncated, ok := cachedMatrixProjection(idx)
	if !ok || projects != 2 || !truncated {
		t.Fatalf("in-memory projection admission failed: ok=%v projects=%d truncated=%v", ok, projects, truncated)
	}
	if got.Scorer != scorer {
		t.Fatal("a cached graph must retain its original scorer; a cache read does not rescore pairs")
	}
	after, err := json.Marshal(got.Scorer)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("cached projection mutated original scorer metadata: before=%s after=%s", before, after)
	}
	if got.Stats == nil || got.Stats == originalStats || got.Stats.IndexState != "cached" ||
		got.Stats.IndexReason != "cached_only" || !got.Stats.IndexUpdatedAt.Equal(at) ||
		got.Stats.IndexEntries != 1 || got.Stats.RootsScanned != 0 || got.Stats.FilesScanned != 0 ||
		got.Stats.TranscriptParses != 0 || got.Stats.DurationMS != 0 ||
		got.Stats.EmbeddingHits != 0 || got.Stats.EmbeddingMisses != 0 {
		t.Fatalf("cached projection must replace refresh work stats, not retain them: %+v", got.Stats)
	}
	if idx.Projection.Graph.Stats != originalStats || originalStats.DurationMS != 900 ||
		originalStats.FilesScanned != 99 || originalStats.EmbeddingHits != 2 || originalStats.EmbeddingMisses != 1 {
		t.Fatalf("reading a projection mutated its stored original stats: %+v", idx.Projection.Graph.Stats)
	}
}

func TestMatrixScorerLegacyCachedProjectionDoesNotFabricateProvenance(t *testing.T) {
	at := time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC)
	idx := MatrixIndex{UpdatedAt: at, Projection: &matrixGraphProjection{
		EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: at,
		Graph: sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "legacy-synthetic-node"}}},
	}}
	got, _, _, ok := cachedMatrixProjection(idx)
	if !ok || got.Scorer != nil || idx.Projection.Graph.Scorer != nil {
		t.Fatalf("legacy cached graph must remain honestly unknown: ok=%v scorer=%+v", ok, got.Scorer)
	}
	payload, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(payload, &wire); err != nil {
		t.Fatal(err)
	}
	if _, present := wire["scorer"]; present {
		t.Fatalf("legacy cached graph fabricated scorer JSON: %s", payload)
	}
}
