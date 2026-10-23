package memory

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func embeddingAdmissionBaselineFixture(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-a")
	t.Setenv("COMMANDEM_EMBED_URL", "http://unused.invalid/fixture-a/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	if err := os.Mkdir(filepath.Join(home, "state"), 0700); err != nil {
		t.Fatal(err)
	}
	previous := embedFn
	t.Cleanup(func() { embedFn = previous })
	embedFn = func(context.Context, string) ([]float32, error) { return []float32{1, 0}, nil }
}

func embeddingAdmissionBaselineAdd(t *testing.T, id, text string, tags ...string) Entry {
	t.Helper()
	entry, err := Add(Entry{ID: id, Text: text, Tags: tags, CreatedAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func embeddingAdmissionBaselineIDs(rows []Scored) []string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestMemoryEmbeddingAdmissionBaselineSameDimensionConfigurationSwitch(t *testing.T) {
	for _, changed := range []string{"model", "endpoint"} {
		t.Run(changed, func(t *testing.T) {
			embeddingAdmissionBaselineFixture(t)
			calls := 0
			embedFn = func(_ context.Context, text string) ([]float32, error) {
				calls++
				if text == "needle" && calls == 2 {
					return nil, errors.New("synthetic no-vector lexical row")
				}
				return []float32{1, 0}, nil
			}
			if stored := embeddingAdmissionBaselineAdd(t, "semantic-a", "different topic"); len(stored.Embedding) != 2 {
				t.Fatal("treatment did not retain initial vector")
			}
			embeddingAdmissionBaselineAdd(t, "lexical", "needle")
			rows, _, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
			if err != nil || !reflect.DeepEqual(embeddingAdmissionBaselineIDs(rows), []string{"semantic-a", "lexical"}) {
				t.Fatalf("healthy same-configuration control: %+v %v", rows, err)
			}
			if changed == "model" {
				t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-b")
			} else {
				t.Setenv("COMMANDEM_EMBED_URL", "http://unused.invalid/fixture-b/v1")
			}
			rows, _, err = SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
			if err != nil || !reflect.DeepEqual(embeddingAdmissionBaselineIDs(rows), []string{"lexical"}) {
				t.Fatalf("EMBEDDING_NAMESPACE_MISSING: stale same-dimensional vector survived %s switch: IDs=%v err=%v", changed, embeddingAdmissionBaselineIDs(rows), err)
			}
			if calls != 4 {
				t.Fatalf("actual Add/Search treatment calls=%d want4", calls)
			}
		})
	}
}

func TestMemoryEmbeddingAdmissionBaselineMalformedQueryFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name string
		qv   []float32
	}{
		{"zero", []float32{0, 0}},
		{"nan", []float32{float32(math.NaN()), 0}},
		{"positive_infinity", []float32{float32(math.Inf(1)), 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embeddingAdmissionBaselineFixture(t)
			embeddingAdmissionBaselineAdd(t, "lexical-embedded", "needle")
			calls := 0
			embedFn = func(context.Context, string) ([]float32, error) { calls++; return tc.qv, nil }
			rows, trace, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
			if err != nil || calls != 1 || len(rows) != 1 || rows[0].ID != "lexical-embedded" ||
				math.IsNaN(rows[0].Score) || math.IsInf(rows[0].Score, 0) || trace.EffectiveRanker != "term-overlap" {
				t.Fatalf("INVALID_QUERY_VECTOR_ACCEPTED: query=%s rows=%+v trace=%+v calls=%d err=%v", tc.name, rows, trace, calls, err)
			}
		})
	}
}

func TestMemoryEmbeddingAdmissionBaselineMalformedRowFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  []float32
	}{
		{"zero", []float32{0, 0}},
		{"wrong_dimension", []float32{1, 0, 0}},
		{"nan", []float32{float32(math.NaN()), 0}},
		{"positive_infinity", []float32{float32(math.Inf(1)), 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embeddingAdmissionBaselineFixture(t)
			stored := embeddingAdmissionBaselineAdd(t, "malformed", "needle")
			// Preserve whatever provenance Add retained; only the vector is
			// corrupted. NaN/Inf are in-memory controls because JSON forbids them.
			stored.Embedding = tc.row
			rows, _, err := searchPoolWithTrace("needle", []Entry{stored}, 1)
			if err != nil || len(rows) != 1 || rows[0].ID != "malformed" || math.IsNaN(rows[0].Score) || math.IsInf(rows[0].Score, 0) || math.Abs(rows[0].Score-.16) > 1e-12 {
				t.Fatalf("INVALID_ROW_VECTOR_NO_FALLBACK: row=%s rows=%+v err=%v", tc.name, rows, err)
			}
		})
	}
}

func TestMemoryEmbeddingAdmissionBaselineReindexRefreshesChangedConfiguration(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	embeddingAdmissionBaselineAdd(t, "entry", "needle")
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) { calls++; return []float32{0, 1}, nil }
	if n, err := Reindex(context.Background()); err != nil || n != 0 || calls != 0 {
		t.Fatalf("healthy current-configuration no-op: refreshed=%d calls=%d err=%v", n, calls, err)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-b")
	n, err := Reindex(context.Background())
	rows, readErr := All()
	if err != nil || readErr != nil || n != 1 || calls != 1 || len(rows) != 1 || !reflect.DeepEqual(rows[0].Embedding, []float32{0, 1}) {
		t.Fatalf("REINDEX_NAMESPACE_SKIPPED: refreshed=%d calls=%d rows=%+v err=%v readErr=%v", n, calls, rows, err, readErr)
	}
}

func TestMemoryEmbeddingAdmissionBaselineDefaultOffNeverCallsEmbed(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	embedFn = func(context.Context, string) ([]float32, error) {
		t.Fatal("default-off embedding invoked")
		return nil, nil
	}
	embeddingAdmissionBaselineAdd(t, "entry", "needle")
	rows, trace, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 1)
	if err != nil || len(rows) != 1 || trace.Attempted || trace.EffectiveRanker != "term-overlap" {
		t.Fatalf("default-off lexical control rows=%+v trace=%+v err=%v", rows, trace, err)
	}
}

func TestMemoryEmbeddingAdmissionBaselineGraphRejectsCrossConfigurationCosine(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	a := embeddingAdmissionBaselineAdd(t, "a", "first synthetic topic", "shared")
	a2 := embeddingAdmissionBaselineAdd(t, "a2", "second synthetic topic")
	healthy := BuildGraph([]Entry{a, a2})
	if len(healthy.Edges) != 1 || healthy.Edges[0].Kind != "similar" {
		t.Fatalf("healthy same-configuration cosine graph = %+v", healthy)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-b")
	b := embeddingAdmissionBaselineAdd(t, "b", "third synthetic topic", "shared")
	if len(a.Embedding) != 2 || len(b.Embedding) != 2 {
		t.Fatal("actual Add treatment did not retain same-dimensional vectors")
	}
	graph := BuildGraph([]Entry{a, b})
	if len(graph.Edges) != 1 || graph.Edges[0].Kind != "topic" || graph.Edges[0].Weight != 1 {
		t.Fatalf("GRAPH_NAMESPACE_MISSING: cross-configuration cosine replaced healthy shared-tag fallback: %+v", graph)
	}
}
