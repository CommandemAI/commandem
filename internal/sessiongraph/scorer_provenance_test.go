package sessiongraph

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

// Candidate-API controls. These tests require GenerateWithOptions and are not
// claimed as baseline REDs against an earlier API that cannot compile them.
func scorerProvenanceFixture() []SessionData {
	return []SessionData{
		{ID: "a", Summary: "cobalt nebula orbit"},
		{ID: "b", Summary: "tundra quartz glacier"},
		{ID: "c", Summary: "saffron violin tapestry"},
	}
}

func requireScorerProvenance(t *testing.T, g Graph) *ScorerProvenance {
	t.Helper()
	if g.Scorer == nil {
		t.Fatal("explicit GenerateWithOptions must report the actual scorer")
	}
	if g.Scorer.Revision != SimilarityScorerRevision || g.Scorer.Revision == "" {
		t.Fatalf("scorer revision = %q", g.Scorer.Revision)
	}
	return g.Scorer
}

func scorerProvenanceHasPair(g Graph, a, b string) bool {
	for _, edge := range g.Edges {
		if edge.Kind == "similar" &&
			(edge.Parent == a && edge.Child == b || edge.Parent == b && edge.Child == a) {
			return true
		}
	}
	return false
}

func TestScorerProvenanceMixedBuildCountsItemsAndPairsBeforeThreshold(t *testing.T) {
	data := scorerProvenanceFixture()
	descriptor := BackendDescriptor{Backend: "synthetic", Model: "fixture-model", Revision: "fixture-rev1"}
	calls := map[string]int{}
	g := GenerateWithOptions("P", data, nil, func(summary string) ([]float32, error) {
		calls[summary]++
		if summary == data[2].Summary {
			return nil, errors.New("synthetic unavailable item")
		}
		return []float32{1, 0}, nil
	}, GenerateOptions{EmbeddingBackend: descriptor})
	p := requireScorerProvenance(t, g)
	for _, item := range data {
		if calls[item.Summary] != 1 {
			t.Fatalf("callback delivery for %q = %d, want exactly once", item.ID, calls[item.Summary])
		}
	}
	if p.ConfiguredBackend != "embedding_cosine" || p.AttemptedBackend != "embedding_cosine" || p.EffectiveBackend != "mixed" {
		t.Fatalf("configured/attempted/effective = %q/%q/%q", p.ConfiguredBackend, p.AttemptedBackend, p.EffectiveBackend)
	}
	if p.EmbeddingBackend != descriptor || p.EmbeddingCallbackAttempts != 3 || p.UsableEmbeddings != 2 ||
		p.CosinePairs != 1 || p.LexicalPairs != 2 || p.FallbackPairs != 2 || p.SkippedLexicalPairs != 0 {
		t.Fatalf("mixed build provenance = %+v", p)
	}
	if !reflect.DeepEqual(p.ItemFailureCauses, map[string]int{"embedding_error": 1}) ||
		!reflect.DeepEqual(p.PairFallbackCauses, map[string]int{"unusable_embedding": 2}) {
		t.Fatalf("closed failure counts = %v / %v", p.ItemFailureCauses, p.PairFallbackCauses)
	}
	if !scorerProvenanceHasPair(g, "a", "b") || len(g.Edges) != 1 {
		t.Fatalf("healthy semantic edge and unrelated lexical opposites = %+v", g.Edges)
	}
	// Both lexical pairs were actually scored at zero, not omitted from
	// provenance merely because neither survived the edge threshold.
	if p.CosinePairs+p.LexicalPairs != 3 {
		t.Fatalf("all three unordered pairs must be accounted for: %+v", p)
	}
}

func TestScorerProvenanceDimensionMismatchIsPairLocalNotAnItemFailure(t *testing.T) {
	data := scorerProvenanceFixture()
	g := GenerateWithOptions("P", data, nil, func(summary string) ([]float32, error) {
		if summary == data[2].Summary {
			return []float32{1, 0, 0}, nil
		}
		return []float32{1, 0}, nil
	}, GenerateOptions{})
	p := requireScorerProvenance(t, g)
	if p.EmbeddingCallbackAttempts != 3 || p.UsableEmbeddings != 3 || p.CosinePairs != 1 ||
		p.LexicalPairs != 2 || p.FallbackPairs != 2 || p.EffectiveBackend != "mixed" {
		t.Fatalf("dimension-mismatch pair accounting = %+v", p)
	}
	if len(p.ItemFailureCauses) != 0 ||
		!reflect.DeepEqual(p.PairFallbackCauses, map[string]int{"dimension_mismatch": 2}) {
		t.Fatalf("a finite positive vector must not become a global item failure: %+v", p)
	}
	if !scorerProvenanceHasPair(g, "a", "b") || len(g.Edges) != 1 {
		t.Fatalf("mismatched c poisoned equal-dimensional a/b: %+v", g.Edges)
	}
}

func TestScorerProvenanceMalformedItemUsesClosedCausesAndFiniteJSON(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector []float32
		cause  string
	}{
		{"nil", nil, "empty_vector"},
		{"empty", []float32{}, "empty_vector"},
		{"zero", []float32{0, 0}, "zero_norm"},
		{"nan", []float32{float32(math.NaN()), 1}, "nonfinite_vector"},
		{"positive_infinity", []float32{float32(math.Inf(1)), 1}, "nonfinite_vector"},
		{"negative_infinity", []float32{float32(math.Inf(-1)), 1}, "nonfinite_vector"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := scorerProvenanceFixture()
			g := GenerateWithOptions("P", data, nil, func(summary string) ([]float32, error) {
				if summary == data[2].Summary {
					return tc.vector, nil
				}
				return []float32{1, 0}, nil
			}, GenerateOptions{})
			p := requireScorerProvenance(t, g)
			if p.EmbeddingCallbackAttempts != 3 || p.UsableEmbeddings != 2 || p.CosinePairs != 1 ||
				p.LexicalPairs != 2 || p.FallbackPairs != 2 || p.EffectiveBackend != "mixed" ||
				!reflect.DeepEqual(p.ItemFailureCauses, map[string]int{tc.cause: 1}) ||
				!reflect.DeepEqual(p.PairFallbackCauses, map[string]int{"unusable_embedding": 2}) {
				t.Fatalf("malformed item accounting = %+v", p)
			}
			if _, err := json.Marshal(g); err != nil {
				t.Fatalf("invalid callback vector escaped into graph JSON: %v", err)
			}
			if !scorerProvenanceHasPair(g, "a", "b") || len(g.Edges) != 1 {
				t.Fatalf("malformed c poisoned healthy a/b: %+v", g.Edges)
			}
		})
	}
}

func TestScorerProvenanceHealthyOrthogonalPairNeverInheritsAnotherItemsFallback(t *testing.T) {
	data := []SessionData{
		{ID: "a", Summary: "websocket retry jitter handler alpha"},
		{ID: "b", Summary: "websocket retry jitter handler beta"},
		{ID: "c", Summary: "saffron violin tapestry"},
	}
	lexical := Generate("P", data, nil, nil)
	if !scorerProvenanceHasPair(lexical, "a", "b") {
		t.Fatal("INVALID lexical opposite: fixture must exceed the existing lexical threshold")
	}
	g := GenerateWithOptions("P", data, nil, func(summary string) ([]float32, error) {
		switch summary {
		case data[0].Summary:
			return []float32{1, 0}, nil
		case data[1].Summary:
			return []float32{0, 1}, nil
		default:
			return nil, errors.New("synthetic c failure")
		}
	}, GenerateOptions{})
	p := requireScorerProvenance(t, g)
	if scorerProvenanceHasPair(g, "a", "b") {
		t.Fatalf("unrelated c changed healthy a/b from cosine to lexical: %+v", g.Edges)
	}
	if p.CosinePairs != 1 || p.LexicalPairs != 2 || p.FallbackPairs != 2 || p.EffectiveBackend != "mixed" {
		t.Fatalf("below-threshold cosine pair was not reported as actually scored: %+v", p)
	}
}

func TestScorerProvenanceUnconfiguredLexicalBuildIsNotAFallback(t *testing.T) {
	g := GenerateWithOptions("P", scorerProvenanceFixture(), nil, nil, GenerateOptions{})
	p := requireScorerProvenance(t, g)
	if p.ConfiguredBackend != "lexical_weighted_jaccard" || p.AttemptedBackend != "lexical_weighted_jaccard" ||
		p.EffectiveBackend != "lexical_weighted_jaccard" || p.EmbeddingCallbackAttempts != 0 ||
		p.UsableEmbeddings != 0 || p.CosinePairs != 0 || p.LexicalPairs != 3 || p.FallbackPairs != 0 ||
		p.SkippedLexicalPairs != 0 || len(p.ItemFailureCauses) != 0 || len(p.PairFallbackCauses) != 0 {
		t.Fatalf("ordinary lexical scoring must not invent a failed embedding attempt: %+v", p)
	}
}

func TestScorerProvenanceBoilerplateSkipsAreNotScoredLexicalPairs(t *testing.T) {
	data := []SessionData{
		{ID: "a", Summary: "cobalt nebula orbit"},
		{ID: "b", Summary: "cobalt nebula orbit"},
		{ID: "c", Summary: "cobalt nebula orbit"},
	}
	for _, configured := range []bool{false, true} {
		var embed func(string) ([]float32, error)
		if configured {
			embed = func(string) ([]float32, error) { return nil, errors.New("synthetic unavailable") }
		}
		g := GenerateWithOptions("P", data, nil, embed, GenerateOptions{})
		p := requireScorerProvenance(t, g)
		if p.LexicalPairs != 0 || p.CosinePairs != 0 || p.FallbackPairs != 0 ||
			p.SkippedLexicalPairs != 3 || p.EffectiveBackend != "not_scored" || len(p.PairFallbackCauses) != 0 {
			t.Fatalf("skipped pairs must not claim either scoring algorithm ran: %+v", p)
		}
		if configured {
			if p.AttemptedBackend != "embedding_cosine" || p.EmbeddingCallbackAttempts != 3 ||
				!reflect.DeepEqual(p.ItemFailureCauses, map[string]int{"embedding_error": 3}) {
				t.Fatalf("configured boilerplate item attempts = %+v", p)
			}
		} else if p.AttemptedBackend != "not_attempted" || p.EmbeddingCallbackAttempts != 0 {
			t.Fatalf("unconfigured skipped build invented an attempt: %+v", p)
		}
	}
}

func TestScorerProvenanceEmptyAndSingleInputDoNotInventScoredPairs(t *testing.T) {
	for _, data := range [][]SessionData{nil, {{ID: "a", Summary: "cobalt nebula orbit"}}} {
		for _, configured := range []bool{false, true} {
			calls := 0
			var embed func(string) ([]float32, error)
			if configured {
				embed = func(string) ([]float32, error) { calls++; return []float32{1, 0}, nil }
			}
			g := GenerateWithOptions("P", data, nil, embed, GenerateOptions{})
			p := requireScorerProvenance(t, g)
			if p.EffectiveBackend != "not_scored" || p.CosinePairs != 0 || p.LexicalPairs != 0 ||
				p.FallbackPairs != 0 || p.SkippedLexicalPairs != 0 {
				t.Fatalf("zero possible pairs must remain not scored: %+v", p)
			}
			wantCalls, wantConfigured, wantAttempted := 0, "lexical_weighted_jaccard", "not_attempted"
			if configured {
				wantCalls, wantConfigured = len(data), "embedding_cosine"
				if len(data) > 0 {
					wantAttempted = "embedding_cosine"
				}
			}
			if calls != wantCalls || p.EmbeddingCallbackAttempts != wantCalls || p.UsableEmbeddings != wantCalls ||
				p.ConfiguredBackend != wantConfigured || p.AttemptedBackend != wantAttempted {
				t.Fatalf("configured=%v inputs=%d delivery/provenance=%d/%+v", configured, len(data), calls, p)
			}
		}
	}
}

func TestScorerProvenanceBackendDescriptorIsExplicitAndUnknownByDefault(t *testing.T) {
	for _, descriptor := range []BackendDescriptor{
		{},
		{Backend: "synthetic", Model: "fixture-model", Revision: "fixture-rev1"},
		{Backend: "synthetic"},
	} {
		g := GenerateWithOptions("P", scorerProvenanceFixture()[:1], nil,
			func(string) ([]float32, error) { return []float32{1, 0}, nil },
			GenerateOptions{EmbeddingBackend: descriptor})
		p := requireScorerProvenance(t, g)
		want := descriptor
		if want.Backend == "" {
			want.Backend = "unknown"
		}
		if want.Model == "" {
			want.Model = "unknown"
		}
		if want.Revision == "" {
			want.Revision = "unknown"
		}
		if p.EmbeddingBackend != want {
			t.Fatalf("provided descriptor %+v reported as %+v, want %+v", descriptor, p.EmbeddingBackend, want)
		}
	}
}

func TestScorerProvenanceErrorCanaryNeverAppearsInJSON(t *testing.T) {
	const canary = "SYNTHETIC_EMBED_FAILURE_DETAIL_47"
	g := GenerateWithOptions("P", scorerProvenanceFixture(), nil,
		func(string) ([]float32, error) { return nil, errors.New(canary) }, GenerateOptions{})
	p := requireScorerProvenance(t, g)
	if p.EffectiveBackend != "lexical_weighted_jaccard" || p.FallbackPairs != 3 ||
		!reflect.DeepEqual(p.ItemFailureCauses, map[string]int{"embedding_error": 3}) ||
		!reflect.DeepEqual(p.PairFallbackCauses, map[string]int{"unusable_embedding": 3}) {
		t.Fatalf("all-failed build must disclose lexical fallback with closed causes: %+v", p)
	}
	encoded, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), canary) {
		t.Fatalf("raw callback error escaped into graph metadata: %s", encoded)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatal(err)
	}
	var scorerWire map[string]json.RawMessage
	if err := json.Unmarshal(envelope["scorer"], &scorerWire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"revision", "configured_backend", "attempted_backend", "effective_backend",
		"embedding_backend", "item_failure_causes", "pair_fallback_causes"} {
		if len(scorerWire[key]) == 0 {
			t.Fatalf("required scorer wire field %q missing: %s", key, encoded)
		}
	}
	for key, want := range map[string]int{"embedding_callback_attempts": 3, "usable_embeddings": 0,
		"cosine_pairs": 0, "lexical_pairs": 3, "fallback_pairs": 3, "skipped_lexical_pairs": 0} {
		var got int
		if err := json.Unmarshal(scorerWire[key], &got); err != nil || got != want {
			t.Fatalf("wire count %q = %s, want %d (%v)", key, scorerWire[key], want, err)
		}
	}
	var wire struct {
		Scorer struct {
			Revision           string            `json:"revision"`
			EffectiveBackend   string            `json:"effective_backend"`
			EmbeddingBackend   BackendDescriptor `json:"embedding_backend"`
			ItemFailureCauses  map[string]int    `json:"item_failure_causes"`
			PairFallbackCauses map[string]int    `json:"pair_fallback_causes"`
		} `json:"scorer"`
	}
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Scorer.Revision != SimilarityScorerRevision || wire.Scorer.EffectiveBackend != p.EffectiveBackend ||
		wire.Scorer.EmbeddingBackend != p.EmbeddingBackend ||
		!reflect.DeepEqual(wire.Scorer.ItemFailureCauses, p.ItemFailureCauses) ||
		!reflect.DeepEqual(wire.Scorer.PairFallbackCauses, p.PairFallbackCauses) {
		t.Fatalf("serialized scorer contract lost actual evidence: %s", encoded)
	}
}

func TestScorerProvenanceLegacyLexicalJSONStaysByteCompatible(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []SessionData
		want string
	}{
		{"empty", nil, `{"nodes":null,"edges":null}`},
		{"single", []SessionData{{ID: "a", Summary: "cobalt nebula orbit"}},
			`{"nodes":[{"id":"a","project":"P","root":true,"degree":0,"community":0}],"edges":null}`},
		{"disjoint", []SessionData{{ID: "a", Summary: "cobalt nebula orbit"}, {ID: "b", Summary: "tundra quartz glacier"}},
			`{"nodes":[{"id":"a","project":"P","root":true,"degree":0,"community":0},{"id":"b","project":"P","root":true,"degree":0,"community":1}],"edges":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			legacy := Generate("P", tc.data, nil, nil)
			if legacy.Scorer != nil {
				t.Fatal("legacy Generate must not add a scorer wire field")
			}
			encoded, err := json.Marshal(legacy)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tc.want {
				t.Fatalf("legacy lexical JSON changed:\n got %s\nwant %s", encoded, tc.want)
			}
			candidate := GenerateWithOptions("P", tc.data, nil, nil, GenerateOptions{})
			requireScorerProvenance(t, candidate)
			candidate.Scorer = nil
			withoutMetadata, err := json.Marshal(candidate)
			if err != nil || string(withoutMetadata) != string(encoded) {
				t.Fatalf("optional provenance changed healthy lexical graph bytes: %s (%v)", withoutMetadata, err)
			}
		})
	}
}

func TestScorerProvenanceHealthyEmbeddingMatchesLegacyGraphWithoutNewEdgeFields(t *testing.T) {
	data := scorerProvenanceFixture()
	embed := func(summary string) ([]float32, error) {
		if summary == data[2].Summary {
			return []float32{0, 1}, nil
		}
		return []float32{1, 0}, nil
	}
	legacy := Generate("P", data, nil, embed)
	g := GenerateWithOptions("P", data, nil, embed, GenerateOptions{})
	p := requireScorerProvenance(t, g)
	if p.EffectiveBackend != "embedding_cosine" || p.CosinePairs != 3 || p.LexicalPairs != 0 || p.FallbackPairs != 0 {
		t.Fatalf("all three healthy cosine pairs must be reported before threshold: %+v", p)
	}
	for _, edge := range g.Edges {
		if edge.ScoreSource != "" || edge.BaselineWeight != 0 {
			t.Fatalf("build provenance must not occupy learned-model edge fields: %+v", edge)
		}
	}
	g.Scorer = nil
	want, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(g)
	if err != nil || string(got) != string(want) {
		t.Fatalf("healthy embedding graph changed beyond explicit provenance:\n got %s\nwant %s\nerror %v", got, want, err)
	}
}

func TestScorerProvenanceIsSeparateFromLaterLearnedModelScoring(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	data := scorerProvenanceFixture()
	g := GenerateWithOptions("P", data[:2], nil,
		func(string) ([]float32, error) { return []float32{1, 0}, nil }, GenerateOptions{})
	before, err := json.Marshal(requireScorerProvenance(t, g))
	if err != nil {
		t.Fatal(err)
	}
	m := LinkModel{SchemaVersion: 2, FeatureRevision: CurrentLinkFeatureRevision,
		Version: "fixture-provenance-v1", Active: true, Weights: []float64{-1, 3, 0, 0, 0, 0, 0}}
	if err := SaveLinkModel(m); err != nil {
		t.Fatal(err)
	}
	ApplyActiveModel(&g)
	if len(g.Edges) != 1 || g.Edges[0].ScoreSource != "learned:fixture-provenance-v1" ||
		g.Edges[0].BaselineWeight != 1 || g.Edges[0].Weight == 1 {
		t.Fatalf("existing learned-model edge semantics changed: %+v", g.Edges)
	}
	after, err := json.Marshal(g.Scorer)
	if err != nil || string(after) != string(before) {
		t.Fatalf("learned-model reranking rewrote actual baseline scorer provenance: before %s after %s error %v", before, after, err)
	}
}
