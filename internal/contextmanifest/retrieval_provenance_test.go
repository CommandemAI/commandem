package contextmanifest

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRetrievalRankingTraceJSONCompatibility(t *testing.T) {
	var legacy Retrieval
	if err := json.Unmarshal([]byte(`{"ranker":"term-overlap","score":0.5,"rank":1,"candidates":2}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Ranker != "term-overlap" || legacy.RankingTrace != nil {
		t.Fatalf("legacy provenance was reinterpreted: %+v", legacy)
	}
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &shape); err != nil {
		t.Fatal(err)
	}
	if _, exists := shape["ranking_trace"]; exists {
		t.Fatalf("legacy optional trace was serialized: %s", encoded)
	}
	if string(shape["ranker"]) != `"term-overlap"` {
		t.Fatalf("legacy ranker changed: %s", encoded)
	}
	want := Retrieval{Ranker: "term-overlap", RankingTrace: &RankingTrace{
		ConfiguredBackend: "apple", Attempted: false, EffectiveRanker: "term-overlap",
		FallbackReason: "embedding_unavailable", AlgorithmRevision: "memory-scoped-ranking-v1", ModelRevision: "unknown",
	}}
	encoded, err = json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var actual Retrieval
	if err := json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatalf("trace roundtrip=%+v want=%+v", actual, want)
	}
	if err := json.Unmarshal(encoded, &shape); err != nil {
		t.Fatal(err)
	}
	var traceShape map[string]json.RawMessage
	if err := json.Unmarshal(shape["ranking_trace"], &traceShape); err != nil {
		t.Fatal(err)
	}
	if string(traceShape["attempted"]) != "false" {
		t.Fatalf("explicit no-attempt became unknown: %s", encoded)
	}
}
