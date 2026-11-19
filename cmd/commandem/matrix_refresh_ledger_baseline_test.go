package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Existing APIs only: these arms compile before the observer exists. A real
// private source must produce its expected graph before the missing additive
// status block counts as a feature failure. Disk persistence is best-effort
// and is deliberately not a success requirement for the normal refresh arm.
func TestMatrixRefreshLedgerBaselineNormalGraphRecordsPublication(t *testing.T) {
	home, state := matrixRefreshLedgerBaselineEnvironment(t)
	project := matrixRefreshLedgerBaselineProject(t, home, state)
	const native = "synthetic-refresh-normal"
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), project, native)

	code, out := execVerb(t, "sessions", "--graph", "--all", "--json")
	if code != 0 {
		t.Fatalf("FIXTURE_INVALID: normal private graph code=%d output=%s", code, out)
	}
	var graph struct {
		Nodes []sessiongraph.Node      `json:"nodes"`
		Stats *sessiongraph.BuildStats `json:"build_stats"`
	}
	if err := json.Unmarshal([]byte(out), &graph); err != nil {
		t.Fatalf("FIXTURE_INVALID: normal graph JSON: %v", err)
	}
	if len(graph.Nodes) != 1 || graph.Nodes[0].ProviderSessionID() != native ||
		graph.Nodes[0].Source != "codex" || graph.Nodes[0].Account != "default" ||
		graph.Nodes[0].Project != "LedgerFixture" || !graph.Nodes[0].Root ||
		graph.Stats == nil || graph.Stats.IndexState != "fresh" || graph.Stats.TranscriptParses != 1 {
		t.Fatalf("FIXTURE_INVALID: private source did not produce expected fresh node: nodes=%+v stats=%+v", graph.Nodes, graph.Stats)
	}
	idx := loadMatrixIndex(matrixIndexPath())
	retained, projects, truncated, compatible := cachedMatrixProjection(idx)
	if !idx.present || !compatible || projects != 1 || truncated ||
		len(retained.Nodes) != 1 || retained.Nodes[0].ProviderSessionID() != native {
		t.Fatalf("FIXTURE_INVALID: normal refresh did not publish its compatible projection: present=%v compatible=%v projects=%d truncated=%v nodes=%+v", idx.present, compatible, projects, truncated, retained.Nodes)
	}

	status := matrixRefreshLedgerBaselineStatus(t)
	raw, ok := status["refresh_attempts"]
	if !ok {
		t.Fatal("REFRESH_OBSERVATION_MISSING: actual learning-status lacks refresh_attempts after a verified normal global refresh")
	}
	var observation struct {
		SchemaVersion int    `json:"schema_version"`
		Exhaustive    *bool  `json:"exhaustive"`
		ReadState     string `json:"read_state"`
	}
	if err := json.Unmarshal(raw, &observation); err != nil {
		t.Fatalf("REFRESH_OBSERVATION_INVALID: additive status block: %v", err)
	}
	if observation.SchemaVersion != 1 || observation.Exhaustive == nil || *observation.Exhaustive || observation.ReadState == "" {
		t.Fatalf("REFRESH_OBSERVATION_INVALID: want schema1, explicit nonexhaustive and categorical read state: %+v", observation)
	}
}

func TestMatrixRefreshLedgerBaselineCachedGraphDoesNotCreateLedger(t *testing.T) {
	home, state := matrixRefreshLedgerBaselineEnvironment(t)
	project := matrixRefreshLedgerBaselineProject(t, home, state)
	configs := []registry.ProjectConfig{{Name: "LedgerFixture", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	at := time.Date(2026, time.October, 23, 18, 0, 0, 0, time.UTC)
	idx := MatrixIndex{
		Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
		Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: at,
		Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{},
		Projection: &matrixGraphProjection{
			EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: at,
			Graph:               sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "cached-ledger-control", SessionID: "cached-native", Project: "LedgerFixture", Source: "codex", Account: "default", Root: true}}},
			ProjectsWithSession: 1,
		},
	}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	matrixRefreshLedgerBaselineAssertAbsent(t, filepath.Join(state, "matrix_refresh_v1"))
	code, out := execVerb(t, "sessions", "--graph", "--all", "--cached", "--json")
	if code != 0 {
		t.Fatalf("cached graph code=%d output=%s", code, out)
	}
	var graph struct {
		Nodes []sessiongraph.Node      `json:"nodes"`
		Stats *sessiongraph.BuildStats `json:"build_stats"`
	}
	if err := json.Unmarshal([]byte(out), &graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) != 1 || graph.Nodes[0].ID != "cached-ledger-control" ||
		graph.Stats == nil || graph.Stats.IndexState != "cached" ||
		graph.Stats.RootsScanned != 0 || graph.Stats.FilesScanned != 0 || graph.Stats.TranscriptParses != 0 {
		t.Fatalf("cached read changed its original graph or scanned sources: nodes=%+v stats=%+v", graph.Nodes, graph.Stats)
	}
	after, err := os.ReadFile(matrixIndexPath())
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("cached graph changed the retained index: read_error=%v equal=%v", err, bytes.Equal(before, after))
	}
	matrixRefreshLedgerBaselineAssertAbsent(t, filepath.Join(state, "matrix_refresh_v1"))
}

func TestMatrixRefreshLedgerBaselineLearningStatusDoesNotCreateLedger(t *testing.T) {
	_, state := matrixRefreshLedgerBaselineEnvironment(t)
	matrixRefreshLedgerBaselineAssertAbsent(t, matrixIndexPath())
	matrixRefreshLedgerBaselineAssertAbsent(t, filepath.Join(state, "matrix_refresh_v1"))
	_ = matrixRefreshLedgerBaselineStatus(t)
	matrixRefreshLedgerBaselineAssertAbsent(t, matrixIndexPath())
	matrixRefreshLedgerBaselineAssertAbsent(t, filepath.Join(state, "matrix_refresh_v1"))
}

func matrixRefreshLedgerBaselineEnvironment(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	for _, key := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME", "COMMANDEM_EMBED_MODEL", "POLARIS_EMBED_MODEL", "COMMANDEM_EMBED_URL", "COMMANDEM_LOCAL_LLM_URL", "COMMANDEM_EMBED_HELPER"} {
		t.Setenv(key, "")
	}
	return home, state
}

func matrixRefreshLedgerBaselineProject(t *testing.T, home, state string) string {
	t.Helper()
	project := filepath.Join(home, "synthetic-project")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	writeMatrixFixture(t, filepath.Join(state, "projects", "LedgerFixture.toml"), fmt.Sprintf("name = %q\nworking_dir = %q\n", "LedgerFixture", project))
	return project
}

func matrixRefreshLedgerBaselineStatus(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	code, out := execVerb(t, "sessions", "--learning-status", "--json")
	if code != 0 {
		t.Fatalf("existing learning-status code=%d output=%s", code, out)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"labels", "minimum_labels", "corpus", "model"} {
		if _, ok := result[key]; !ok {
			t.Fatalf("existing learning-status lost %q", key)
		}
	}
	var labels int
	if err := json.Unmarshal(result["labels"], &labels); err != nil || labels != 0 {
		t.Fatalf("private empty feedback was changed: labels=%d error=%v", labels, err)
	}
	return result
}

func matrixRefreshLedgerBaselineAssertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("read-only control created unexpected state: %v", err)
	}
}
