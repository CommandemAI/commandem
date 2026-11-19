package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func writeCodexAccountSession(t *testing.T, home, workingDir, id string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "09", "21")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:00:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:01:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"agent_message\",\"message\":\"done\"}}\n",
		id, workingDir, "prompt from "+id)
	path := filepath.Join(dir, "rollout-test-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionEvidenceRefusesAmbiguousProfileManifest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	g := sessiongraph.Graph{Nodes: []sessiongraph.Node{
		{ID: "matrix-a", SessionID: "same", Project: "P", Source: "codex", Account: "personal"},
		{ID: "matrix-b", SessionID: "same", Project: "P", Source: "codex", Account: "work"},
	}}
	work := contextmanifest.New("", "same", 1, "codex", "", "", "P", "work", 0)
	if _, err := contextmanifest.Write(work); err != nil {
		t.Fatal(err)
	}
	legacy := contextmanifest.New("", "same", 2, "codex", "", "", "P", "", 0)
	if _, err := contextmanifest.Write(legacy); err != nil {
		t.Fatal(err)
	}
	attachSessionEvidence(&g)
	if len(g.Evidence) != 1 || g.Evidence[0].Session != "matrix-b" || g.Evidence[0].ID != "same/1" {
		t.Fatalf("ambiguous manifest crossed Profiles: %+v", g.Evidence)
	}
}

func TestCombinedMatrixCachedPathUsesProjectionWithoutProviderScan(t *testing.T) {
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	project := filepath.Join(home, "repo")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	registryDir := filepath.Join(supportDir, "projects")
	if err := os.MkdirAll(registryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", "P", project)
	if err := os.WriteFile(filepath.Join(registryDir, "P.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{Name: "P", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	now := time.Now().UTC()
	graph := sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "matrix-cached", SessionID: "native", Project: "P", Source: "codex", Account: "default"}}}
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: now,
		Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{},
		Projection: &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: now, Graph: graph, ProjectsWithSession: 1}}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	got, projects, truncated, err := loadCombinedSessionGraph(true)
	if err != nil {
		t.Fatal(err)
	}
	if projects != 1 || truncated || len(got.Nodes) != 1 || got.Nodes[0].ID != "matrix-cached" ||
		got.Stats.IndexState != "cached" || got.Stats.RootsScanned != 0 || got.Stats.FilesScanned != 0 || got.Stats.TranscriptParses != 0 {
		t.Fatalf("cached CLI path rebuilt providers: projects=%d truncated=%v graph=%+v stats=%+v", projects, truncated, got, got.Stats)
	}
}

func TestHistoryAndGraphAggregateNamedCodexAccounts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CODEX_HOME", "")
	workingDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "default-thread")
	writeCodexAccountSession(t, named.Home, workingDir, "work-thread")
	// Reproduce the user's launch context: commandem itself is running inside
	// the named Codex profile, but History/GNN must still discover ~/.codex.
	t.Setenv("CODEX_HOME", named.Home)

	listed, err := listCodexSessionsAcrossAccounts(workingDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("all-account history = %+v, want 2 sessions", listed)
	}
	owners := []string{listed[0].Account, listed[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("history account owners = %v, want [default work]", owners)
	}

	data, _, _, _ := gatherSessionData(registry.ProjectConfig{Name: "Fixture", WorkingDir: workingDir})
	if len(data) != 2 {
		t.Fatalf("all-account graph data = %+v, want 2 sessions", data)
	}
	owners = []string{data[0].Account, data[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("graph account owners = %v, want [default work]", owners)
	}
	graph := sessiongraph.Generate("Fixture", data, nil, nil)
	owners = []string{graph.Nodes[0].Account, graph.Nodes[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("graph node account owners = %v, want [default work]", owners)
	}
}
