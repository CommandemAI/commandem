package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestMatrixParserScanBaselineLegacyGlobalCacheRefusesPartial(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	cold, _ := refreshFixture(t, index, cfg, profiles)
	if len(cold) != 3 {
		t.Fatalf("INVALID_FIXTURE: healthy global sources not admitted: %d", len(cold))
	}
	stored := loadMatrixIndex(index)
	body, err := os.ReadFile(paths["claude"])
	if err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, paths["claude"], string(body)+matrixParserScanOversizedRow(t))
	seeded := false
	for key, e := range stored.Entries {
		if e.Provider != "claude" {
			continue
		}
		if !e.Valid || len(e.Data.UUIDs) != 4 {
			t.Fatal("INVALID_FIXTURE: old partial source lacks healthy prefix")
		}
		info, err := os.Stat(e.Path)
		if err != nil {
			t.Fatal(err)
		}
		digest, err := matrixDigest(e.Path)
		if err != nil {
			t.Fatal(err)
		}
		e.Parser = "claude-v2"
		e.Size = info.Size()
		e.ModNS = info.ModTime().UnixNano()
		e.ChangeNS = matrixChangeNS(info)
		e.Digest = digest
		stored.Entries[key] = e
		seeded = true
	}
	if !seeded {
		t.Fatal("INVALID_FIXTURE: no legacy Claude entry")
	}
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	reopened := loadMatrixIndex(index)
	if !reopened.present || len(reopened.Entries) != 3 {
		t.Fatal("INVALID_FIXTURE: persisted legacy inventory not delivered")
	}
	data, _ := refreshFixture(t, index, cfg, profiles)
	unrelated := func(rows []sessiongraph.SessionData) []sessiongraph.SessionData {
		var kept []sessiongraph.SessionData
		for _, sd := range rows {
			if sd.Source != "claude" {
				kept = append(kept, sd)
			}
		}
		return kept
	}
	if graphContents(unrelated(cold)) != graphContents(unrelated(data)) {
		t.Fatal("INVALID_FIXTURE: unrelated provider features changed before intended admission assertion")
	}
	for _, sd := range data {
		if sd.Source == "claude" {
			t.Errorf("LEGACY_PARTIAL_GRAPH_ADMITTED: normal global refresh reused or admitted incomplete Claude features")
			return
		}
	}
	if len(data) != 2 {
		t.Fatalf("unrelated provider sources changed: %d", len(data))
	}
	for _, e := range loadMatrixIndex(index).Entries {
		if e.Provider == "claude" && e.Valid {
			t.Fatal("incomplete source stored as valid after refresh")
		}
	}
	// The source's invalid result remains memoized at the current fingerprint;
	// this opposite also guards against turning every repaint into a reparse.
	_, warm := refreshFixture(t, index, cfg, profiles)
	if warm.IndexHits != 3 || warm.TranscriptParses != 0 {
		t.Fatalf("unchanged source was repeatedly reparsed: %+v", warm)
	}
}

func TestMatrixParserScanBaselineHealthyGlobalCacheStaysReusable(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	cold, _ := refreshFixture(t, index, cfg, profiles)
	stored := loadMatrixIndex(index)
	for key, e := range stored.Entries {
		if e.Provider == "claude" {
			e.Parser = "claude-v2"
			stored.Entries[key] = e
		}
	}
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	migrated, _ := refreshFixture(t, index, cfg, profiles)
	if len(cold) != 3 || graphContents(cold) != graphContents(migrated) {
		t.Fatal("healthy legacy refresh changed graph content")
	}
	warmData, warm := refreshFixture(t, index, cfg, profiles)
	if graphContents(migrated) != graphContents(warmData) || warm.IndexHits != 3 || warm.TranscriptParses != 0 {
		t.Fatalf("healthy current source did not stay a warm hit: %+v", warm)
	}
}

func TestMatrixParserScanBaselineLegacyProjectCacheRefusesPartial(t *testing.T) {
	cfg, source, cachePath := matrixParserScanProjectFixture(t, true)
	started := time.Now()
	data, _, _, _ := gatherSessionDataMeasured(cfg, nil)
	t.Logf("project refusal first call seconds=%.6f", time.Since(started).Seconds())
	if len(data) != 0 {
		t.Errorf("LEGACY_PARTIAL_PROJECT_ADMITTED: project graph reused or admitted incomplete Claude features (nodes=%d)", len(data))
		return
	}
	started = time.Now()
	again, _, _, _ := gatherSessionDataMeasured(cfg, nil)
	t.Logf("project refusal repeated call seconds=%.6f", time.Since(started).Seconds())
	if len(again) != 0 {
		t.Fatal("repeated project graph admitted incomplete features")
	}
	// The old disk entry is a disposable cache, not a serving projection. This
	// test demands admission refusal, not an unrelated cache deletion policy.
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("existing feature cache unexpectedly removed: %v", err)
	}
	if info, err := os.Stat(source); err != nil || info.Size() <= 8<<20 {
		t.Fatal("INVALID_FIXTURE: oversized source was not delivered")
	}
}

func TestMatrixParserScanBaselineHealthyProjectCacheStaysReusable(t *testing.T) {
	cfg, _, _ := matrixParserScanProjectFixture(t, false)
	data, _, _, _ := gatherSessionDataMeasured(cfg, nil)
	if len(data) != 1 || data[0].Source != "claude" || data[0].ID != "p1" || len(data[0].UUIDs) != 4 {
		t.Fatalf("healthy project source lost: %+v", data)
	}
	again, _, hits, misses := gatherSessionDataMeasured(cfg, nil)
	if len(again) != 1 || hits != 1 || misses != 0 {
		t.Fatalf("healthy project cache did not warm: nodes=%d hits=%d misses=%d", len(again), hits, misses)
	}
}

func matrixParserScanProjectFixture(t *testing.T, oversized bool) (registry.ProjectConfig, string, string) {
	t.Helper()
	home, cfg, _, paths := matrixFixture(t)
	support := filepath.Join(home, "support")
	t.Setenv("COMMANDEM_HOME", support)
	for _, env := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "COMMANDEM_EMBED_MODEL", "POLARIS_EMBED_MODEL"} {
		t.Setenv(env, "")
	}
	source := filepath.Join(home, ".claude", "projects", claude.EncodePath(cfg[0].WorkingDir), "p1.jsonl")
	body, err := os.ReadFile(paths["claude"])
	if err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, source, string(body))
	data, err := sessiongraph.ParseSession(source, "p1")
	if err != nil || len(data.UUIDs) != 4 {
		t.Fatalf("INVALID_FIXTURE: healthy project prefix not parsed: %v", err)
	}
	if oversized {
		writeMatrixFixture(t, source, string(body)+matrixParserScanOversizedRow(t))
	}
	cachePath := filepath.Join(support, "session_graph_claude_features.json")
	cache := sessiongraph.LoadFeatureCache(cachePath)
	cache.Put(source, "claude-v2", "", data)
	if err := cache.Save(); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := sessiongraph.LoadFeatureCache(cachePath).Get(source, "claude-v2"); !ok || len(got.UUIDs) != 4 {
		t.Fatal("INVALID_FIXTURE: legacy project cache not persisted at current source fingerprint")
	}
	found := 0
	for _, profile := range sessionProfiles("claude") {
		sessions, err := claude.SessionsAt(profile.Home, cfg[0].WorkingDir)
		if err != nil {
			t.Fatalf("INVALID_FIXTURE: actual project discovery refused: %v", err)
		}
		for _, session := range sessions {
			if session.ID == "p1" && filepath.Clean(session.Path) == filepath.Clean(source) && session.Messages >= sessiongraph.MinGraphMessages && !sessiongraph.IsProbe(session.Title) {
				found++
			}
		}
	}
	if found != 1 {
		t.Fatalf("INVALID_FIXTURE: expected source not actually discovered/admitted before feature parse: %d", found)
	}
	return cfg[0], source, cachePath
}

func matrixParserScanOversizedRow(t *testing.T) string {
	t.Helper()
	row, err := json.Marshal(map[string]any{"type": "assistant", "uuid": "too-large", "message": map[string]any{"role": "assistant", "content": strings.Repeat("x", (8<<20)+64)}})
	if err != nil || len(row) <= 8<<20 || !json.Valid(row) {
		t.Fatal("INVALID_FIXTURE: finite valid oversized row not constructed")
	}
	return string(row) + "\n"
}
