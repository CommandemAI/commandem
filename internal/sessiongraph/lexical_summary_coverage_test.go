package sessiongraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// This is an additive-observation contract over existing APIs. It does not
// change wordSet, suppression, scoring, feature epochs or learning admission.
type lexicalCoverageWant struct {
	Summaries  int
	Empty      int
	Thin       int
	Meaningful int
	Repeated   int
}

func lexicalCoverageData(summaries []string) []SessionData {
	data := make([]SessionData, len(summaries))
	for i, summary := range summaries {
		data[i] = SessionData{ID: fmt.Sprintf("synthetic-%d", i), Summary: summary, Source: "claude"}
	}
	return data
}

func lexicalCoverageAssert(t *testing.T, graph Graph, want lexicalCoverageWant) {
	t.Helper()
	if graph.Scorer == nil {
		t.Fatal("INVALID_LEXICAL_FIXTURE: explicit scorer provenance missing")
	}
	raw, err := json.Marshal(graph.Scorer)
	if err != nil {
		t.Fatal("INVALID_LEXICAL_FIXTURE: scorer encoding failed")
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil {
		t.Fatal("INVALID_LEXICAL_FIXTURE: scorer JSON invalid")
	}
	observed, exists := root["lexical_summary_coverage"]
	if !exists {
		t.Fatal("LEXICAL_SUMMARY_COVERAGE_MISSING: current pair provenance omits retained summary-token coverage")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(observed, &fields) != nil || len(fields) != 6 {
		t.Fatal("LEXICAL_COVERAGE_SHAPE: expected the six named content-free fields")
	}
	var tokenizer string
	if json.Unmarshal(fields["tokenizer"], &tokenizer) != nil || tokenizer != "ascii-word-set-v1" {
		t.Error("LEXICAL_COVERAGE_TOKENIZER: must name the existing ASCII tokenizer, not claim language support")
	}
	expected := map[string]int{"summaries": want.Summaries, "empty_word_sets": want.Empty, "thin_nonempty_word_sets": want.Thin, "meaningful_word_sets": want.Meaningful, "repeated_meaningful_summaries": want.Repeated}
	for name, value := range expected {
		var got int
		if json.Unmarshal(fields[name], &got) != nil || got != value {
			t.Errorf("LEXICAL_COVERAGE_COUNT: %s = %d, want %d", name, got, value)
		}
	}
	if want.Empty+want.Thin+want.Meaningful != want.Summaries {
		t.Fatal("INVALID_LEXICAL_FIXTURE: literal disjoint bins must sum to total")
	}
}

func lexicalCoverageGraphPreserved(t *testing.T, data []SessionData, makeEmbed func() func(string) ([]float32, error)) Graph {
	t.Helper()
	legacy := Generate("Synthetic", data, nil, makeEmbed())
	observed := GenerateWithOptions("Synthetic", data, nil, makeEmbed(), GenerateOptions{})
	without := observed
	without.Scorer = nil
	if !reflect.DeepEqual(legacy, without) {
		t.Fatal("LEXICAL_DIAGNOSTIC_CHANGED_GRAPH: nodes, edges, reviewpairs or annotations differ from existing entry point")
	}
	return observed
}

func TestLexicalSummaryCoverageJSON(t *testing.T) {
	cases := []struct {
		name      string
		summaries []string
		want      lexicalCoverageWant
	}{
		{"meaningful_ascii", []string{"parser tokenizer lexical", "parser tokenizer ranking", "database socket semaphore"}, lexicalCoverageWant{3, 0, 0, 3, 0}},
		{"distinct_non_latin", []string{"知识图谱检索", "日本語検索改善", "данные поиск индекс"}, lexicalCoverageWant{3, 3, 0, 0, 0}},
		{"distinct_thin_ascii", []string{"alpha", "beta", "gamma"}, lexicalCoverageWant{3, 0, 3, 0, 0}},
		{"true_meaningful_repeat", []string{"cache routing performance", "cache routing performance", "cache routing performance"}, lexicalCoverageWant{3, 0, 0, 3, 3}},
		{"mixed_disjoint_bins", []string{"", "alpha beta", "parser tokenizer lexical", "parser tokenizer ranking"}, lexicalCoverageWant{4, 1, 1, 2, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := lexicalCoverageGraphPreserved(t, lexicalCoverageData(tc.summaries), func() func(string) ([]float32, error) { return nil })
			lexicalCoverageAssert(t, graph, tc.want)
		})
	}
}

func TestLexicalSummaryCoverageIndependentOfEmbeddingBackend(t *testing.T) {
	data := lexicalCoverageData([]string{"parser tokenizer lexical", "parser tokenizer ranking", "database socket semaphore"})
	for _, name := range []string{"literal_vector", "categorical_failure"} {
		t.Run(name, func(t *testing.T) {
			calls := []int{0, 0}
			factoryIndex := 0
			makeEmbed := func() func(string) ([]float32, error) {
				slot := factoryIndex
				factoryIndex++
				return func(string) ([]float32, error) {
					calls[slot]++
					if name == "categorical_failure" {
						return nil, errors.New("synthetic-backend-error-canary")
					}
					return []float32{1, 0}, nil
				}
			}
			graph := lexicalCoverageGraphPreserved(t, data, makeEmbed)
			if !reflect.DeepEqual(calls, []int{3, 3}) || graph.Scorer.EmbeddingCallbackAttempts != 3 {
				t.Fatal("INVALID_LEXICAL_FIXTURE: fake callback did not reach all three summaries")
			}
			lexicalCoverageAssert(t, graph, lexicalCoverageWant{3, 0, 0, 3, 0})
		})
	}
}

func TestLexicalSummaryCoverageLegacySemanticControls(t *testing.T) {
	data := lexicalCoverageData([]string{"parser tokenizer lexical", "parser tokenizer ranking", "database socket semaphore"})
	legacy := Generate("Synthetic", data, nil, nil)
	if legacy.Scorer != nil || len(legacy.Edges) != 1 || legacy.Edges[0].Kind != "similar" || legacy.Edges[0].Parent != "synthetic-0" || legacy.Edges[0].Child != "synthetic-1" {
		t.Fatal("INVALID_LEXICAL_HEALTHY: expected exactly the one meaningful ASCII relation")
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		t.Fatal("INVALID_LEXICAL_HEALTHY: legacy JSON invalid")
	}
	if _, exists := fields["scorer"]; exists {
		t.Error("legacy Generate gained scorer JSON")
	}
	for _, summaries := range [][]string{{"alpha", "beta", "gamma"}, {"cache routing performance", "cache routing performance", "cache routing performance"}} {
		g := Generate("Synthetic", lexicalCoverageData(summaries), nil, nil)
		if len(g.Edges) != 0 {
			t.Fatal("INVALID_LEXICAL_HEALTHY: existing thin/template no-edge control changed")
		}
	}
}

// Endpoint observations are still defined without any scored pair. These
// checks do not add a no-data or singleton return path to production code.
func TestLexicalSummaryCoverageEmptyAndSingletonEndpoints(t *testing.T) {
	cases := []struct {
		name string
		data []SessionData
		want lexicalCoverageWant
	}{
		{"nil_input", nil, lexicalCoverageWant{0, 0, 0, 0, 0}},
		{"singleton_empty", lexicalCoverageData([]string{""}), lexicalCoverageWant{1, 1, 0, 0, 0}},
		{"singleton_meaningful", lexicalCoverageData([]string{"parser tokenizer lexical"}), lexicalCoverageWant{1, 0, 0, 1, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := lexicalCoverageGraphPreserved(t, tc.data, func() func(string) ([]float32, error) { return nil })
			if len(graph.Nodes) != len(tc.data) || len(graph.Edges) != 0 || len(graph.ReviewPairs) != 0 {
				t.Fatal("INVALID_LEXICAL_ENDPOINT: unexpected node/pair shape")
			}
			p := graph.Scorer
			if p == nil || p.EffectiveBackend != "not_scored" || p.AttemptedBackend != "not_attempted" || p.EmbeddingCallbackAttempts != 0 || p.CosinePairs != 0 || p.LexicalPairs != 0 || p.FallbackPairs != 0 || p.SkippedLexicalPairs != 0 {
				t.Fatal("INVALID_LEXICAL_ENDPOINT: no-embedding/no-pair provenance changed")
			}
			lexicalCoverageAssert(t, graph, tc.want)
		})
	}
}
