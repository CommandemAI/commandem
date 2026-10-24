package main

import (
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"path/filepath"
	"testing"
)

func TestMatrixParserScanEpochLegacyHealthyGlobalMigratesExactlyOnce(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	cold, _ := refreshFixture(t, index, cfg, profiles)
	stored := loadMatrixIndex(index)
	for k, e := range stored.Entries {
		if e.Provider == "claude" {
			e.Parser = "claude-v2"
			stored.Entries[k] = e
		}
	}
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	migrated, stats := refreshFixture(t, index, cfg, profiles)
	if graphContents(cold) != graphContents(migrated) || stats.IndexMisses != 1 || stats.IndexHits != 2 || stats.TranscriptParses != 2 {
		t.Fatalf("legacy Claude migration changed unrelated data or parsed unexpected sources: %+v", stats)
	}
	found := false
	for _, e := range loadMatrixIndex(index).Entries {
		if e.Provider == "claude" {
			found = true
			if e.Parser != sessiongraph.ClaudeFeatureParserRevision || !e.Valid {
				t.Fatal("healthy migrated entry not bound to current parser")
			}
		}
	}
	if !found {
		t.Fatal("healthy Claude entry missing")
	}
	_, warm := refreshFixture(t, index, cfg, profiles)
	if warm.IndexHits != 3 || warm.TranscriptParses != 0 {
		t.Fatalf("migration reparsed unchanged sources: %+v", warm)
	}
}
func TestMatrixParserScanEpochLegacyHealthyProjectMigrates(t *testing.T) {
	cfg, source, cachePath := matrixParserScanProjectFixture(t, false)
	data, _, _, _ := gatherSessionDataMeasured(cfg, nil)
	if len(data) != 1 {
		t.Fatal("healthy source lost during project migration")
	}
	cache := sessiongraph.LoadFeatureCache(cachePath)
	if _, _, ok := cache.Get(source, "claude-v2"); ok {
		t.Fatal("legacy parser entry remained reusable after refresh")
	}
	if migrated, _, ok := cache.Get(source, sessiongraph.ClaudeFeatureParserRevision); !ok || len(migrated.UUIDs) != 4 {
		t.Fatal("new project entry not bound to current parser")
	}
}
