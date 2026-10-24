package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestMatrixSimilarityRangeStatusBaselineCurrentHealthy(t *testing.T) {
	matrixSimilarityStatusContract(t, "current", .5)
}
func TestMatrixSimilarityRangeStatusBaselineBelowZero(t *testing.T) {
	matrixSimilarityStatusContract(t, "below_zero", -.001)
}
func TestMatrixSimilarityRangeStatusBaselineAboveOne(t *testing.T) {
	matrixSimilarityStatusContract(t, "above_one", 1.001)
}

func matrixSimilarityStatusContract(t *testing.T, mode string, value float64) {
	t.Helper()
	f := newMatrixLearningReadinessFixture(t)
	f.seedQualifiedCorpus(t)
	f.assertJSON(t, true, false)
	current, err := sessiongraph.LoadLinkFeedback()
	if err != nil || len(current) != 120 {
		t.Fatal("INVALID_FIXTURE: current literal corpus unavailable")
	}
	currentCorpus := sessiongraph.InspectTrainingCorpus(current)
	if !currentCorpus.Ready || currentCorpus.BlockedReason != "" || currentCorpus.Projects != 8 || currentCorpus.Providers != 3 || currentCorpus.CrossProviderLabels != 120 || currentCorpus.Related != 60 || currentCorpus.Unrelated != 60 {
		t.Fatal("INVALID_FIXTURE: otherwise-qualified current corpus not delivered")
	}
	healthy := matrixFeatureEpochStatusJSON(t)
	if _, err := os.Lstat(filepath.Join(f.support, "matrix_link_model.json")); !os.IsNotExist(err) {
		t.Fatal("INVALID_FIXTURE: model must start absent")
	}
	ledgerPath := filepath.Join(f.support, "matrix_feedback.jsonl")
	originalBytes, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal("INVALID_FIXTURE: seeded private corpus bytes unavailable")
	}
	expected := append([]sessiongraph.LinkFeedback(nil), current...)
	if mode != "current" {
		invalid := current[len(current)-1]
		invalid.Features.Similarity = value
		// Observe the existing writer refusal first. Then directly persist one
		// decodable private row to exercise the read-side admission bypass.
		err := sessiongraph.RecordLinkFeedback(invalid)
		if err == nil || err.Error() != "matrix feedback similarity must be between 0 and 1" {
			t.Fatal("INVALID_FIXTURE: invalid finite row was not refused by existing writer")
		}
		unchanged, err := os.ReadFile(ledgerPath)
		if err != nil || !bytes.Equal(unchanged, originalBytes) {
			t.Fatal("INVALID_FIXTURE: refused writer changed private corpus")
		}
		expected[len(expected)-1].Features.Similarity = value
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		for _, row := range expected {
			if err := encoder.Encode(row); err != nil {
				t.Fatal("INVALID_FIXTURE: invalid JSON is not a numeric range baseline")
			}
		}
		if err := os.WriteFile(ledgerPath, encoded.Bytes(), 0600); err != nil {
			t.Fatal("INVALID_FIXTURE: private persisted numeric row not delivered")
		}
	}
	loaded, err := sessiongraph.LoadLinkFeedback()
	if err != nil || len(loaded) != 120 || !reflect.DeepEqual(loaded, expected) {
		t.Fatal("INVALID_FIXTURE: loader did not retain exact decodable numeric mutation")
	}
	changed := 0
	for i := range loaded {
		if loaded[i].Features.Similarity != current[i].Features.Similarity {
			changed++
		}
		observed, want := loaded[i], current[i]
		observed.Features.Similarity, want.Features.Similarity = 0, 0
		if !reflect.DeepEqual(observed, want) {
			t.Fatal("INVALID_FIXTURE: numeric mutation changed nonnumeric provenance/features")
		}
	}
	if (mode == "current" && changed != 0) || (mode != "current" && changed != 1) {
		t.Fatal("INVALID_FIXTURE: numeric-only mutation count differs")
	}
	before := f.inventory(t)
	inspected := sessiongraph.InspectTrainingCorpus(loaded)
	got := matrixFeatureEpochStatusJSON(t)
	code, human := execVerb(t, "sessions", "--learning-status")
	if code != 0 {
		t.Fatal("INVALID_FIXTURE: existing human learning status failed")
	}
	f.assertUntouched(t, before)
	if _, err := os.Lstat(filepath.Join(f.support, "matrix_link_model.json")); !os.IsNotExist(err) {
		t.Fatal("INVALID_FIXTURE: status created a model")
	}
	if len(got) != len(healthy) {
		t.Fatal("INVALID_FIXTURE: status top-level shape changed")
	}
	for key, want := range healthy {
		if key == "corpus" {
			continue
		}
		actual, ok := got[key]
		if !ok || !reflect.DeepEqual(matrixFeatureEpochJSONValue(t, actual), matrixFeatureEpochJSONValue(t, want)) {
			t.Fatalf("INVALID_FIXTURE: unrelated status field changed: %s", key)
		}
	}
	var actual sessiongraph.TrainingCorpusStatus
	if json.Unmarshal(got["corpus"], &actual) != nil {
		t.Fatal("INVALID_FIXTURE: status corpus JSON did not decode")
	}
	want := currentCorpus
	const blocked = "training corpus contains a label with invalid similarity"
	if mode != "current" {
		want.Ready, want.BlockedReason = false, blocked
	}
	var violations []string
	if !reflect.DeepEqual(inspected, want) {
		violations = append(violations, "inspection")
	}
	if !reflect.DeepEqual(actual, want) {
		violations = append(violations, "JSON")
	}
	if mode == "current" {
		if strings.Contains(human, "training blocked:") {
			violations = append(violations, "healthy human false refusal")
		}
	} else if !strings.Contains(human, "training blocked: "+blocked) {
		violations = append(violations, "human refusal")
	}
	if len(violations) > 0 {
		t.Errorf("SIMILARITY_STATUS_ADMISSION_MISSING: mode=%s mismatches=%v", mode, violations)
	}
}
