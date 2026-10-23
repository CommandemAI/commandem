package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Opt-in synthetic cost evidence, never a wall-clock performance gate. No
// owner transcript, provider process, embedding backend, or network is needed.
func TestMatrixFinalTopologySyntheticRebuildCost(t *testing.T) {
	if os.Getenv("COMMANDEM_TOPOLOGY_COST") != "1" {
		t.Skip("opt-in synthetic 500-session Matrix rebuild cost; COMMANDEM_TOPOLOGY_COST=1")
	}
	const legacy = "delivered-files-v1"
	if matrixProjectionEvidenceRevision == legacy {
		t.Fatal("cost instrument requires the revised projection contract to migrate delivered-files-v1")
	}
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	t.Setenv("COMMANDEM_EMBED_URL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, filepath.Join(supportDir, "projects", "Fixture.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", project))
	configs := []registry.ProjectConfig{{Name: "Fixture", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	at := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema, Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: at, Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	expected := map[string]string{}
	sources := make([]string, 0, maxGraphNodes)
	oldGraph := sessiongraph.Graph{}
	var data []sessiongraph.SessionData
	for i := 0; i < maxGraphNodes; i++ {
		native := fmt.Sprintf("synthetic-session-%03d", i)
		node := sessiongraph.MatrixNodeID("codex", "default", native)
		source := filepath.Join(home, "absent-sources", native+".jsonl")
		// Alphabetic suffixes keep summary token sets distinct: repeated identical
		// summaries would be boilerplate and underexercise pair generation.
		suffix := string([]byte{'a' + byte(i/26/26), 'a' + byte(i/26%26), 'a' + byte(i%26)})
		entry := matrixIndexEntry{Provider: "codex", Account: "default", Root: filepath.Join(home, ".codex"), Path: source, SourceKey: fmt.Sprintf("synthetic-source-%03d", i), CWD: project, Parser: "codex-v1", Valid: true, Activity: at,
			Data: sessiongraph.SessionData{ID: native, Title: "Synthetic routing " + suffix, Summary: "routing ledger shard" + suffix + " cache" + suffix + " index" + suffix}}
		idx.Entries[matrixEntryKey(entry)] = entry
		sd := entry.Data
		sd.Source = "codex"
		sd.Account = "default"
		sd.Project = "Fixture"
		data = append(data, sd)
		expected[node] = native
		sources = append(sources, source)
		oldGraph.Nodes = append(oldGraph.Nodes, sessiongraph.Node{ID: node, SessionID: native, Project: "Fixture", Source: "codex", Account: "default", Root: true})
	}
	if len(expected) != 500 {
		t.Fatalf("cost fixture must exercise exactly500 unique sessions, got%d", len(expected))
	}
	assertSourcesAbsent := func() {
		t.Helper()
		for _, source := range sources {
			if _, err := os.Lstat(source); !os.IsNotExist(err) {
				t.Fatal("synthetic source is unexpectedly present or inaccessible")
			}
		}
	}
	inspect := func(g sessiongraph.Graph, projects int) {
		t.Helper()
		if projects != 1 || len(g.Nodes) != 500 {
			t.Fatalf("fixture cardinality changed: projects=%d nodes=%d", projects, len(g.Nodes))
		}
		seen := map[string]bool{}
		for _, node := range g.Nodes {
			native, ok := expected[node.ID]
			if !ok || seen[node.ID] || node.SessionID != native || node.Source != "codex" || node.Account != "default" || node.Project != "Fixture" {
				t.Fatal("synthetic exact Profile/session identity changed")
			}
			seen[node.ID] = true
		}
		if g.Stats == nil || g.Stats.RootsScanned != 0 || g.Stats.FilesScanned != 0 || g.Stats.TranscriptParses != 0 {
			t.Fatalf("cached-only cost path performed source work: %+v", g.Stats)
		}
		if g.Scorer == nil || g.Scorer.ConfiguredBackend != "lexical_weighted_jaccard" || g.Scorer.EmbeddingCallbackAttempts != 0 {
			t.Fatal("synthetic cost path attempted an embedding backend")
		}
		assertSourcesAbsent()
	}
	assertSourcesAbsent()
	oldGraph = sessiongraph.GenerateWithOptions("", data, nil, nil, sessiongraph.GenerateOptions{})
	for i := 1; i < len(oldGraph.Nodes); i++ {
		oldGraph.Edges = append(oldGraph.Edges, sessiongraph.Edge{Parent: oldGraph.Nodes[i-1].ID, Child: oldGraph.Nodes[i].ID, Kind: "similar", Weight: 0.5})
	}
	// Known old-v1 annotations predate these final edges. Keep this synthetic
	// 499-edge topology, scores and lineage unchanged through each migration.
	for rep := 0; rep < 3; rep++ {
		idx.Projection = &matrixGraphProjection{EvidenceRevision: legacy, IndexUpdatedAt: at, Graph: oldGraph, ProjectsWithSession: 1}
		if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
			t.Fatal(err)
		}
		if loaded := loadMatrixIndex(matrixIndexPath()); !loaded.present || loaded.Projection == nil || len(loaded.Entries) != 500 {
			t.Fatal("known old projection was not migrated while retaining all synthetic inventory")
		}
		before, err := os.ReadFile(matrixIndexPath())
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		g, projects, truncated, err := loadCombinedSessionGraph(true)
		elapsed := time.Since(began)
		if err != nil {
			t.Fatal(err)
		}
		inspect(g, projects)
		after, readErr := os.ReadFile(matrixIndexPath())
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("annotation-only read wrote the index")
		}
		if len(g.Edges) != 499 {
			t.Fatal("migration changed synthetic edge count")
		}
		for i, n := range g.Nodes {
			want := 2
			if i == 0 || i == len(g.Nodes)-1 {
				want = 1
			}
			if n.Degree != want || n.Community != 0 || !n.Root {
				t.Fatalf("migration annotations wrong: %+v", n)
			}
		}
		t.Logf("MATRIX_TOPOLOGY_COST mode=annotation_repair repetition=%d elapsed_ms=%.3f nodes=%d edges=%d evidence=%d projects=%d truncated=%v roots_scanned=%d files_scanned=%d transcript_parses=%d retained_lexical_pairs=%d", rep, float64(elapsed)/float64(time.Millisecond), len(g.Nodes), len(g.Edges), len(g.Evidence), projects, truncated, g.Stats.RootsScanned, g.Stats.FilesScanned, g.Stats.TranscriptParses, g.Scorer.LexicalPairs)
		if err := saveMatrixProjection(matrixIndexPath(), idx.Registry, at, g, projects, truncated); err != nil {
			t.Fatal(err)
		}
		if loaded := loadMatrixIndex(matrixIndexPath()); loaded.Projection == nil {
			t.Fatal("compatible projection was not published before cache-hit measurement")
		}
		began = time.Now()
		hit, hitProjects, hitTruncated, err := loadCombinedSessionGraph(true)
		elapsed = time.Since(began)
		if err != nil {
			t.Fatal(err)
		}
		inspect(hit, hitProjects)
		t.Logf("MATRIX_TOPOLOGY_COST mode=compatible_hit repetition=%d elapsed_ms=%.3f nodes=%d edges=%d evidence=%d projects=%d truncated=%v roots_scanned=%d files_scanned=%d transcript_parses=%d", rep, float64(elapsed)/float64(time.Millisecond), len(hit.Nodes), len(hit.Edges), len(hit.Evidence), hitProjects, hitTruncated, hit.Stats.RootsScanned, hit.Stats.FilesScanned, hit.Stats.TranscriptParses)
	}
}
