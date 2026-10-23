package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// These controls compile against existing APIs. GenerateWithOptions supplies
// actual scorer evidence; only the private compatible index/transcript fixture
// is seeded. No provider or model is invoked and no graph policy is changed.
func TestTransitionSimilarityBaselineCosine(t *testing.T) {
	transitionSimilarityBaseline(t, "cosine", false)
}
func TestTransitionSimilarityBaselineMixed(t *testing.T) {
	transitionSimilarityBaseline(t, "mixed", false)
}
func TestTransitionSimilarityBaselineLexical(t *testing.T) {
	transitionSimilarityBaseline(t, "lexical", false)
}
func TestTransitionSimilarityBaselineLearnedOverlay(t *testing.T) {
	transitionSimilarityBaseline(t, "mixed", true)
}
func TestTransitionSimilarityBaselineLegacyHealthy(t *testing.T) {
	transitionSimilarityBaseline(t, "legacy", false)
}

func transitionSimilarityBaseline(t *testing.T, mode string, learned bool) {
	t.Helper()
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	project := filepath.Join(home, "repo")
	for key, value := range map[string]string{
		"HOME": home, "COMMANDEM_HOME": supportDir, "COMMANDEM_SUPPORT_DIR": supportDir, "POLARIS_HOME": "",
		"CODEX_HOME": filepath.Join(home, ".codex"), "CLAUDE_CONFIG_DIR": filepath.Join(home, ".claude"), "GEMINI_CLI_HOME": filepath.Join(home, ".gemini"),
		"COMMANDEM_EMBED_MODEL": "", "POLARIS_EMBED_MODEL": "", "COMMANDEM_EMBED_URL": "", "COMMANDEM_LOCAL_LLM_URL": "", "COMMANDEM_EMBED_HELPER": "",
		"COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": "", "COMMANDEM_NO_DOTENV": "1",
	} {
		t.Setenv(key, value)
	}
	// The command's existing best-effort capture worker must finish before test
	// environment restoration. The manifest does not opt this project in.
	t.Cleanup(func() {
		deadline := time.Now().Add(time.Second)
		for len(matrixLearningRecorderSlot) != 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if len(matrixLearningRecorderSlot) != 0 {
			t.Error("INVALID_FIXTURE: private capture worker did not close")
		}
	})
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
	data := []sessiongraph.SessionData{
		{ID: "s1", Title: "Parser source", Summary: "parser syntax boundary alpha", Source: "codex", Account: "default", Project: "P"},
		{ID: "s2", Title: "Parser neighbor", Summary: "parser syntax boundary beta", Source: "codex", Account: "default", Project: "P"},
		{ID: "s3", Title: "Renderer opposite", Summary: "renderer canvas compositor gamma", Source: "codex", Account: "default", Project: "P"},
	}
	calls := 0
	var embed func(string) ([]float32, error)
	if mode == "cosine" || mode == "mixed" {
		embed = func(text string) ([]float32, error) {
			calls++
			if mode == "mixed" && strings.Contains(text, "renderer") {
				return nil, errors.New("PRIVATE_FAKE_BACKEND_CANARY")
			}
			return []float32{1, 0}, nil
		}
	}
	graph := sessiongraph.GenerateWithOptions("", data, nil, embed, sessiongraph.GenerateOptions{})
	expectedEffective := "lexical_weighted_jaccard"
	wantCosine, wantLexical, wantFallback, wantCalls := 0, 3, 0, 0
	if mode == "cosine" {
		expectedEffective = "embedding_cosine"
		wantCosine, wantLexical, wantFallback, wantCalls = 3, 0, 0, 3
	}
	if mode == "mixed" {
		expectedEffective = "mixed"
		wantCosine, wantLexical, wantFallback, wantCalls = 1, 2, 2, 3
	}
	if graph.Scorer == nil || len(graph.Nodes) != 3 || graph.Scorer.EffectiveBackend != expectedEffective || graph.Scorer.CosinePairs != wantCosine || graph.Scorer.LexicalPairs != wantLexical || graph.Scorer.FallbackPairs != wantFallback || calls != wantCalls {
		t.Fatalf("INVALID_FIXTURE: actual generated scorer/callbacks: calls=%d scorer=%+v", calls, graph.Scorer)
	}
	sourceID := sessiongraph.MatrixNodeID("codex", "default", "s1")
	neighborID := sessiongraph.MatrixNodeID("codex", "default", "s2")
	connected := false
	for i := range graph.Edges {
		edge := &graph.Edges[i]
		if edge.Kind != "similar" {
			continue
		}
		if (edge.Parent == sourceID && edge.Child == neighborID) || (edge.Child == sourceID && edge.Parent == neighborID) {
			connected = true
		}
		if learned {
			edge.BaselineWeight = edge.Weight
			edge.ScoreSource = "learned:synthetic-link-v1"
		}
	}
	if !connected {
		t.Fatal("INVALID_FIXTURE: no actual source-neighbor edge survived the generated scorer")
	}
	if mode == "legacy" {
		graph.Scorer = nil
	}
	for _, providerHome := range []string{filepath.Join(home, ".codex"), filepath.Join(home, ".claude"), filepath.Join(home, ".gemini")} {
		if err := os.MkdirAll(providerHome, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	configs := []registry.ProjectConfig{{Name: "P", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, projectIdentity := matrixProjects(configs)
	now := time.Now().UTC()
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema, Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: now, Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	for _, sd := range data {
		path := filepath.Join(home, ".codex", "sessions", sd.ID+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		transcript := fmt.Sprintf("{\"timestamp\":\"2026-10-23T10:00:00Z\",\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n{\"timestamp\":\"2026-10-23T10:00:01Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":%q}}\n{\"timestamp\":\"2026-10-23T10:00:02Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"agent_message\",\"message\":%q}}\n", sd.ID, project, "visible fixture "+sd.ID, "reviewed fixture result "+sd.ID)
		if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
			t.Fatal(err)
		}
		digest, err := matrixDigest(path)
		if err != nil {
			t.Fatal(err)
		}
		entry := matrixIndexEntry{Provider: "codex", Account: "default", Root: filepath.Join(home, ".codex"), Path: path, SourceKey: sd.ID, CWD: project, Parser: "codex-v1", Digest: digest, Size: int64(len(transcript)), Valid: true, Activity: now, Data: sd}
		idx.Entries[matrixEntryKey(entry)] = entry
	}
	idx.Projection = &matrixGraphProjection{EvidenceRevision: matrixProjectionEvidenceRevision, IndexUpdatedAt: idx.UpdatedAt, Graph: graph, ProjectsWithSession: 1}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	loaded := loadMatrixIndex(matrixIndexPath())
	if !loaded.present || loaded.Projection == nil || len(loaded.Entries) != 3 {
		t.Fatal("INVALID_FIXTURE: compatible saved projection not admitted")
	}
	freshConfigs, registryErr := registry.Load()
	if registryErr != nil {
		t.Fatal(registryErr)
	}
	_, freshProjectIdentity := matrixProjects(freshConfigs)
	freshProfiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		freshProfiles[provider] = sessionProfiles(provider)
	}
	if idx.Registry != matrixInventoryIdentity(freshProjectIdentity, freshProfiles) {
		t.Fatal("INVALID_FIXTURE: provider/registry identity changed after fixture construction")
	}
	code, output := execVerb(t, "transition", "preview", "--json", "--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", sourceID, "--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge")
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: actual preview refused: code=%d output=%s", code, output)
	}
	var preview transitionPreviewResult
	if err := json.Unmarshal([]byte(output), &preview); err != nil {
		t.Fatalf("INVALID_FIXTURE: decode preview: %v output=%s", err, output)
	}
	if preview.Plan.Status != "needs_review" || preview.Plan.Policy != "matrix_bridge" || preview.Plan.Privacy.Decision != "allow" || preview.Preview.PlanRevision != preview.Plan.PlanRevision || preview.Preview.PreviewRevision == "" {
		t.Fatalf("INVALID_FIXTURE: preview/privacy/revision admission failed: %+v", preview)
	}
	wantKind, wantVersion := "deterministic", "matrix-deterministic-v1"
	if learned {
		wantKind, wantVersion = "learned", "synthetic-link-v1"
	}
	if preview.Plan.Matrix.ScorerKind != wantKind || preview.Plan.Matrix.ScorerVersion != wantVersion || preview.Preview.ScorerKind != wantKind || preview.Preview.ScorerVersion != wantVersion {
		t.Fatalf("INVALID_FIXTURE: existing scorer labels changed: matrix=%+v preview=%+v", preview.Plan.Matrix, preview.Preview)
	}
	selected := ""
	for _, candidate := range preview.Plan.Bridge.Candidates {
		if candidate.Source.Session.MatrixNodeID == neighborID {
			if candidate.State != "eligible" || candidate.Score == nil {
				t.Fatalf("INVALID_FIXTURE: neighbor is not scored/eligible: %+v", candidate)
			}
			selected = candidate.ID
		}
	}
	if selected == "" {
		t.Fatal("INVALID_FIXTURE: source's actual direct neighbor absent from preview")
	}
	visibleSelected := false
	for _, item := range preview.Preview.Items {
		if item.CandidateID == selected {
			visibleSelected = true
			if !strings.Contains(item.DisplayText, "visible fixture s2") || !strings.Contains(item.DisplayText, "reviewed fixture result s2") || item.Privacy.Decision != "allow" {
				t.Fatalf("INVALID_FIXTURE: source visibility/privacy not delivered: %+v", item)
			}
		}
	}
	if !visibleSelected {
		t.Fatal("INVALID_FIXTURE: selected neighbor item was not displayed")
	}
	previewJSON := []byte(output)
	previewPath := filepath.Join(home, "preview.json")
	if err := os.WriteFile(previewPath, previewJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	code, reviewOutput := execVerb(t, "transition", "review", "--json", "--preview-file", previewPath, "--select", selected)
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: real source-revalidated review refused: code=%d output=%s", code, reviewOutput)
	}
	var reviewed transitionReviewResult
	if err := json.Unmarshal([]byte(reviewOutput), &reviewed); err != nil {
		t.Fatalf("INVALID_FIXTURE: decode review: %v output=%s", err, reviewOutput)
	}
	if reviewed.Reviewed.Status != "ready" || reviewed.Reviewed.ManifestDraft == nil || reviewed.Reviewed.ManifestDraft.Transition == nil || !strings.Contains(reviewed.Reviewed.Payload, "visible fixture s2") || !strings.Contains(reviewed.Reviewed.Payload, "reviewed fixture result s2") || reviewed.Reviewed.PayloadRevision == "" {
		t.Fatalf("INVALID_FIXTURE: selected source/payload/manifest not delivered: %+v", reviewed)
	}
	if len(reviewed.Evidence.Review.SelectedIDs) != 1 || reviewed.Evidence.Review.SelectedIDs[0] != selected {
		t.Fatal("INVALID_FIXTURE: effective selected identity changed")
	}
	transition := reviewed.Reviewed.ManifestDraft.Transition
	if transition.ScorerKind != wantKind || transition.ScorerVersion != wantVersion {
		t.Fatalf("INVALID_FIXTURE: manifest existing scorer labels changed: %+v", transition)
	}
	selectedEntries := 0
	for _, entry := range reviewed.Reviewed.ManifestDraft.Entries {
		if entry.State == "selected" {
			selectedEntries++
			if entry.Permission != "allowed" || entry.Exclusion != "" || entry.Retrieval == nil || entry.Retrieval.Ranker != wantKind+":"+wantVersion {
				t.Fatalf("INVALID_FIXTURE: selected manifest identity/permission/ranker: %+v", entry)
			}
		}
	}
	if selectedEntries != 1 {
		t.Fatalf("INVALID_FIXTURE: selected entries=%d", selectedEntries)
	}
	if strings.Contains(output+reviewOutput, "PRIVATE_FAKE_BACKEND_CANARY") {
		t.Fatal("INVALID_FIXTURE: backend canary escaped to CLI")
	}
	// Complete actual preview and source-revalidated review BEFORE metadata
	// assertions. A missing new field cannot hide broken fixture delivery.
	if mode == "legacy" {
		return
	}
	var previewMap, reviewMap map[string]any
	if err := json.Unmarshal(previewJSON, &previewMap); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(reviewOutput), &reviewMap); err != nil {
		t.Fatal(err)
	}
	for _, site := range []struct {
		name string
		root map[string]any
		path []string
	}{
		{"plan.matrix", previewMap, []string{"plan", "matrix"}},
		{"preview", previewMap, []string{"preview"}},
		{"manifest.transition", reviewMap, []string{"reviewed", "manifest_draft", "transition"}},
	} {
		parent := transitionSimilarityBaselineObject(t, site.root, site.path...)
		value, ok := parent["similarity_observation"].(map[string]any)
		if !ok {
			t.Errorf("SIMILARITY_OBSERVATION_MISSING: %s lost actual graph-wide %s scorer evidence", site.name, expectedEffective)
			continue
		}
		if value["schema_version"] != float64(1) || value["scope"] != "graph_build" || value["state"] != "recorded" || value["algorithm_revision"] != sessiongraph.SimilarityScorerRevision || value["effective_backend"] != expectedEffective || value["cosine_pairs"] != float64(wantCosine) || value["lexical_pairs"] != float64(wantLexical) || value["fallback_pairs"] != float64(wantFallback) {
			t.Errorf("SIMILARITY_OBSERVATION_INCORRECT: %s: %+v", site.name, value)
		}
	}
}

func transitionSimilarityBaselineObject(t *testing.T, root map[string]any, path ...string) map[string]any {
	t.Helper()
	current := root
	for _, name := range path {
		next, ok := current[name].(map[string]any)
		if !ok {
			t.Fatalf("INVALID_FIXTURE: missing existing JSON object at %s", strings.Join(path, "."))
		}
		current = next
	}
	return current
}
