package memory

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeSearchTraceEntries(t *testing.T, entries []Entry) {
	t.Helper()
	var body []byte
	for _, entry := range entries {
		entry.CreatedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		// Healthy semantic fixtures declare their synthetic configured space.
		// Legacy unbound vectors are exercised separately as fallback evidence.
		if len(entry.Embedding) > 0 {
			if configured, err := CurrentEmbeddingSpace(); err == nil {
				bound, err := configured.WithDimensions(len(entry.Embedding))
				if err != nil {
					t.Fatal(err)
				}
				entry.EmbeddingSpace = &bound
			}
		}
		line, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		body = append(append(body, line...), '\n')
	}
	if err := os.WriteFile(path(), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSearchScopedWithTraceReportsActualBranch(t *testing.T) {
	cases := []struct {
		name, model, url, backend, ranker, reason string
		vector                                    []float32
		embedErr                                  error
		helper, mutateConfig                      bool
		calls                                     int
		ids                                       []string
		scores                                    []float64
	}{
		{name: "unconfigured", backend: "none", ranker: "term-overlap", ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
		{name: "healthy", model: "fixture", url: "http://unused.invalid/v1", backend: "remote", ranker: "embedding", vector: []float32{1, 0}, calls: 1, ids: []string{"semantic", "keyword"}, scores: []float64{1, .16}},
		{name: "query_failure", model: "fixture", url: "http://unused.invalid/v1", backend: "remote", ranker: "term-overlap", reason: "query_embedding_failed", embedErr: errors.New("PRIVATE_BACKEND_ERROR_CANARY"), calls: 1, ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
		{name: "empty_vector", model: "fixture", url: "http://unused.invalid/v1", backend: "remote", ranker: "term-overlap", reason: "empty_query_embedding", calls: 1, ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
		{name: "remote_unavailable", model: "fixture", backend: "remote", ranker: "term-overlap", reason: "embedding_unavailable", ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
		{name: "apple_unavailable", model: "apple", backend: "apple", ranker: "term-overlap", reason: "embedding_unavailable", ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
		{name: "apple_hybrid", model: "apple", backend: "apple", ranker: "embedding", helper: true, vector: []float32{1, 0}, calls: 1, ids: []string{"semantic", "keyword"}, scores: []float64{1, .16}},
		{name: "config_snapshot", model: "fixture", url: "http://unused.invalid/v1", backend: "remote", ranker: "term-overlap", reason: "embedding_configuration_changed", vector: []float32{1, 0}, mutateConfig: true, calls: 1, ids: []string{"keyword"}, scores: []float64{math.Log(3)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_EMBED_MODEL", tc.model)
			t.Setenv("COMMANDEM_EMBED_URL", tc.url)
			t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
			t.Setenv("POLARIS_EMBED_NL", "")
			t.Setenv("PATH", t.TempDir())
			helper := filepath.Join(t.TempDir(), "fixture-helper")
			t.Setenv("COMMANDEM_EMBED_HELPER", helper)
			if tc.helper {
				// Resolution needs an existing file. The fake Embed below ensures
				// this file is never executed and no native helper runs.
				if err := os.WriteFile(helper, []byte("fixture"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			writeSearchTraceEntries(t, []Entry{
				{ID: "semantic", Text: "different topic", Embedding: []float32{1, 0}},
				{ID: "keyword", Text: "needle"},
			})
			calls := 0
			previous := embedFn
			t.Cleanup(func() { embedFn = previous })
			embedFn = func(_ context.Context, query string) ([]float32, error) {
				calls++
				if query != "needle" {
					t.Fatalf("embedding query = %q", query)
				}
				if tc.mutateConfig {
					t.Setenv("COMMANDEM_EMBED_MODEL", "")
				}
				return tc.vector, tc.embedErr
			}
			got, trace, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			if calls != tc.calls || trace.Attempted != (tc.calls != 0) || trace.ConfiguredBackend != tc.backend || trace.EffectiveRanker != tc.ranker || trace.FallbackReason != tc.reason {
				t.Fatalf("calls=%d trace=%+v; want calls=%d backend=%s ranker=%s reason=%s", calls, trace, tc.calls, tc.backend, tc.ranker, tc.reason)
			}
			if trace.AlgorithmRevision != searchAlgorithmRevision || trace.ModelRevision != "unknown" {
				t.Fatalf("unsupported algorithm/model provenance: %+v", trace)
			}
			if len(got) != len(tc.ids) {
				t.Fatalf("results = %+v, want IDs %v", got, tc.ids)
			}
			for i, item := range got {
				if item.ID != tc.ids[i] || math.Abs(item.Score-tc.scores[i]) > 1e-12 {
					t.Fatalf("result[%d] = %s/%g, want %s/%g", i, item.ID, item.Score, tc.ids[i], tc.scores[i])
				}
			}
			encoded, err := json.Marshal(trace)
			if err != nil || strings.Contains(string(encoded), "PRIVATE_BACKEND_ERROR_CANARY") || strings.Contains(string(encoded), tc.url) && tc.url != "" {
				t.Fatalf("trace retained backend details: %s, err=%v", encoded, err)
			}
			// The old API keeps the same results and one Embed invocation per
			// search. Restore requested configuration after the mutation control.
			t.Setenv("COMMANDEM_EMBED_MODEL", tc.model)
			legacy, err := SearchScoped("needle", "", ScopeFleet, nil, 0)
			if err != nil || !reflect.DeepEqual(legacy, got) || calls != 2*tc.calls {
				t.Fatalf("legacy parity: results=%+v err=%v calls=%d", legacy, err, calls)
			}
		})
	}
}

func TestSearchScopedWithTracePreservesScopeBoostAndLimit(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	writeSearchTraceEntries(t, []Entry{
		{ID: "beta", Project: "beta", Text: "needle beta"},
		{ID: "alpha", Project: "alpha", Text: "needle alpha"},
		{ID: "general", Text: "needle general"},
		{ID: "gamma", Project: "gamma", Text: "needle gamma"},
	})
	cases := []struct {
		name, caller string
		scope        Scope
		limit        int
		ids          []string
	}{
		{"fleet_exclusions", "alpha", ScopeFleet, 0, []string{"alpha", "general", "gamma"}},
		{"own_opt_out_kept", "alpha", ScopeProject, 0, []string{"alpha"}},
		{"general", "alpha", ScopeProjectGeneral, 0, []string{"alpha", "general"}},
		{"boost_before_limit", "alpha", ScopeFleet, 1, []string{"alpha"}},
		{"no_caller_no_exclusion", "", ScopeFleet, 0, []string{"beta", "alpha", "general", "gamma"}},
		{"unknown_scope", "alpha", Scope("unknown"), 0, []string{"alpha", "general", "gamma"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, trace, err := SearchScopedWithTrace("needle", tc.caller, tc.scope, map[string]bool{"alpha": true, "beta": true}, tc.limit)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, item := range got {
				ids = append(ids, item.ID)
				want := math.Log(2)
				if item.Project == tc.caller && tc.caller != "" {
					want += .75
				}
				if math.Abs(item.Score-want) > 1e-12 {
					t.Fatalf("score=%g want=%g for %s", item.Score, want, item.ID)
				}
			}
			if !reflect.DeepEqual(ids, tc.ids) || trace.Attempted || trace.EffectiveRanker != "term-overlap" {
				t.Fatalf("IDs=%v trace=%+v, want IDs=%v", ids, trace, tc.ids)
			}
		})
	}
}

func TestSearchScopedWithTraceEmptyResultsAndReadFailure(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture")
	t.Setenv("COMMANDEM_EMBED_URL", "http://unused.invalid/v1")
	previous := embedFn
	t.Cleanup(func() { embedFn = previous })
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) {
		calls++
		return []float32{1, 0}, nil
	}
	// An empty pool still invokes embedding, preserving existing call behavior.
	got, trace, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
	if err != nil || got != nil || calls != 1 || !trace.Attempted || trace.EffectiveRanker != "embedding" {
		t.Fatalf("empty semantic result=%+v trace=%+v calls=%d err=%v", got, trace, calls, err)
	}
	// A keyword-only row still uses the hybrid algorithm after query success.
	writeSearchTraceEntries(t, []Entry{{ID: "keyword", Text: "needle"}})
	got, trace, err = SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
	if err != nil || len(got) != 1 || got[0].Score != .16 || trace.EffectiveRanker != "embedding" || calls != 2 {
		t.Fatalf("keyword-only semantic result=%+v trace=%+v calls=%d err=%v", got, trace, calls, err)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	got, trace, err = SearchScopedWithTrace("the", "", ScopeFleet, nil, 0)
	if err != nil || got != nil || trace.Attempted || trace.EffectiveRanker != "term-overlap" || calls != 2 {
		t.Fatalf("empty lexical result=%+v trace=%+v calls=%d err=%v", got, trace, calls, err)
	}
	if err := os.Remove(path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path(), 0o700); err != nil {
		t.Fatal(err)
	}
	got, trace, err = SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
	if err == nil || got != nil || trace.Attempted || trace.EffectiveRanker != "none" || calls != 2 {
		t.Fatalf("read failure result=%+v trace=%+v calls=%d err=%v", got, trace, calls, err)
	}
}
