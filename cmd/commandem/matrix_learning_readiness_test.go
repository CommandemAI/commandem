package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Existing APIs only. These fixtures write synthetic judgments/model bytes to
// an owned private support directory. No fitting or activation command runs.
func TestMatrixLearningReadinessBaselineEmpty(t *testing.T) {
	f := newMatrixLearningReadinessFixture(t)
	f.assertJSON(t, false, false)
}
func TestMatrixLearningReadinessBaselineQualifiedCorpus(t *testing.T) {
	f := newMatrixLearningReadinessFixture(t)
	f.seedQualifiedCorpus(t)
	f.assertJSON(t, true, false)
}
func TestMatrixLearningReadinessBaselineActiveModel(t *testing.T) {
	f := newMatrixLearningReadinessFixture(t)
	f.seedQualifiedCorpus(t)
	model := sessiongraph.LinkModel{SchemaVersion: 2, FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
		Version: "synthetic-readiness-fixture", CreatedAt: time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC), Active: true,
		Weights: []float64{0, 1, 0, 0, 0, 0, 0}, Metrics: sessiongraph.LearningMetrics{Labels: 120}}
	if err := sessiongraph.SaveLinkModel(model); err != nil {
		t.Fatalf("INVALID_FIXTURE: synthetic model was not admitted: %v", err)
	}
	admitted, err := sessiongraph.LoadLinkModel()
	if err != nil || !reflect.DeepEqual(admitted, model) {
		t.Fatalf("INVALID_FIXTURE: recorded active fixture did not round trip: %+v %v", admitted, err)
	}
	f.assertJSON(t, true, true)
}
func TestMatrixLearningReadinessBaselineHuman(t *testing.T) {
	f := newMatrixLearningReadinessFixture(t)
	feedback, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		t.Fatal(err)
	}
	corpus := sessiongraph.InspectTrainingCorpus(feedback)
	if corpus.Ready || corpus.Labels != 0 || corpus.MinimumLabels != 120 {
		t.Fatalf("INVALID_FIXTURE: empty corpus precondition: %+v", corpus)
	}
	before := f.inventory(t)
	code, out := execVerb(t, "sessions", "--learning-status")
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: existing human status failed: code=%d output=%s", code, out)
	}
	header := fmt.Sprintf("Matrix learning: %d/%d labels; %d/%d projects; %d/%d providers; cross-provider %d/%d; active=false version=", corpus.Labels, corpus.MinimumLabels, corpus.Projects, corpus.MinimumProjects, corpus.Providers, corpus.MinimumProviders, corpus.CrossProviderLabels, corpus.MinimumCrossProvider)
	if !strings.Contains(out, header) || !strings.Contains(out, "training blocked: "+corpus.BlockedReason) || !strings.Contains(out, fmt.Sprintf("Matrix refresh journal: state=%s complete=%v valid_records=0; not exhaustive;", matrixLearningReadinessJournalState(), matrixLearningReadinessJournalComplete())) {
		t.Fatalf("INVALID_FIXTURE: old human header/block/journal output changed: %s", out)
	}
	f.assertUntouched(t, before)
	// One intentional assertion only, after every existing output/I/O witness.
	required := []string{"Ordinary-use learning: not connected", "explicit project opt-in", "best effort", "Whole-bundle usefulness evidence: connected for explicit ratings", "retained observations are not a training dataset", "candidate fitting and promotion are not implemented", "--train-links trains and activates", "linear logistic link scorer"}
	var missing []string
	for _, want := range required {
		if !strings.Contains(out, want) {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		t.Errorf("LEARNING_PIPELINE_DISCLOSURE_MISSING: human status lacks required capability disclosures: %v", missing)
	}
}
func TestMatrixLearningReadinessBaselineMalformedModelKeepsRefusal(t *testing.T) {
	f := newMatrixLearningReadinessFixture(t)
	malformed := sessiongraph.LinkModel{SchemaVersion: 99, FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
		Version: "PRIVATE_READINESS_VERSION_CANARY", Active: true, Weights: []float64{0, 1, 0, 0, 0, 0, 0}}
	data, err := json.Marshal(malformed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.support, "matrix_link_model.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, modelErr := sessiongraph.LoadLinkModel()
	if modelErr == nil || !strings.Contains(modelErr.Error(), "incompatible schema version") {
		t.Fatalf("INVALID_FIXTURE: malformed active model was not refused: %v", modelErr)
	}
	before := f.inventory(t)
	code, out := execVerb(t, "sessions", "--learning-status", "--json")
	if code != 1 || !strings.Contains(out, "commandem: "+modelErr.Error()) {
		t.Fatalf("existing model refusal changed: code=%d output=%s", code, out)
	}
	if strings.Contains(out, "ordinary_use_pipeline") || strings.Contains(out, "PRIVATE_READINESS_VERSION_CANARY") || strings.Contains(out, `"corpus"`) {
		t.Fatalf("error fabricated status or leaked synthetic model metadata: %s", out)
	}
	f.assertUntouched(t, before)
}

type matrixLearningReadinessFixture struct{ home, support string }

func newMatrixLearningReadinessFixture(t *testing.T) *matrixLearningReadinessFixture {
	t.Helper()
	home := t.TempDir()
	f := &matrixLearningReadinessFixture{home: home, support: filepath.Join(home, "support")}
	for key, value := range map[string]string{
		"HOME": home, "COMMANDEM_HOME": f.support, "COMMANDEM_SUPPORT_DIR": f.support, "POLARIS_HOME": "",
		"CODEX_HOME": filepath.Join(home, ".codex"), "CLAUDE_CONFIG_DIR": filepath.Join(home, ".claude"), "GEMINI_CLI_HOME": filepath.Join(home, ".gemini"),
		"COMMANDEM_EMBED_MODEL": "", "POLARIS_EMBED_MODEL": "", "COMMANDEM_EMBED_URL": "", "COMMANDEM_LOCAL_LLM_URL": "", "COMMANDEM_EMBED_HELPER": "",
		"COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": "", "COMMANDEM_NO_DOTENV": "1",
	} {
		t.Setenv(key, value)
	}
	if err := os.MkdirAll(f.support, 0o700); err != nil {
		t.Fatal(err)
	}
	f.assertNoCaptureArtifacts(t)
	return f
}
func (f *matrixLearningReadinessFixture) seedQualifiedCorpus(t *testing.T) {
	t.Helper()
	var items []sessiongraph.LinkFeedback
	providers := []string{"claude", "codex", "gemini"}
	for i := 0; i < 120; i++ {
		items = append(items, sessiongraph.LinkFeedback{From: fmt.Sprintf("synthetic-left-%03d", i), To: fmt.Sprintf("synthetic-right-%03d", i),
			FromProject: fmt.Sprintf("Synthetic-%d", i%8), ToProject: fmt.Sprintf("Synthetic-%d", (i+1)%8),
			FromProvider: providers[i%3], ToProvider: providers[(i+1)%3], FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
			Related: i%2 == 0, Features: sessiongraph.LinkFeatures{Similarity: .5, CrossProvider: true, TimeProximity: .5}, CreatedAt: time.Date(2026, time.October, 23, 12, 0, i, 0, time.UTC)})
	}
	for start := 0; start < len(items); start += 40 {
		if err := sessiongraph.RecordLinkFeedbackBatch(items[start : start+40]); err != nil {
			t.Fatalf("INVALID_FIXTURE: synthetic judgment batch refused: %v", err)
		}
	}
	loaded, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		t.Fatal(err)
	}
	corpus := sessiongraph.InspectTrainingCorpus(loaded)
	if len(loaded) != 120 || !corpus.Ready || corpus.Labels != 120 || corpus.Projects != 8 || corpus.Providers != 3 || corpus.CrossProviderLabels != 120 || corpus.Related != 60 || corpus.Unrelated != 60 || corpus.BlockedReason != "" {
		t.Fatalf("INVALID_FIXTURE: literal synthetic judgments did not establish manual corpus admission: %+v rows=%d", corpus, len(loaded))
	}
}
func (f *matrixLearningReadinessFixture) assertJSON(t *testing.T, wantReady, wantActive bool) {
	t.Helper()
	feedback, err := sessiongraph.LoadLinkFeedback()
	if err != nil {
		t.Fatal(err)
	}
	corpus := sessiongraph.InspectTrainingCorpus(feedback)
	model, modelErr := sessiongraph.LoadLinkModel()
	if modelErr != nil && !errors.Is(modelErr, os.ErrNotExist) {
		t.Fatalf("INVALID_FIXTURE: old model not readable: %v", modelErr)
	}
	if corpus.Ready != wantReady || model.Active != wantActive {
		t.Fatalf("INVALID_FIXTURE: old readiness/model witnesses wrong: corpus=%+v model=%+v", corpus, model)
	}
	refresh := inspectMatrixRefresh()
	if refresh.ReadState != matrixLearningReadinessJournalState() || refresh.Complete != matrixLearningReadinessJournalComplete() || refresh.Exhaustive || refresh.ValidRecords != 0 {
		t.Fatalf("INVALID_FIXTURE: private refresh journal not absent: %+v", refresh)
	}
	before := f.inventory(t)
	code, out := execVerb(t, "sessions", "--learning-status", "--json")
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: existing JSON status failed: code=%d output=%s", code, out)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("INVALID_FIXTURE: old JSON status not decodable: %v output=%s", err, out)
	}
	for key, want := range map[string]any{"labels": corpus.Labels, "minimum_labels": corpus.MinimumLabels, "corpus": corpus, "model": model, "refresh_attempts": refresh} {
		raw, ok := got[key]
		if !ok {
			t.Fatalf("INVALID_FIXTURE: existing JSON field %q missing", key)
		}
		expected, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		var a, b any
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(expected, &b); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("INVALID_FIXTURE: existing JSON field %q changed", key)
		}
	}
	f.assertUntouched(t, before)
	raw, ok := got["ordinary_use_pipeline"]
	if !ok {
		t.Errorf("LEARNING_PIPELINE_DISCLOSURE_MISSING: JSON status hides that capture is not connected to labels/fitting/promotion (manual_ready=%v active=%v)", wantReady, wantActive)
		return
	}
	var pipeline map[string]any
	if err := json.Unmarshal(raw, &pipeline); err != nil {
		t.Errorf("LEARNING_PIPELINE_DISCLOSURE_INCORRECT: ordinary_use_pipeline is not an object: %v", err)
		return
	}
	want := map[string]any{"schema_version": float64(1), "scope": "implementation_capability", "state": "not_connected", "capture_recorder": "implemented_explicit_project_opt_in_best_effort", "capture_connected_label_producer": "implemented_explicit_bundle_usefulness_evidence_only", "capture_connected_target": "delivered_bridge_usefulness_v1", "capture_connected_candidate_fit": "not_implemented", "automatic_promotion": "not_implemented", "explicit_training_mode": "train_and_activate", "explicit_model_family": "linear_logistic_link_scorer"}
	if !reflect.DeepEqual(pipeline, want) {
		t.Errorf("LEARNING_PIPELINE_DISCLOSURE_INCORRECT: expected exact closed capability object, got%+v", pipeline)
	}
}
func (f *matrixLearningReadinessFixture) assertNoCaptureArtifacts(t *testing.T) {
	t.Helper()
	for _, name := range []string{"matrix_learning_v1", "matrix_refresh_v1"} {
		if _, err := os.Lstat(filepath.Join(f.support, name)); !os.IsNotExist(err) {
			t.Fatalf("INVALID_FIXTURE: status created or touched unexpected private recorder state %q: %v", name, err)
		}
	}
}
func (f *matrixLearningReadinessFixture) inventory(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(f.support, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(f.support, path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected symlink in owned fixture")
		}
		if info.IsDir() {
			out[rel] = "directory:" + info.Mode().String()
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected nonregular entry in owned fixture")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out[rel] = info.Mode().String() + ":" + hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("INVALID_FIXTURE: private file inventory failed: %v", err)
	}
	return out
}
func (f *matrixLearningReadinessFixture) assertUntouched(t *testing.T, before map[string]string) {
	t.Helper()
	f.assertNoCaptureArtifacts(t)
	if after := f.inventory(t); !reflect.DeepEqual(before, after) {
		t.Fatalf("INVALID_FIXTURE: learning status changed private fixture inventory: before=%v after=%v", before, after)
	}
}

// Journal access is deliberately unsupported outside its existing Darwin/Linux
// contract. Learning status must preserve that old observation on those hosts.
func matrixLearningReadinessJournalState() string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		return "absent"
	}
	return "unsupported"
}
func matrixLearningReadinessJournalComplete() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "linux"
}
