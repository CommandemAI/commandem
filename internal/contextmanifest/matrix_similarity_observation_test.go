package contextmanifest

import (
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func matrixSimilarityRecordedFixture() *MatrixSimilarityObservation {
	return &MatrixSimilarityObservation{
		SchemaVersion: 1, Scope: "graph_build", State: "recorded",
		AlgorithmRevision: MatrixSimilarityObservationAlgorithm,
		ConfiguredBackend: "embedding_cosine", AttemptedBackend: "embedding_cosine", EffectiveBackend: "mixed",
		CosinePairs: 1, LexicalPairs: 2, FallbackPairs: 2,
	}
}

func TestMatrixSimilarityObservationNilPreservesLegacyJSON(t *testing.T) {
	if CopyMatrixSimilarityObservation(nil) != nil || NormalizeMatrixSimilarityObservation(nil) != nil {
		t.Fatal("nil legacy observation was populated")
	}
	type oldContainer struct {
		Legacy      string                       `json:"legacy"`
		Observation *MatrixSimilarityObservation `json:"similarity_observation,omitempty"`
	}
	value := oldContainer{Legacy: "ok"}
	encoded, err := json.Marshal(value)
	if err != nil || string(encoded) != `{"legacy":"ok"}` {
		t.Fatalf("legacy JSON changed: %s %v", encoded, err)
	}
	var decoded oldContainer
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded.Observation != nil {
		t.Fatalf("legacy absence changed: %+v %v", decoded, err)
	}
}

func TestMatrixSimilarityObservationRecordedSourceCases(t *testing.T) {
	for _, tc := range []struct {
		name, configured, attempted, effective string
		cosine, lexical, fallback, skipped     int
	}{
		{"cosine", "embedding_cosine", "embedding_cosine", "embedding_cosine", 3, 0, 0, 0},
		{"mixed", "embedding_cosine", "embedding_cosine", "mixed", 1, 2, 2, 0},
		{"all_embedding_failed", "embedding_cosine", "embedding_cosine", "lexical_weighted_jaccard", 0, 3, 3, 0},
		{"one_node_attempt", "embedding_cosine", "embedding_cosine", "not_scored", 0, 0, 0, 0},
		{"no_nodes_no_attempt", "embedding_cosine", "not_attempted", "not_scored", 0, 0, 0, 0},
		{"only_boilerplate_embedding", "embedding_cosine", "embedding_cosine", "not_scored", 0, 0, 0, 3},
		{"lexical", "lexical_weighted_jaccard", "lexical_weighted_jaccard", "lexical_weighted_jaccard", 0, 3, 0, 0},
		{"only_boilerplate_lexical", "lexical_weighted_jaccard", "not_attempted", "not_scored", 0, 0, 0, 3},
		{"empty_lexical", "lexical_weighted_jaccard", "not_attempted", "not_scored", 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := matrixSimilarityRecordedFixture()
			value.ConfiguredBackend = tc.configured
			value.AttemptedBackend = tc.attempted
			value.EffectiveBackend = tc.effective
			value.CosinePairs = tc.cosine
			value.LexicalPairs = tc.lexical
			value.FallbackPairs = tc.fallback
			value.SkippedLexicalPairs = tc.skipped
			normalized := NormalizeMatrixSimilarityObservation(value)
			if normalized == value || !reflect.DeepEqual(normalized, value) {
				t.Fatalf("real source shape refused or aliased: got%+v want%+v", normalized, value)
			}
			encoded, err := json.Marshal(normalized)
			if err != nil {
				t.Fatal(err)
			}
			var restored MatrixSimilarityObservation
			if err := json.Unmarshal(encoded, &restored); err != nil || !reflect.DeepEqual(restored, *value) {
				t.Fatalf("recorded round trip changed: %+v %v", restored, err)
			}
		})
	}
}

func TestMatrixSimilarityObservationMalformedNewSourceBecomesClosedUnknown(t *testing.T) {
	const canary = "PRIVATE_HELPER_ENDPOINT_MODEL_CANARY"
	mutations := []struct {
		name string
		edit func(*MatrixSimilarityObservation)
	}{
		{"future_schema", func(v *MatrixSimilarityObservation) { v.SchemaVersion = 2 }},
		{"wrong_scope", func(v *MatrixSimilarityObservation) { v.Scope = "candidate" }},
		{"raw_scope", func(v *MatrixSimilarityObservation) { v.Scope = canary }},
		{"raw_state", func(v *MatrixSimilarityObservation) { v.State = canary }},
		{"future_revision", func(v *MatrixSimilarityObservation) { v.AlgorithmRevision = "matrix-future-v9" }},
		{"raw_revision", func(v *MatrixSimilarityObservation) { v.AlgorithmRevision = canary }},
		{"raw_configured", func(v *MatrixSimilarityObservation) { v.ConfiguredBackend = canary }},
		{"raw_attempted", func(v *MatrixSimilarityObservation) { v.AttemptedBackend = canary }},
		{"raw_effective", func(v *MatrixSimilarityObservation) { v.EffectiveBackend = canary }},
		{"negative_cosine", func(v *MatrixSimilarityObservation) { v.CosinePairs = -1 }},
		{"negative_lexical", func(v *MatrixSimilarityObservation) { v.LexicalPairs = -1 }},
		{"negative_fallback", func(v *MatrixSimilarityObservation) { v.FallbackPairs = -1 }},
		{"negative_skipped", func(v *MatrixSimilarityObservation) { v.SkippedLexicalPairs = -1 }},
		{"bad_effective", func(v *MatrixSimilarityObservation) { v.EffectiveBackend = "embedding_cosine" }},
		{"fallback_exceeds_lexical", func(v *MatrixSimilarityObservation) { v.FallbackPairs = 3 }},
		{"fallback_missing_for_embedding_lexical", func(v *MatrixSimilarityObservation) { v.FallbackPairs = 0 }},
		{"not_attempted_despite_pairs", func(v *MatrixSimilarityObservation) { v.AttemptedBackend = "not_attempted" }},
		{"lexical_config_with_cosine", func(v *MatrixSimilarityObservation) { v.ConfiguredBackend = "lexical_weighted_jaccard" }},
		{"embedding_config_lexical_attempt", func(v *MatrixSimilarityObservation) { v.AttemptedBackend = "lexical_weighted_jaccard" }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			value := matrixSimilarityRecordedFixture()
			tc.edit(value)
			before := *value
			got := NormalizeMatrixSimilarityObservation(value)
			want := matrixUnknownSimilarityObservation("invalid_recorded")
			if got == value || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(*value, before) {
				t.Fatalf("malformed new source did not become independent closed unknown: %+v", got)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), canary) || strings.Contains(string(encoded), "matrix-future") {
				t.Fatalf("raw source metadata escaped normalization: %s", encoded)
			}
		})
	}
}

func TestMatrixSimilarityObservationUnknownStatesAreExplicit(t *testing.T) {
	legacy := NewLegacyMatrixSimilarityObservation()
	normalized := NormalizeMatrixSimilarityObservation(legacy)
	if normalized == legacy || !reflect.DeepEqual(legacy, normalized) || normalized.State != "legacy_unknown" {
		t.Fatal("canonical legacy state changed")
	}
	legacy.CosinePairs = 1
	if got := NormalizeMatrixSimilarityObservation(legacy); got.State != "invalid_recorded" || got.CosinePairs != 0 {
		t.Fatalf("contradictory legacy measurement admitted: %+v", got)
	}
	invalid := matrixUnknownSimilarityObservation("invalid_recorded")
	invalid.ConfiguredBackend = "PRIVATE_RAW_CANARY"
	invalid.LexicalPairs = 44
	got := NormalizeMatrixSimilarityObservation(invalid)
	if !reflect.DeepEqual(got, matrixUnknownSimilarityObservation("invalid_recorded")) {
		t.Fatalf("invalid state retained raw/contradictory values: %+v", got)
	}
}

func TestMatrixSimilarityObservationCopyIsVerbatimThroughIntegrityBoundary(t *testing.T) {
	value := matrixSimilarityRecordedFixture()
	copied := CopyMatrixSimilarityObservation(value)
	if copied == value || !reflect.DeepEqual(copied, value) {
		t.Fatal("copy aliased/changed source")
	}
	value.CosinePairs = 99
	if copied.CosinePairs != 1 {
		t.Fatal("source mutation reached copied observation")
	}
	// Arbitrary incoming plan metadata must NOT be normalized before hashing:
	// preserve the tamper even when Normalize would collapse it to unknown.
	tampered := *copied
	tampered.AlgorithmRevision = "future_revision"
	tampered.FallbackPairs = -7
	propagated := CopyMatrixSimilarityObservation(&tampered)
	if !reflect.DeepEqual(propagated, &tampered) {
		t.Fatal("copy canonicalized hashed input")
	}
	originalBytes, err := json.Marshal(copied)
	if err != nil {
		t.Fatal(err)
	}
	tamperedBytes, err := json.Marshal(propagated)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(originalBytes) == sha256.Sum256(tamperedBytes) {
		t.Fatal("tamper vanished before existing integrity guard")
	}
}

func TestMatrixSimilarityObservationKeepsOrdinaryJSONTypeErrors(t *testing.T) {
	// No custom JSON canonicalizer: malformed incoming plan JSON retains the
	// decoder's existing error semantics. Source normalization is a producer step.
	var value MatrixSimilarityObservation
	if err := json.Unmarshal([]byte(`{"cosine_pairs":"not-an-integer"}`), &value); err == nil {
		t.Fatal("ordinary JSON type error was silently converted")
	}
}
