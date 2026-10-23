package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Existing APIs only. A compatible materialized projection and a graph rebuilt
// from compatible inventory are different cached-only paths; neither scans the
// source transcript trees or records a normal-refresh attempt.
func TestMatrixEmbeddingCacheSpaceCachedProjectionDoesNotProbe(t *testing.T) {
	f, idx := matrixEmbeddingSpaceCachedFixture(t)
	first := matrixEmbeddingSpaceCachedLoad(t)
	matrixEmbeddingSpaceCachedAssert(t, first, true, 2, 0)
	if f.calls(t) != 2 {
		t.Fatalf("INVALID_FIXTURE: inventory reconstruction helper calls=%d, want2", f.calls(t))
	}
	idx.Projection = &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: idx.UpdatedAt, Graph: first, ProjectsWithSession: 1}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	indexBefore, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(f.state, "session_graph_embeddings.json")
	cacheBefore, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLARIS_EMBED_NL", "contextual")
	if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cached := matrixEmbeddingSpaceCachedLoad(t)
	if len(cached.Nodes) != 2 || !matrixEmbeddingBaselineHasSimilar(cached) || cached.Scorer == nil || cached.Scorer.CosinePairs != 1 || cached.Scorer.LexicalPairs != 0 {
		t.Fatalf("compatible projection must retain its original graph/scorer, not rescore the changed mode: %+v", cached)
	}
	matrixEmbeddingSpaceCachedNoScan(t, cached)
	if cached.Stats.EmbeddingHits != 0 || cached.Stats.EmbeddingMisses != 0 {
		t.Errorf("projection read incorrectly reports embedding/cache work: %+v", cached.Stats)
	}
	if f.calls(t) != 0 {
		t.Errorf("compatible projection read executed the helper: %d", f.calls(t))
	}
	cacheAfter, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cacheBefore, cacheAfter) {
		t.Error("compatible projection read changed the embedding cache")
	}
	matrixEmbeddingSpaceCachedAssertIndexAndLedger(t, f, indexBefore)
}

func TestMatrixEmbeddingCacheSpaceCachedInventoryReconstructionChecksSpace(t *testing.T) {
	f, _ := matrixEmbeddingSpaceCachedFixture(t)
	indexBefore, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	first := matrixEmbeddingSpaceCachedLoad(t)
	matrixEmbeddingSpaceCachedAssert(t, first, true, 2, 0)
	if f.calls(t) != 2 {
		t.Fatalf("INVALID_FIXTURE: first cached-inventory reconstruction helper calls=%d, want2", f.calls(t))
	}
	matrixEmbeddingSpaceCachedAssertIndexAndLedger(t, f, indexBefore)
	// Leave Projection nil. This is not a compatible materialized projection
	// read, and the existing cached-only reconstruction is allowed to embed.
	oldSpace := f.space(t)
	t.Setenv("POLARIS_EMBED_NL", "contextual")
	if oldSpace.SameConfiguration(f.space(t)) {
		t.Fatal("INVALID_FIXTURE: helper mode did not change space")
	}
	if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rebuilt := matrixEmbeddingSpaceCachedLoad(t)
	matrixEmbeddingSpaceCachedAssert(t, rebuilt, false, 2, 0)
	if f.calls(t) != 2 {
		t.Errorf("changed-space reconstruction must execute exactly2 synthetic callbacks: %d", f.calls(t))
	}
	matrixEmbeddingSpaceCachedAssertIndexAndLedger(t, f, indexBefore)
	// Same reconstruction again is now a valid all-hit healthy control. It must
	// still leave the index without a projection and produce no refresh ledger.
	if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	repeated := matrixEmbeddingSpaceCachedLoad(t)
	matrixEmbeddingSpaceCachedAssert(t, repeated, false, 0, 2)
	if f.calls(t) != 0 {
		t.Errorf("unchanged reconstructed space did not reuse cache: %d", f.calls(t))
	}
	matrixEmbeddingSpaceCachedAssertIndexAndLedger(t, f, indexBefore)
}

func matrixEmbeddingSpaceCachedFixture(t *testing.T) (*matrixEmbeddingSpaceBaseline, MatrixIndex) {
	t.Helper()
	f := newMatrixEmbeddingSpaceBaseline(t)
	for _, key := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
	}
	project := matrixRefreshLedgerBaselineProject(t, f.root, f.state)
	configs := []registry.ProjectConfig{{Name: "LedgerFixture", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	at := time.Date(2026, time.October, 23, 18, 0, 0, 0, time.UTC)
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema, Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: at, Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	for i, sd := range []sessiongraph.SessionData{
		{ID: "cached-synthetic-a", Title: "Parser boundary work", Summary: "cache-a parser boundary selected component"},
		{ID: "cached-synthetic-b", Title: "Scheduler runtime evidence", Summary: "cache-b scheduler execution memory window"},
	} {
		name := []string{"synthetic-a.jsonl", "synthetic-b.jsonl"}[i]
		entry := matrixIndexEntry{Provider: "codex", Account: "default", Root: filepath.Join(f.root, ".codex"), Path: filepath.Join(f.root, ".codex", "sessions", name), SourceKey: name, CWD: project, Parser: "codex-v1", Digest: "synthetic-digest-" + name, Valid: true, Activity: at, Data: sd}
		idx.Entries[matrixEntryKey(entry)] = entry
	}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	loaded := loadMatrixIndex(matrixIndexPath())
	if !loaded.present || loaded.Projection != nil || len(loaded.Entries) != 2 {
		t.Fatal("INVALID_FIXTURE: compatible persisted inventory must have2 entries and no projection")
	}
	return f, idx
}

func matrixEmbeddingSpaceCachedLoad(t *testing.T) sessiongraph.Graph {
	t.Helper()
	g, projects, truncated, err := loadCombinedSessionGraph(true)
	if err != nil || projects != 1 || truncated {
		t.Fatalf("INVALID_FIXTURE: cached-only loader failed: projects=%d truncated=%v err=%v", projects, truncated, err)
	}
	return g
}

func matrixEmbeddingSpaceCachedNoScan(t *testing.T, g sessiongraph.Graph) {
	t.Helper()
	if g.Stats == nil || g.Stats.IndexState != "cached" || g.Stats.RootsScanned != 0 || g.Stats.FilesScanned != 0 || g.Stats.TranscriptParses != 0 {
		t.Fatalf("cached-only path scanned provider transcripts or changed index state: %+v", g.Stats)
	}
}

func matrixEmbeddingSpaceCachedAssert(t *testing.T, g sessiongraph.Graph, similar bool, misses, hits int) {
	t.Helper()
	matrixEmbeddingSpaceCachedNoScan(t, g)
	if len(g.Nodes) != 2 || g.Scorer == nil || g.Scorer.CosinePairs != 1 || g.Scorer.LexicalPairs != 0 || g.Scorer.UsableEmbeddings != 2 || len(g.Scorer.ItemFailureCauses) != 0 {
		t.Fatalf("INVALID_FIXTURE: reconstructed graph did not use2 valid cosine vectors: %+v", g)
	}
	if matrixEmbeddingBaselineHasSimilar(g) != similar {
		t.Errorf("reconstructed cosine result did not match actual helper mode: edges=%+v", g.Edges)
	}
	if g.Stats.EmbeddingMisses != misses || g.Stats.EmbeddingHits != hits {
		t.Errorf("reconstruction cache stats: %+v, want misses=%d hits=%d", g.Stats, misses, hits)
	}
}

func matrixEmbeddingSpaceCachedAssertIndexAndLedger(t *testing.T, f *matrixEmbeddingSpaceBaseline, before []byte) {
	t.Helper()
	after, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("cached-only path changed or published source inventory/projection")
	}
	if _, err := os.Lstat(filepath.Join(f.state, "matrix_refresh_v1")); !os.IsNotExist(err) {
		t.Errorf("cached-only path created a normal-refresh ledger: %v", err)
	}
}
