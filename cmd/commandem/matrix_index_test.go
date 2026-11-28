package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func matrixFixture(t testing.TB) (string, []registry.ProjectConfig, map[string][]agentaccount.Profile, map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	profiles := map[string][]agentaccount.Profile{}
	paths := map[string]string{}
	claudeHome := filepath.Join(home, "claude-account")
	paths["claude"] = filepath.Join(claudeHome, "projects", claude.EncodePath(project), "c1.jsonl")
	writeMatrixFixture(t, paths["claude"], strings.Join([]string{
		`{"type":"user","cwd":"` + project + `","uuid":"u1","message":{"role":"user","content":"index alpha"},"timestamp":"2026-09-01T10:00:00Z"}`,
		`{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"one"}]},"timestamp":"2026-09-01T10:00:01Z"}`,
		`{"type":"user","uuid":"u2","message":{"role":"user","content":"index beta"},"timestamp":"2026-09-01T10:00:02Z"}`,
		`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"two"}]},"timestamp":"2026-09-01T10:00:03Z"}`,
	}, "\n")+"\n")
	profiles["claude"] = []agentaccount.Profile{{Name: "personal", Home: claudeHome}}
	codexHome := filepath.Join(home, "codex-account")
	paths["codex"] = filepath.Join(codexHome, "sessions", "2026", "09", "01", "rollout-c1.jsonl")
	writeMatrixFixture(t, paths["codex"], `{"timestamp":"2026-09-01T11:00:00Z","type":"session_meta","payload":{"id":"x1","cwd":"`+project+`"}}
{"timestamp":"2026-09-01T11:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"index gamma"}}
{"timestamp":"2026-09-01T11:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"done"}}
`)
	profiles["codex"] = []agentaccount.Profile{{Name: "personal", Home: codexHome}}
	geminiHome := filepath.Join(home, "gemini-account")
	writeMatrixFixture(t, filepath.Join(geminiHome, ".gemini", "history", "p", ".project_root"), project+"\n")
	paths["gemini"] = filepath.Join(geminiHome, ".gemini", "tmp", "p", "chats", "session-g1.jsonl")
	writeMatrixFixture(t, paths["gemini"], `{"sessionId":"g1","modelId":"gemini-3-pro"}
{"$set":{"messages":[{"timestamp":"2026-09-01T12:00:00Z","type":"user","content":[{"text":"index delta"}]},{"timestamp":"2026-09-01T12:00:01Z","type":"model","content":[{"text":"done"}]}]}}
`)
	profiles["gemini"] = []agentaccount.Profile{{Name: "personal", Home: geminiHome}}
	return home, []registry.ProjectConfig{{Name: "Project", WorkingDir: project}}, profiles, paths
}

func writeMatrixFixture(t testing.TB, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func refreshFixture(t *testing.T, index string, cfg []registry.ProjectConfig, profiles map[string][]agentaccount.Profile) ([]sessiongraph.SessionData, *sessiongraph.BuildStats) {
	t.Helper()
	stats := &sessiongraph.BuildStats{}
	data, _, hits, misses, err := refreshMatrixIndex(index, cfg, profiles, stats)
	if err != nil {
		t.Fatal(err)
	}
	stats.FeatureHits, stats.FeatureMisses = hits, misses
	return data, stats
}

func graphContents(data []sessiongraph.SessionData) string {
	g := sessiongraph.Generate("", data, []sessiongraph.Branch{{Project: "Project", Parent: "x1", Child: "g1", Kind: "branch"}}, nil)
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	sort.Slice(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		return a.Parent+"/"+a.Child+"/"+a.Kind < b.Parent+"/"+b.Child+"/"+b.Kind
	})
	b, _ := json.Marshal(struct {
		Nodes    []sessiongraph.Node
		Edges    []sessiongraph.Edge
		Evidence []sessiongraph.EvidenceEdge
	}{g.Nodes, g.Edges, g.Evidence})
	return string(b)
}

func TestMatrixIndexFrozenFixtureParityAndWarmReuse(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	// Gemini's projectDir historically chooses the first matching history
	// directory. A second alias must not add an otherwise invisible node.
	geminiRoot := filepath.Join(profiles["gemini"][0].Home, ".gemini")
	writeMatrixFixture(t, filepath.Join(geminiRoot, "history", "q", ".project_root"), cfg[0].WorkingDir+"\n")
	writeMatrixFixture(t, filepath.Join(geminiRoot, "tmp", "q", "chats", "session-g2.jsonl"), `{"sessionId":"g2"}
{"$set":{"messages":[{"timestamp":"2026-09-01T12:00:00Z","type":"user","content":[{"text":"alias session"}]}]}}
`)
	index := filepath.Join(home, "matrix-index.json")
	cold, first := refreshFixture(t, index, cfg, profiles)
	if len(cold) != 3 || first.RootsScanned != 3 || first.TranscriptParses != 4 || first.IndexMisses != 3 {
		t.Fatalf("cold data=%+v stats=%+v", cold, first)
	}
	// Compare the indexed graph with the provider readers on a frozen corpus.
	var direct []sessiongraph.SessionData
	cs, err := claude.SessionsAt(profiles["claude"][0].Home, cfg[0].WorkingDir)
	if err != nil || len(cs) != 1 {
		t.Fatalf("claude=%+v %v", cs, err)
	}
	cd, err := sessiongraph.ParseSession(paths["claude"], cs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	cd.Source, cd.Account, cd.Project = "claude", "personal", "Project"
	direct = append(direct, cd)
	xs, err := codex.SessionsAt(profiles["codex"][0].Home, cfg[0].WorkingDir)
	if err != nil || len(xs) != 1 {
		t.Fatalf("codex=%+v %v", xs, err)
	}
	xs[0].Account, xs[0].Project = "personal", "Project"
	direct = append(direct, xs[0])
	gs, err := gemini.SessionsAt(profiles["gemini"][0].Home, cfg[0].WorkingDir)
	if err != nil || len(gs) != 1 {
		t.Fatalf("gemini=%+v %v", gs, err)
	}
	gs[0].Account, gs[0].Project = "personal", "Project"
	direct = append(direct, gs[0])
	if got, want := graphContents(cold), graphContents(direct); got != want {
		t.Fatalf("cold indexed graph differs from provider rebuild:\n%s\n%s", got, want)
	}
	warm, second := refreshFixture(t, index, cfg, profiles)
	if got, want := graphContents(warm), graphContents(cold); got != want {
		t.Fatalf("warm graph drift:\n%s\n%s", got, want)
	}
	if second.IndexHits != 3 || second.IndexMisses != 0 || second.TranscriptParses != 0 || second.RootsScanned != 3 ||
		second.FeatureHits != 3 || second.FeatureMisses != 0 {
		t.Fatalf("warm stats=%+v", second)
	}
}

func TestMatrixIndexDigestInvalidationDeletionAndAccountRemoval(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	before, err := os.Stat(paths["codex"])
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(paths["codex"])
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(b), "index gamma", "index theta", 1)
	writeMatrixFixture(t, paths["codex"], changed)
	if err := os.Chtimes(paths["codex"], before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	data, stats := refreshFixture(t, index, cfg, profiles)
	if stats.IndexMisses != 1 || stats.TranscriptParses != 1 || stats.IndexHits != 2 {
		t.Fatalf("same-size, same-mtime rewrite stats=%+v", stats)
	}
	if data[1].Title != "index theta" {
		t.Fatalf("changed title not re-parsed: %+v", data)
	}
	if err := os.Remove(paths["claude"]); err != nil {
		t.Fatal(err)
	}
	data, stats = refreshFixture(t, index, cfg, profiles)
	if len(data) != 2 || stats.IndexDeletes != 1 {
		t.Fatalf("deletion data=%+v stats=%+v", data, stats)
	}
	delete(profiles, "gemini")
	data, stats = refreshFixture(t, index, cfg, profiles)
	if len(data) != 1 || data[0].Source != "codex" || stats.IndexDeletes != 1 {
		t.Fatalf("account removal data=%+v stats=%+v", data, stats)
	}
	// A removed provider root is a deletion, even if its account remains listed.
	if err := os.RemoveAll(filepath.Join(profiles["codex"][0].Home, "sessions")); err != nil {
		t.Fatal(err)
	}
	data, stats = refreshFixture(t, index, cfg, profiles)
	if len(data) != 0 || stats.IndexDeletes != 1 {
		t.Fatalf("root deletion data=%+v stats=%+v", data, stats)
	}
	writeMatrixFixture(t, paths["codex"], changed)
	cfg[0].Name = "Renamed"
	data, stats = refreshFixture(t, index, cfg, profiles)
	if stats.IndexMisses != 1 || data[0].Project != "Renamed" {
		t.Fatalf("registry invalidation data=%+v stats=%+v", data, stats)
	}
}

func TestMatrixIndexAccountIsolationAndWorkbenchRootDedup(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	secondHome := filepath.Join(home, "other-codex-account")
	second := filepath.Join(secondHome, "sessions", "2026", "09", "01", "rollout-other.jsonl")
	writeMatrixFixture(t, second, `{"timestamp":"2026-09-01T13:00:00Z","type":"session_meta","payload":{"id":"x1","cwd":"`+cfg[0].WorkingDir+`"}}
{"timestamp":"2026-09-01T13:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"other account"}}
`)
	profiles["codex"] = append(profiles["codex"], agentaccount.Profile{Name: "other", Home: secondHome})
	aliasHome := filepath.Join(home, "codex-home-alias")
	if err := os.Symlink(profiles["codex"][0].Home, aliasHome); err != nil {
		t.Fatal(err)
	}
	profiles["codex"] = append(profiles["codex"], agentaccount.Profile{Name: "same-root", Home: aliasHome})
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(cfg[0].WorkingDir, alias); err != nil {
		t.Fatal(err)
	}
	cfg = append(cfg, registry.ProjectConfig{Name: "Project-codex", WorkingDir: alias, Tags: []string{workbench.Tag}})
	index := filepath.Join(home, "matrix-index.json")
	data, stats := refreshFixture(t, index, cfg, profiles)
	if len(data) != 4 || stats.RootsScanned != 4 || stats.FilesScanned != 4 || stats.TranscriptParses != 5 || stats.DuplicateDiscoveries != 0 {
		t.Fatalf("alias/account data=%+v stats=%+v", data, stats)
	}
	accounts := map[string]bool{}
	for _, d := range data {
		if d.ID == "x1" {
			accounts[d.Account] = true
			if d.Project != "Project" {
				t.Fatalf("workbench project=%q", d.Project)
			}
		}
	}
	if !accounts["personal"] || !accounts["other"] {
		t.Fatalf("account identities collapsed: %+v", accounts)
	}
	g := sessiongraph.Generate("", data, nil, nil)
	nodeIDs := map[string]bool{}
	for _, node := range g.Nodes {
		if nodeIDs[node.ID] {
			t.Fatalf("duplicate Matrix node id across Profiles: %+v", g.Nodes)
		}
		nodeIDs[node.ID] = true
		if node.Source == "codex" && node.ProviderSessionID() != "x1" {
			t.Fatalf("provider resume id lost: %+v", node)
		}
	}
	if len(g.Nodes) != len(data) {
		t.Fatalf("graph collapsed provider/Profile sessions: nodes=%d data=%d", len(g.Nodes), len(data))
	}
	_, warm := refreshFixture(t, index, cfg, profiles)
	if warm.RootsScanned != 4 || warm.TranscriptParses != 0 {
		t.Fatalf("warm duplicate traversal: %+v", warm)
	}
}

func TestMatrixIndexParserSchemaAndRootInvalidation(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	stored := loadMatrixIndex(index)
	for key, e := range stored.Entries {
		if e.Provider == "codex" {
			e.Parser = "retired-parser"
			stored.Entries[key] = e
		}
	}
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	_, stats := refreshFixture(t, index, cfg, profiles)
	if stats.IndexMisses != 1 || stats.TranscriptParses != 1 {
		t.Fatalf("parser revision stats=%+v", stats)
	}
	stored = loadMatrixIndex(index)
	stored.Schema = 0
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	_, stats = refreshFixture(t, index, cfg, profiles)
	if stats.IndexMisses != 3 {
		t.Fatalf("schema revision stats=%+v", stats)
	}
	newHome := filepath.Join(home, "moved-account")
	newPath := filepath.Join(newHome, "sessions", "2026", "09", "01", "rollout-c1.jsonl")
	body, err := os.ReadFile(paths["codex"])
	if err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, newPath, string(body))
	profiles["codex"][0].Home = newHome
	_, stats = refreshFixture(t, index, cfg, profiles)
	if stats.IndexMisses != 1 || stats.IndexDeletes != 1 {
		t.Fatalf("account root stats=%+v", stats)
	}
}

func TestMatrixIndexPreservesLastValidFileOnRefreshFailure(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	before := loadMatrixIndex(index)
	// An unreadable/inaccessible root cannot silently erase the inventory.
	bad := filepath.Join(profiles["codex"][0].Home, "sessions")
	if err := os.RemoveAll(bad); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	stats := &sessiongraph.BuildStats{}
	data, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats)
	if err != nil {
		t.Fatalf("cached fallback: %v", err)
	}
	if len(data) != 3 || stats.IndexState != "stale" || stats.IndexReason != "codex_root_inaccessible" {
		t.Fatalf("stale fallback data=%d stats=%+v", len(data), stats)
	}
	// Per-root isolation (U3): the failing root keeps its previous entries and
	// is marked; the inventory itself is republished with all three entries.
	after := loadMatrixIndex(index)
	if len(after.Entries) != len(before.Entries) {
		t.Fatalf("failed root dropped entries: %d -> %d", len(before.Entries), len(after.Entries))
	}
	marked := false
	for _, p := range stats.Profiles {
		if p.Provider == "codex" && p.RootState == "inaccessible" {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("codex root not marked inaccessible: %+v", stats.Profiles)
	}
}

func TestMatrixIndexContentionReturnsCompatibleCache(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	want, _ := refreshFixture(t, index, cfg, profiles)
	release, ok, err := store.TryLock(index)
	if err != nil || !ok {
		t.Fatalf("hold lock: ok=%v err=%v", ok, err)
	}
	defer release()
	stats := &sessiongraph.BuildStats{}
	got, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats)
	if err != nil {
		t.Fatal(err)
	}
	if graphContents(got) != graphContents(want) || stats.IndexState != "cached" || stats.IndexReason != "refresh_in_progress" {
		t.Fatalf("contention cache mismatch stats=%+v", stats)
	}
}

func TestMatrixIndexDoesNotPersistUnregisteredCodexSession(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	outside := filepath.Join(home, "not-registered")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(profiles["codex"][0].Home, "sessions", "2026", "09", "02", "private-sentinel.jsonl")
	writeMatrixFixture(t, path, `{"type":"session_meta","payload":{"id":"private-id","cwd":"`+outside+`"}}`+"\n"+
		`{"type":"event_msg","payload":{"type":"user_message","message":"PRIVATE-PROMPT-SENTINEL"}}`+"\n")
	index := filepath.Join(home, "matrix-index.json")
	data, _ := refreshFixture(t, index, cfg, profiles)
	if len(data) != 3 {
		t.Fatalf("unregistered session reached graph: %+v", data)
	}
	stored := loadMatrixIndex(index)
	if len(stored.Entries) != 3 {
		t.Fatalf("unregistered session persisted: %d entries", len(stored.Entries))
	}
	raw, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, sentinel := range []string{"private-sentinel", "private-id", "PRIVATE-PROMPT-SENTINEL", outside} {
		if strings.Contains(string(raw), sentinel) {
			t.Fatalf("unregistered sentinel %q persisted", sentinel)
		}
	}
}

func TestMatrixIndexRejectsUnregisteredClaudeEncodePathCollision(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	registered := cfg[0].WorkingDir
	// Claude maps every non-alphanumeric byte to '-'. These two real paths
	// therefore share one provider directory even though only one is registered.
	outside := filepath.Join(home, "project.")
	registeredCollision := filepath.Join(home, "project_")
	if claude.EncodePath(outside) != claude.EncodePath(registeredCollision) {
		t.Fatal("fixture paths do not collide under Claude encoding")
	}
	if err := os.Rename(registered, registeredCollision); err != nil {
		t.Fatal(err)
	}
	cfg[0].WorkingDir = registeredCollision
	collidingDir := filepath.Join(profiles["claude"][0].Home, "projects", claude.EncodePath(outside))
	writeMatrixFixture(t, filepath.Join(collidingDir, "outside-secret.jsonl"),
		`{"type":"user","cwd":"`+outside+`","uuid":"private-u","message":{"role":"user","content":"CLAUDE-PRIVATE-SENTINEL"}}`+"\n"+
			`{"type":"assistant","uuid":"private-a","message":{"role":"assistant","content":"secret"}}`+"\n")
	// Update the legitimate session's recorded cwd after moving the fixture.
	legitimate := filepath.Join(collidingDir, "c1.jsonl")
	body, err := os.ReadFile(paths["claude"])
	if err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, legitimate, strings.ReplaceAll(string(body), registered, registeredCollision))

	index := filepath.Join(home, "matrix-index.json")
	data, _ := refreshFixture(t, index, cfg, profiles)
	if len(data) != 1 || data[0].Source != "claude" || data[0].Title != "index alpha" {
		t.Fatalf("colliding unregistered Claude session reached graph: %+v", data)
	}
	raw, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, sentinel := range []string{"outside-secret", "private-u", "CLAUDE-PRIVATE-SENTINEL", outside} {
		if strings.Contains(string(raw), sentinel) {
			t.Fatalf("unregistered Claude collision sentinel %q persisted", sentinel)
		}
	}
}

func TestMatrixIndexPurgesProjectRemovedFromRegistry(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	removedPath := cfg[0].WorkingDir
	stats := &sessiongraph.BuildStats{}
	data, _, _, _, err := refreshMatrixIndex(index, nil, profiles, stats)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 || len(loadMatrixIndex(index).Entries) != 0 || stats.IndexDeletes != 3 {
		t.Fatalf("removed project survived data=%+v stats=%+v", data, stats)
	}
	raw, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), removedPath) || strings.Contains(string(raw), "index gamma") {
		t.Fatalf("removed project details remain in index: %s", raw)
	}
}

func TestMatrixIndexTombstonePersistsAcrossSchemaRebuildAndClearsOnReturn(t *testing.T) {
	home, cfg, profiles, paths := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	removedBody, err := os.ReadFile(paths["codex"])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths["codex"]); err != nil {
		t.Fatal(err)
	}
	_, stats := refreshFixture(t, index, cfg, profiles)
	stored := loadMatrixIndex(index)
	if stats.IndexDeletes != 1 || len(stored.Tombstones) != 1 {
		t.Fatalf("deletion not tombstoned stats=%+v tombstones=%+v", stats, stored.Tombstones)
	}
	for _, tombstone := range stored.Tombstones {
		if tombstone.Reason != "source_removed" || tombstone.Fingerprint == "" || tombstone.SourceKey == "" {
			t.Fatalf("incomplete tombstone: %+v", tombstone)
		}
	}
	stored.Schema = 0
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	loaded := loadMatrixIndex(index)
	if loaded.present || len(loaded.Tombstones) != 1 {
		t.Fatalf("entry schema reset erased tombstone: %+v", loaded)
	}
	stored.Schema = matrixIndexSchema
	stored.TombstoneSchema = 0
	if err := saveMatrixIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	loaded = loadMatrixIndex(index)
	if !loaded.present || len(loaded.Entries) == 0 || len(loaded.Tombstones) != 0 {
		t.Fatalf("tombstone schema reset corrupted independent entries: %+v", loaded)
	}
	writeMatrixFixture(t, paths["codex"], string(removedBody))
	_, _ = refreshFixture(t, index, cfg, profiles)
	if got := loadMatrixIndex(index); len(got.Tombstones) != 0 {
		t.Fatalf("returned source left stale tombstone: %+v", got.Tombstones)
	}
}

func TestMatrixProjectionIsBoundToExactInventoryAndResetsHotPathStats(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	data, _ := refreshFixture(t, index, cfg, profiles)
	stored := loadMatrixIndex(index)
	graph := sessiongraph.Generate("", data, nil, nil)
	graph.Stats = &sessiongraph.BuildStats{IndexState: "fresh", RootsScanned: 3,
		FilesScanned: 99, TranscriptParses: 3, DurationMS: 400}
	if err := saveMatrixProjection(index, stored.Registry, stored.UpdatedAt, graph, 1, false); err != nil {
		t.Fatal(err)
	}
	loaded := loadMatrixIndex(index)
	got, projects, truncated, ok := cachedMatrixProjection(loaded)
	if !ok || projects != 1 || truncated || len(got.Nodes) != len(graph.Nodes) {
		t.Fatalf("cached projection mismatch ok=%v projects=%d truncated=%v nodes=%d", ok, projects, truncated, len(got.Nodes))
	}
	if got.Stats.IndexState != "cached" || got.Stats.IndexReason != "cached_only" ||
		got.Stats.RootsScanned != 0 || got.Stats.FilesScanned != 0 || got.Stats.TranscriptParses != 0 {
		t.Fatalf("cached projection retained refresh work: %+v", got.Stats)
	}

	// A stale producer cannot attach its graph to a newer atomic inventory.
	oldUpdatedAt := loaded.UpdatedAt
	loaded.UpdatedAt = loaded.UpdatedAt.Add(time.Second)
	loaded.Projection = nil
	if err := saveMatrixIndex(index, loaded); err != nil {
		t.Fatal(err)
	}
	if err := saveMatrixProjection(index, loaded.Registry, oldUpdatedAt, graph, 1, false); err != nil {
		t.Fatal(err)
	}
	if got := loadMatrixIndex(index); got.Projection != nil {
		t.Fatal("stale graph projection overwrote newer inventory")
	}
}

func TestMatrixCacheCompatibilityIncludesProfileSet(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	before := loadMatrixIndex(index)
	profiles["codex"] = append(profiles["codex"], agentaccount.Profile{Name: "work", Home: filepath.Join(home, "work-codex")})
	_, projectIdentity := matrixProjects(cfg)
	afterIdentity := matrixInventoryIdentity(projectIdentity, profiles)
	if before.Registry == afterIdentity {
		t.Fatal("Profile change did not invalidate Matrix cache compatibility")
	}
	// If the first refresh under the new Profile set meets an unreadable root,
	// that root is isolated (per-entry admission): it serves its retained
	// entries, is marked, and the refresh reports stale rather than failing.
	badRoot := filepath.Join(profiles["claude"][0].Home, "projects")
	if err := os.RemoveAll(badRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badRoot, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	stats := &sessiongraph.BuildStats{}
	if _, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats); err != nil || stats.IndexState != "stale" {
		t.Fatalf("isolated root failure: err=%v state=%s", err, stats.IndexState)
	}
	for _, p := range stats.Profiles {
		if p.Provider == "codex" && p.Account == "work" {
			t.Fatalf("a never-created account root must not appear: %+v", p)
		}
	}
}

func TestMatrixIndexFilePermissions(t *testing.T) {
	home, cfg, profiles, _ := matrixFixture(t)
	index := filepath.Join(home, "matrix-index.json")
	_, _ = refreshFixture(t, index, cfg, profiles)
	info, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("index permissions %o", info.Mode().Perm())
	}
}

// BenchmarkMatrixIndexWarm is a repeatable, no-change fixture measurement:
// GOCACHE=/private/tmp/commandem-matrix-gocache go test ./cmd/commandem -run '^$' -bench '^BenchmarkMatrixIndexWarm$' -benchtime=10x -count=1
func BenchmarkMatrixIndexWarm(b *testing.B) {
	home, cfg, profiles, _ := matrixFixture(b)
	index := filepath.Join(home, "matrix-index.json")
	if _, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, &sessiongraph.BuildStats{}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats := &sessiongraph.BuildStats{}
		if _, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats); err != nil {
			b.Fatal(err)
		}
		if stats.TranscriptParses != 0 || stats.RootsScanned != 3 {
			b.Fatalf("warm inventory changed: %+v", stats)
		}
	}
}

// BenchmarkMatrixIndexCold is BenchmarkMatrixIndexWarm's cold-rebuild sibling
// (Task 600.7's latency gate): every iteration refreshes into a FRESH index
// path, so no previous entry can be reused and every transcript is parsed.
// Comparing its ns/op against BenchmarkMatrixIndexWarm's gives a warm/cold
// RATIO rather than a bare absolute number -- the form Task 600.7 asks for,
// kept out of the unit suite (this file's assertions stay count-based; see
// TestMatrixIndexFrozenFixtureParityAndWarmReuse) because wall-clock here is
// load-sensitive: a probe on this same fixture measured warm/cold ratios
// swinging from 0.6 to 1.7 run to run on a busy host, which a hard-coded
// threshold in `go test ./...` would turn into exactly the kind of flaky,
// load-sensitive assertion the gate must not be. Opt-in only:
// GOCACHE=/private/tmp/commandem-matrix-gocache go test ./cmd/commandem -run '^$' -bench '^BenchmarkMatrixIndex(Cold|Warm)$' -benchtime=10x -count=1
func BenchmarkMatrixIndexCold(b *testing.B) {
	home, cfg, profiles, _ := matrixFixture(b)
	for i := 0; i < b.N; i++ {
		index := filepath.Join(home, fmt.Sprintf("matrix-index-cold-%d.json", i))
		stats := &sessiongraph.BuildStats{}
		if _, _, _, _, err := refreshMatrixIndex(index, cfg, profiles, stats); err != nil {
			b.Fatal(err)
		}
		if stats.TranscriptParses == 0 || stats.RootsScanned != 3 {
			b.Fatalf("cold rebuild unexpectedly reused a cache: %+v", stats)
		}
	}
}
