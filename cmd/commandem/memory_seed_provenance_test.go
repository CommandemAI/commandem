package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// The opposite winners prove that a configured backend actually changed the
// search path. An endpoint error or empty vector must retain lexical ranking
// and must identify that ranking truthfully in the delivered seed trace.
func TestMemorySeedTraceReportsEffectiveRanker(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		vector     []float32
		wantID     string
		wantRanker string
		wantReason string
	}{
		{"healthy", http.StatusOK, []float32{1, 0}, "semantic", "embedding", ""},
		{"query_failure", http.StatusServiceUnavailable, nil, "lexical", "term-overlap", "query_embedding_failed"},
		// embedRemote rejects empty HTTP vectors, so this is an embedding
		// error; the core fake-function test covers nil-error empty returns.
		{"empty_vector", http.StatusOK, []float32{}, "lexical", "term-overlap", "query_embedding_failed"},
		{"healthy_no_results", http.StatusOK, []float32{-1, 0}, "", "embedding", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			home, state := filepath.Join(root, "home"), filepath.Join(root, "state", "commandem")
			for key, value := range map[string]string{
				"HOME": home, "USERPROFILE": home, "CFFIXED_USER_HOME": home,
				"COMMANDEM_HOME": state, "COMMANDEM_SUPPORT_DIR": state, "POLARIS_HOME": "",
				"COMMANDEM_EMBED_MODEL": "", "COMMANDEM_EMBED_URL": "",
				"COMMANDEM_LOCAL_LLM_URL": "", "COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": "",
			} {
				t.Setenv(key, value)
			}
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(state, 0o700); err != nil {
				t.Fatal(err)
			}
			if got := support.Dir(); got != state {
				t.Fatalf("support escaped fixture: %q", got)
			}
			if got := registry.Dir(); got != filepath.Join(state, "projects") {
				t.Fatalf("registry escaped fixture: %q", got)
			}
			var mu sync.Mutex
			var inputs []string
			var requestErrors []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Model string `json:"model"`
					Input string `json:"input"`
				}
				err := json.NewDecoder(r.Body).Decode(&request)
				mu.Lock()
				inputs = append(inputs, request.Input)
				if err != nil || r.Method != http.MethodPost || r.URL.Path != "/embeddings" || request.Model != "fixture-embedding" || r.Header.Get("Authorization") != "" {
					requestErrors = append(requestErrors, "unexpected fake embedding request")
				}
				mu.Unlock()
				w.WriteHeader(tc.status)
				if tc.status != http.StatusOK {
					_, _ = w.Write([]byte("synthetic-backend-error-detail"))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"embedding": tc.vector}}})
			}))
			defer server.Close()
			t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-embedding")
			t.Setenv("COMMANDEM_EMBED_URL", server.URL)
			// These are explicit provenance-bearing fixtures, not caller vectors
			// silently bound by Add. No extra fake HTTP call is hidden here.
			space, err := memory.CurrentEmbeddingSpace()
			if err != nil {
				t.Fatal(err)
			}
			space, err = space.WithDimensions(2)
			if err != nil {
				t.Fatal(err)
			}
			created := time.Now().UTC()
			var storedRows []byte
			for _, e := range []memory.Entry{
				{ID: "semantic", Project: "fixture", Text: "coordinate concurrent workers", Embedding: []float32{1, 0}, EmbeddingSpace: &space, CreatedAt: created},
				{ID: "lexical", Project: "fixture", Text: "retry mutex", Embedding: []float32{0, 1}, EmbeddingSpace: &space, CreatedAt: created},
			} {
				raw, err := json.Marshal(e)
				if err != nil {
					t.Fatal(err)
				}
				storedRows = append(storedRows, raw...)
				storedRows = append(storedRows, '\n')
			}
			if err := os.WriteFile(filepath.Join(state, "memory.jsonl"), storedRows, 0600); err != nil {
				t.Fatal(err)
			}

			trace := buildMemorySeedTrace("fixture", "retry mutex", 1, 2)
			mu.Lock()
			gotInputs := append([]string(nil), inputs...)
			gotErrors := append([]string(nil), requestErrors...)
			mu.Unlock()
			if len(gotErrors) != 0 || !reflect.DeepEqual(gotInputs, []string{"retry mutex"}) {
				t.Fatalf("treatment not delivered: inputs=%v request_errors=%v", gotInputs, gotErrors)
			}
			if tc.wantID == "" {
				if trace.Text != "" || len(trace.Delivered) != 0 || len(trace.Candidates) != 0 {
					t.Fatalf("empty ranking fabricated seed results: %+v", trace)
				}
			} else if len(trace.Delivered) != 1 || trace.Delivered[0].ID != tc.wantID {
				t.Fatalf("ranking control failed: delivered=%+v want=%s", trace.Delivered, tc.wantID)
			}
			if trace.Ranker != tc.wantRanker {
				t.Errorf("configured embeddings delivered %s ranking, but trace ranker=%q", tc.wantRanker, trace.Ranker)
			}
			wantTrace := &memory.SearchTrace{
				ConfiguredBackend: "remote", Attempted: true, EffectiveRanker: tc.wantRanker,
				FallbackReason: tc.wantReason, AlgorithmRevision: "memory-scoped-ranking-v2", ModelRevision: "unknown",
			}
			if !reflect.DeepEqual(trace.Trace, wantTrace) {
				t.Fatalf("search provenance=%+v want=%+v", trace.Trace, wantTrace)
			}
			manifest := contextmanifest.New("memory-provenance", "", 1, "fixture", "", "", "fixture", "", 0)
			appendSeedContext(&manifest, turnContextCapture{Memory: trace, FirstTask: "retry mutex", Project: "fixture"}, roleRow{})
			if tc.wantID == "" {
				if len(manifest.Entries) != 0 {
					t.Fatalf("empty seed fabricated context entries: %+v", manifest.Entries)
				}
				return
			}
			path, err := contextmanifest.Write(manifest)
			if err != nil {
				t.Fatal(err)
			}
			stored, _, err := contextmanifest.Read("memory-provenance", 1)
			if err != nil {
				t.Fatal(err)
			}
			wantStored := &contextmanifest.RankingTrace{
				ConfiguredBackend: "remote", Attempted: true, EffectiveRanker: tc.wantRanker,
				FallbackReason: tc.wantReason, AlgorithmRevision: "memory-scoped-ranking-v2", ModelRevision: "unknown",
			}
			searchResults := 0
			for _, entry := range stored.Entries {
				if entry.Kind != "search_result" {
					continue
				}
				searchResults++
				if entry.Retrieval == nil || entry.Retrieval.Ranker != tc.wantRanker || !reflect.DeepEqual(entry.Retrieval.RankingTrace, wantStored) {
					t.Fatalf("persisted retrieval lost effective provenance: %+v", entry.Retrieval)
				}
			}
			if searchResults != len(trace.Candidates) {
				t.Fatalf("persisted search results=%d want=%d", searchResults, len(trace.Candidates))
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{server.URL, "fixture-embedding", "synthetic-backend-error-detail"} {
				if strings.Contains(string(raw), private) {
					t.Fatal("manifest contains configuration or raw backend details")
				}
			}
		})
	}
}

func TestMemorySeedTraceRetainsStoreFailure(t *testing.T) {
	root := t.TempDir()
	home, state := filepath.Join(root, "home"), filepath.Join(root, "state", "commandem")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "CFFIXED_USER_HOME": home,
		"COMMANDEM_HOME": state, "COMMANDEM_SUPPORT_DIR": state, "POLARIS_HOME": "",
		"COMMANDEM_EMBED_MODEL": "fixture-embedding", "COMMANDEM_LOCAL_LLM_URL": "",
		"COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": "",
	} {
		t.Setenv(key, value)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	// A directory where the store file belongs forces a genuine read error,
	// independent of root privileges or platform file-permission semantics.
	if err := os.MkdirAll(filepath.Join(state, "memory.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Active(); err == nil {
		t.Fatal("store-error control did not fail")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("COMMANDEM_EMBED_URL", server.URL)
	trace := buildMemorySeedTrace("fixture", "retry mutex", 1, 2)
	want := &memory.SearchTrace{
		ConfiguredBackend: "remote", EffectiveRanker: "none",
		AlgorithmRevision: "memory-scoped-ranking-v2", ModelRevision: "unknown",
	}
	if calls.Load() != 0 || trace.Ranker != "none" || !reflect.DeepEqual(trace.Trace, want) {
		t.Fatalf("store failure lost pre-ranking provenance: calls=%d capture=%+v trace=%+v", calls.Load(), trace, trace.Trace)
	}
	if trace.Text != "" || len(trace.Delivered) != 0 || len(trace.Candidates) != 0 {
		t.Fatalf("store failure fabricated seed results: %+v", trace)
	}
	manifest := contextmanifest.Manifest{}
	appendSeedContext(&manifest, turnContextCapture{Memory: trace}, roleRow{})
	if len(manifest.Entries) != 0 {
		t.Fatalf("store failure fabricated context entries: %+v", manifest.Entries)
	}
}

func TestContextCaptureLegacyMemorySeedOmitsRankingTrace(t *testing.T) {
	result := memory.Scored{Entry: memory.Entry{ID: "fixture", Text: "fixture lesson"}, Score: .5}
	manifest := contextmanifest.Manifest{}
	appendSeedContext(&manifest, turnContextCapture{Memory: memorySeedCapture{
		Text: "fixture seed", Ranker: "term-overlap", Delivered: []memory.Scored{result}, Candidates: []memory.Scored{result},
	}}, roleRow{})
	var retrieval *contextmanifest.Retrieval
	for _, entry := range manifest.Entries {
		if entry.Kind == "search_result" {
			retrieval = entry.Retrieval
		}
	}
	if retrieval == nil || retrieval.Ranker != "term-overlap" || retrieval.RankingTrace != nil {
		t.Fatalf("legacy capture provenance changed: %+v", retrieval)
	}
	raw, err := json.Marshal(retrieval)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "ranking_trace") {
		t.Fatalf("legacy trace was fabricated: %s", raw)
	}
}
