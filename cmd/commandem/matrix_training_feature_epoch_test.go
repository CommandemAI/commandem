package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Existing private APIs only. No train command, fitting, provider or owner
// store is needed to observe the shared validator's status contract.
func TestMatrixFeatureEpochStatusBaselineCurrentHealthy(t *testing.T) {
	matrixFeatureEpochStatusBaseline(t, "current")
}

func TestMatrixFeatureEpochStatusBaselineOldOnly(t *testing.T) {
	matrixFeatureEpochStatusBaseline(t, "old_only")
}

func TestMatrixFeatureEpochStatusBaselineMixed(t *testing.T) {
	matrixFeatureEpochStatusBaseline(t, "mixed")
}

func matrixFeatureEpochStatusJSON(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	code, output := execVerb(t, "sessions", "--learning-status", "--json")
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: existing status command failed: code=%d output=%s", code, output)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("INVALID_FIXTURE: existing status JSON does not decode: %v", err)
	}
	return got
}

func matrixFeatureEpochJSONValue(t *testing.T, raw []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("INVALID_FIXTURE: status field is not valid JSON: %v", err)
	}
	return value
}

func matrixFeatureEpochStatusBaseline(t *testing.T, mode string) {
	t.Helper()
	f := newMatrixLearningReadinessFixture(t)
	// This committed private fixture has 120 CROSS-PROVIDER rows, unlike the
	// separate pure epoch fixture's 60. Keep its existing exact counts.
	f.seedQualifiedCorpus(t)
	currentRows, err := sessiongraph.LoadLinkFeedback()
	if err != nil || len(currentRows) != 120 {
		t.Fatalf("INVALID_FIXTURE: current rows not loaded: count=%d err=%v", len(currentRows), err)
	}
	currentCorpus := sessiongraph.InspectTrainingCorpus(currentRows)
	if !currentCorpus.Ready || currentCorpus.BlockedReason != "" ||
		currentCorpus.Projects != 8 || currentCorpus.Providers != 3 ||
		currentCorpus.CrossProviderLabels != 120 || currentCorpus.Related != 60 || currentCorpus.Unrelated != 60 {
		t.Fatalf("INVALID_FIXTURE: current corpus precondition failed: %+v", currentCorpus)
	}
	model := sessiongraph.LinkModel{
		SchemaVersion: 2, FeatureRevision: sessiongraph.CurrentLinkFeatureRevision,
		Version: "synthetic-feature-epoch-status", Active: true,
		CreatedAt: time.Date(2026, time.October, 23, 12, 0, 0, 0, time.UTC),
		Weights:   []float64{0, 1, 0, 0, 0, 0, 0},
		Metrics:   sessiongraph.LearningMetrics{Labels: 120},
	}
	if err := sessiongraph.SaveLinkModel(model); err != nil {
		t.Fatalf("INVALID_FIXTURE: literal current model rejected: %v", err)
	}
	admitted, err := sessiongraph.LoadLinkModel()
	if err != nil || !reflect.DeepEqual(admitted, model) {
		t.Fatalf("INVALID_FIXTURE: literal model did not round-trip: %v", err)
	}
	// The existing helper checks unchanged corpus/model/refresh fields, exact
	// ordinary-use capability fields, and absence of capture/store mutations.
	f.assertJSON(t, true, true)
	healthy := matrixFeatureEpochStatusJSON(t)
	var healthyCorpus sessiongraph.TrainingCorpusStatus
	if err := json.Unmarshal(healthy["corpus"], &healthyCorpus); err != nil || !reflect.DeepEqual(healthyCorpus, currentCorpus) {
		t.Fatalf("INVALID_FIXTURE: current status corpus disagrees with inspection: %v", err)
	}

	const oldRevision = "synthetic-unsupported-status-feature-epoch-canary"
	changed := 0
	switch mode {
	case "current":
	case "old_only", "mixed":
		overrides := append([]sessiongraph.LinkFeedback(nil), currentRows...)
		if mode == "mixed" {
			overrides = overrides[len(overrides)-1:]
		}
		for i := range overrides {
			overrides[i].FeatureRevision = oldRevision
		}
		// Append same-pair judgments through the existing writer. Effective
		// loaded pairs retain existing latest-wins behavior; no row rewrite.
		for begin := 0; begin < len(overrides); begin += 40 {
			end := begin + 40
			if end > len(overrides) {
				end = len(overrides)
			}
			if err := sessiongraph.RecordLinkFeedbackBatch(overrides[begin:end]); err != nil {
				t.Fatalf("INVALID_FIXTURE: synthetic override rejected: %v", err)
			}
		}
		changed = len(overrides)
	default:
		t.Fatalf("INVALID_FIXTURE: unknown synthetic mode %q", mode)
	}
	loaded, err := sessiongraph.LoadLinkFeedback()
	if err != nil || len(loaded) != 120 {
		t.Fatalf("INVALID_FIXTURE: override changed effective pair count: count=%d err=%v", len(loaded), err)
	}
	observedChanged := 0
	for _, row := range loaded {
		if row.FeatureRevision == oldRevision {
			observedChanged++
		} else if row.FeatureRevision != sessiongraph.CurrentLinkFeatureRevision {
			t.Fatal("INVALID_FIXTURE: an unrequested revision entered the private fixture")
		}
	}
	if observedChanged != changed {
		t.Fatalf("INVALID_FIXTURE: override not delivered: got=%d want=%d", observedChanged, changed)
	}
	before := f.inventory(t)
	actualInspection := sessiongraph.InspectTrainingCorpus(loaded)
	got := matrixFeatureEpochStatusJSON(t)
	code, human := execVerb(t, "sessions", "--learning-status")
	if code != 0 {
		t.Fatalf("INVALID_FIXTURE: existing human status failed: code=%d output=%s", code, human)
	}
	f.assertUntouched(t, before)
	afterModel, err := sessiongraph.LoadLinkModel()
	if err != nil || !reflect.DeepEqual(afterModel, model) {
		t.Fatalf("INVALID_FIXTURE: status changed the existing active literal model: %v", err)
	}
	// Existing top-level data is identical; only corpus readiness/reason may
	// change. In particular the model and ordinary capture-capability object
	// are not aliases for candidate-corpus readiness.
	if len(got) != len(healthy) {
		t.Fatal("INVALID_FIXTURE: existing status top-level shape changed")
	}
	for key, expected := range healthy {
		if key == "corpus" {
			continue
		}
		actual, ok := got[key]
		if !ok || !reflect.DeepEqual(matrixFeatureEpochJSONValue(t, actual), matrixFeatureEpochJSONValue(t, expected)) {
			t.Fatalf("INVALID_FIXTURE: unrelated status field changed: %s", key)
		}
	}
	var actualCorpus sessiongraph.TrainingCorpusStatus
	if err := json.Unmarshal(got["corpus"], &actualCorpus); err != nil {
		t.Fatalf("INVALID_FIXTURE: status corpus failed to decode: %v", err)
	}
	want := currentCorpus
	const blocked = "training corpus contains a label with an unsupported feature revision"
	if mode != "current" {
		want.Ready, want.BlockedReason = false, blocked
	}
	var violations []string
	if !reflect.DeepEqual(actualInspection, want) {
		violations = append(violations, "inspector readiness/reason/counts")
	}
	if !reflect.DeepEqual(actualCorpus, want) {
		violations = append(violations, "JSON readiness/reason/counts")
	}
	if mode == "current" {
		if strings.Contains(human, "training blocked:") {
			violations = append(violations, "current human status falsely blocked")
		}
	} else if !strings.Contains(human, "training blocked: "+blocked) {
		violations = append(violations, "human blocked reason")
	}
	if strings.Contains(human, oldRevision) || strings.Contains(string(got["corpus"]), oldRevision) {
		violations = append(violations, "unsupported revision canary leaked")
	}
	// One intended semantic assertion per method; fixture/I/O/model and
	// unrelated-field witnesses all execute first without assertion dilution.
	if len(violations) != 0 {
		t.Errorf("FEATURE_EPOCH_STATUS_ADMISSION_MISSING: mode=%s mismatches=%v", mode, violations)
	}
}
