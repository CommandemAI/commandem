package sessiongraph

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"
)

// These summaries share no meaningful words. Their semantic a/b edge can
// therefore only come from the supplied fake embedding callback, not a
// keyword fallback that accidentally resembles the expected result.
func embeddingFailureFixture() []SessionData {
	return []SessionData{
		{ID: "semantic-a", Title: "Cobalt", Summary: "cobalt nebula orbit"},
		{ID: "semantic-b", Title: "Tundra", Summary: "tundra quartz glacier"},
		{ID: "unrelated-c", Title: "Saffron", Summary: "saffron violin tapestry"},
	}
}

func embeddingFailureAssertSemanticPair(t *testing.T, graph Graph) {
	t.Helper()
	var pairs []string
	for _, edge := range graph.Edges {
		if edge.Kind != "similar" {
			continue
		}
		if math.IsNaN(edge.Weight) || math.IsInf(edge.Weight, 0) {
			t.Errorf("NONFINITE_SIMILARITY: emitted edge has no finite weight: %+v", edge)
		}
		if edge.Parent == "semantic-a" && edge.Child == "semantic-b" ||
			edge.Parent == "semantic-b" && edge.Child == "semantic-a" {
			if edge.Weight != 1 {
				t.Errorf("HEALTHY_PAIR_WEIGHT: got %v, want identical-vector cosine 1", edge.Weight)
			}
			pairs = append(pairs, "a/b")
		} else {
			t.Errorf("UNRELATED_PAIR: invalid or orthogonal c must not form a semantic edge: %+v", edge)
		}
	}
	if !reflect.DeepEqual(pairs, []string{"a/b"}) {
		t.Errorf("HEALTHY_SEMANTIC_PAIR: got %v, want exactly a/b despite unrelated c", pairs)
	}
	if _, err := json.Marshal(graph); err != nil {
		t.Errorf("SERIALIZABLE_GRAPH: malformed callback output escaped into graph JSON: %v", err)
	}
}

func TestGenerateEmbeddingAllSuccessRetainsSemanticPairWithoutLexicalOverlap(t *testing.T) {
	data := embeddingFailureFixture()
	for _, edge := range Generate("synthetic", data, nil, nil).Edges {
		if edge.Kind == "similar" {
			t.Fatalf("INVALID lexical control: disjoint summaries unexpectedly form %+v", edge)
		}
	}
	var calls []string
	graph := Generate("synthetic", data, nil, func(summary string) ([]float32, error) {
		calls = append(calls, summary)
		if summary == data[2].Summary {
			return []float32{0, 1}, nil
		}
		return []float32{1, 0}, nil
	})
	if !reflect.DeepEqual(calls, []string{data[0].Summary, data[1].Summary, data[2].Summary}) {
		t.Errorf("DELIVERY: callback summaries = %v, want every exact supplied summary", calls)
	}
	embeddingFailureAssertSemanticPair(t, graph)
}

func TestGenerateEmbeddingOneItemErrorPreservesHealthyPairRegardlessOfPosition(t *testing.T) {
	for _, placement := range []struct {
		name  string
		order []int
	}{
		{"first", []int{2, 0, 1}},
		{"middle", []int{0, 2, 1}},
		{"last", []int{0, 1, 2}},
	} {
		t.Run(placement.name, func(t *testing.T) {
			fixture := embeddingFailureFixture()
			var data []SessionData
			for _, index := range placement.order {
				data = append(data, fixture[index])
			}
			calls := map[string]int{}
			graph := Generate("synthetic", data, nil, func(summary string) ([]float32, error) {
				calls[summary]++
				if summary == fixture[2].Summary {
					return nil, errors.New("synthetic unrelated item embedding unavailable")
				}
				return []float32{1, 0}, nil
			})
			for _, item := range fixture {
				if calls[item.Summary] != 1 {
					t.Errorf("DELIVERY: callback for %q executed %d times, want once", item.ID, calls[item.Summary])
				}
			}
			embeddingFailureAssertSemanticPair(t, graph)
		})
	}
}

func TestGenerateEmbeddingMalformedItemNeverPoisonsHealthyPairOrJSON(t *testing.T) {
	for _, malformed := range []struct {
		name   string
		vector []float32
	}{
		{"nil", nil},
		{"empty", []float32{}},
		{"zero_norm", []float32{0, 0}},
		{"nan", []float32{float32(math.NaN()), 1}},
		{"positive_infinity", []float32{float32(math.Inf(1)), 1}},
		{"negative_infinity", []float32{float32(math.Inf(-1)), 1}},
		{"dimension_short", []float32{1}},
		{"dimension_long", []float32{1, 0, 0}},
	} {
		t.Run(malformed.name, func(t *testing.T) {
			data := embeddingFailureFixture()
			calls := map[string]int{}
			graph := Generate("synthetic", data, nil, func(summary string) ([]float32, error) {
				calls[summary]++
				if summary == data[2].Summary {
					return append([]float32(nil), malformed.vector...), nil
				}
				return []float32{1, 0}, nil
			})
			for _, item := range data {
				if calls[item.Summary] != 1 {
					t.Errorf("DELIVERY: callback for %q executed %d times, want once", item.ID, calls[item.Summary])
				}
			}
			embeddingFailureAssertSemanticPair(t, graph)
		})
	}
}

func TestGenerateEmbeddingExtremeFiniteValuesStayUsable(t *testing.T) {
	data := embeddingFailureFixture()
	graph := Generate("synthetic", data, nil, func(summary string) ([]float32, error) {
		if summary == data[2].Summary {
			return []float32{0, math.MaxFloat32}, nil
		}
		return []float32{math.MaxFloat32, 0}, nil
	})
	embeddingFailureAssertSemanticPair(t, graph)
}
