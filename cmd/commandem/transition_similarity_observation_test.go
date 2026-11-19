package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func transitionSimilarityAdapterData() []sessiongraph.SessionData {
	return []sessiongraph.SessionData{
		{ID: "synthetic-a", Source: "claude", Summary: "parser boundary selection"},
		{ID: "synthetic-b", Source: "codex", Summary: "parser boundary scheduler"},
		{ID: "synthetic-c", Source: "gemini", Summary: "ocean vessel harbor"},
	}
}

func transitionSimilarityAdapterGraph(mode string) sessiongraph.Graph {
	var embed func(string) ([]float32, error)
	if mode != "unconfigured_lexical" {
		embed = func(text string) ([]float32, error) {
			if mode == "all_lexical" || (mode == "mixed" && text == "ocean vessel harbor") {
				return nil, errors.New("SYNTHETIC_BACKEND_FAILURE")
			}
			return []float32{1, 0}, nil
		}
	}
	return sessiongraph.GenerateWithOptions("SyntheticObservation", transitionSimilarityAdapterData(), nil, embed, sessiongraph.GenerateOptions{})
}

func TestTransitionSimilarityObservationAlgorithmMatchesSource(t *testing.T) {
	if contextmanifest.MatrixSimilarityObservationAlgorithm != sessiongraph.SimilarityScorerRevision {
		t.Fatal("shared observation algorithm literal requires explicit review for this source algorithm")
	}
}

func TestTransitionSimilarityObservationActualGraphCases(t *testing.T) {
	for _, tc := range []struct {
		name, effective           string
		cosine, lexical, fallback int
	}{
		{"all_cosine", "embedding_cosine", 3, 0, 0},
		{"mixed", "mixed", 1, 2, 2},
		{"all_lexical", "lexical_weighted_jaccard", 0, 3, 3},
		{"unconfigured_lexical", "lexical_weighted_jaccard", 0, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := transitionSimilarityAdapterGraph(tc.name)
			if graph.Scorer == nil || graph.Scorer.CosinePairs != tc.cosine || graph.Scorer.LexicalPairs != tc.lexical || graph.Scorer.FallbackPairs != tc.fallback || graph.Scorer.EffectiveBackend != tc.effective {
				t.Fatalf("INVALID_FIXTURE: actual generator did not deliver the preregistered scorer: %+v", graph.Scorer)
			}
			before, err := json.Marshal(graph)
			if err != nil {
				t.Fatal(err)
			}
			got := transitionSimilarityObservation(graph)
			want := &contextmanifest.MatrixSimilarityObservation{SchemaVersion: 1, Scope: "graph_build", State: "recorded", AlgorithmRevision: sessiongraph.SimilarityScorerRevision, ConfiguredBackend: graph.Scorer.ConfiguredBackend, AttemptedBackend: graph.Scorer.AttemptedBackend, EffectiveBackend: tc.effective, CosinePairs: tc.cosine, LexicalPairs: tc.lexical, FallbackPairs: tc.fallback, SkippedLexicalPairs: graph.Scorer.SkippedLexicalPairs}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("actual base observation changed: got%+v want%+v", got, want)
			}
			after, err := json.Marshal(graph)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("observation mutated scores, candidates, provenance or graph: %v", err)
			}
			original := *got
			graph.Scorer.CosinePairs = 99
			if !reflect.DeepEqual(*got, original) {
				t.Fatal("source mutation reached copied observation")
			}
		})
	}
}

func TestTransitionSimilarityObservationLegacyIsExplicitUnknown(t *testing.T) {
	graph := sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "legacy-node", Project: "SyntheticObservation"}}}
	got := transitionSimilarityObservation(graph)
	want := contextmanifest.NewLegacyMatrixSimilarityObservation()
	if got == nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("nil source scorer did not remain explicitly legacy unknown: %+v", got)
	}
	got.State = "caller-mutated"
	if again := transitionSimilarityObservation(graph); !reflect.DeepEqual(again, want) {
		t.Fatal("legacy factory/copy aliased an earlier observation")
	}
	if graph.Scorer != nil {
		t.Fatal("adapter invented graph scorer provenance")
	}
}

func TestTransitionSimilarityObservationMalformedSourceIsAdvisoryUnknown(t *testing.T) {
	const raw = "PRIVATE_MODEL_ENDPOINT_HELPER_CANARY"
	for _, tc := range []struct {
		name string
		edit func(*sessiongraph.ScorerProvenance)
	}{
		{"future_revision", func(s *sessiongraph.ScorerProvenance) { s.Revision = "matrix-similarity-future" }},
		{"negative_cosine", func(s *sessiongraph.ScorerProvenance) { s.CosinePairs = -1 }},
		{"negative_lexical", func(s *sessiongraph.ScorerProvenance) { s.LexicalPairs = -1 }},
		{"negative_fallback", func(s *sessiongraph.ScorerProvenance) { s.FallbackPairs = -1 }},
		{"negative_skipped", func(s *sessiongraph.ScorerProvenance) { s.SkippedLexicalPairs = -1 }},
		{"raw_revision", func(s *sessiongraph.ScorerProvenance) { s.Revision = raw }},
		{"raw_configured", func(s *sessiongraph.ScorerProvenance) { s.ConfiguredBackend = raw }},
		{"raw_attempted", func(s *sessiongraph.ScorerProvenance) { s.AttemptedBackend = raw }},
		{"raw_effective", func(s *sessiongraph.ScorerProvenance) { s.EffectiveBackend = raw }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graph := transitionSimilarityAdapterGraph("all_cosine")
			tc.edit(graph.Scorer)
			before, err := json.Marshal(graph)
			if err != nil {
				t.Fatal(err)
			}
			got := transitionSimilarityObservation(graph)
			if got == nil || got.State != "invalid_recorded" || got.Scope != "graph_build" || got.SchemaVersion != 1 || got.AlgorithmRevision != "unknown" || got.ConfiguredBackend != "unknown" || got.AttemptedBackend != "unknown" || got.EffectiveBackend != "unknown" || got.CosinePairs != 0 || got.LexicalPairs != 0 || got.FallbackPairs != 0 || got.SkippedLexicalPairs != 0 {
				t.Fatalf("malformed new source did not become closed unknown metadata: %+v", got)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), raw) || strings.Contains(string(encoded), "future") {
				t.Fatalf("raw source string leaked through adapter: %s", encoded)
			}
			after, err := json.Marshal(graph)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("advisory normalization changed graph/ranking: %v", err)
			}
		})
	}
}

func TestTransitionSimilarityObservationDoesNotExportDescriptorOrFailureMaps(t *testing.T) {
	const raw = "PRIVATE_BACKEND_DESCRIPTOR_CANARY"
	graph := transitionSimilarityAdapterGraph("mixed")
	graph.Scorer.EmbeddingBackend = sessiongraph.BackendDescriptor{Backend: raw, Model: raw, Revision: raw}
	graph.Scorer.ItemFailureCauses = map[string]int{raw: 1}
	graph.Scorer.PairFallbackCauses = map[string]int{raw: 2}
	got := transitionSimilarityObservation(graph)
	if got.State != "recorded" || got.EffectiveBackend != "mixed" {
		t.Fatalf("irrelevant raw descriptor/maps altered closed selected base counts: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), raw) {
		t.Fatalf("descriptor/failure map raw value escaped: %s", encoded)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &shape); err != nil {
		t.Fatal(err)
	}
	if len(shape) != 11 {
		t.Fatalf("unexpected observation shape: %s", encoded)
	}
	for _, key := range []string{"embedding_backend", "item_failure_causes", "pair_fallback_causes", "model", "revision", "embedding_callback_attempts", "usable_embeddings"} {
		if _, ok := shape[key]; ok {
			t.Fatalf("noncontract/raw field %q escaped", key)
		}
	}
}

func TestTransitionSimilarityObservationSeparatesLearnedOverlayFromBase(t *testing.T) {
	graph := transitionSimilarityAdapterGraph("all_cosine")
	before := transitionSimilarityObservation(graph)
	if len(graph.Edges) != 3 {
		t.Fatalf("INVALID_FIXTURE: allcosine graph must retain3edges, got%d", len(graph.Edges))
	}
	for i := range graph.Edges {
		graph.Edges[i].BaselineWeight = graph.Edges[i].Weight
		graph.Edges[i].Weight = .17
		graph.Edges[i].ScoreSource = "learned:synthetic-version"
	}
	after := transitionSimilarityObservation(graph)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("learned edge overlay replaced base graph observation: before%+v after%+v", before, after)
	}
}
