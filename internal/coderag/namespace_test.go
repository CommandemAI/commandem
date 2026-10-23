package coderag

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
)

func namespaceTestSpace(t *testing.T, model string) memory.EmbeddingSpace {
	t.Helper()
	t.Setenv("COMMANDEM_EMBED_MODEL", model)
	t.Setenv("COMMANDEM_EMBED_URL", "http://synthetic.invalid/v1")
	space, err := memory.CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	return space
}

func namespaceFakeEmbed(calls *int) EmbedFn {
	return func(_ context.Context, text string) ([]float32, error) {
		*calls++
		if strings.Contains(text, "parser") {
			return []float32{0, 1}, nil
		}
		return []float32{1, 0}, nil
	}
}

func assertNamespaceLexical(t *testing.T, result []Result, st Stats, want string) {
	t.Helper()
	if st.Semantic || st.FallbackReason != want || len(result) == 0 || result[0].File != "lock.go" {
		t.Fatalf("lexical result=%+v stats=%+v want_reason=%s", result, st, want)
	}
	for _, r := range result {
		if math.IsNaN(r.Score) || math.IsInf(r.Score, 0) {
			t.Fatalf("nonfinite lexical score: %+v", r)
		}
	}
}

func TestSearchOpaqueCallbackNeverAccessesVectorCache(t *testing.T) {
	dir := namespaceBaselineFixture(t)
	_ = namespaceTestSpace(t, "synthetic-a") // Ambient configuration cannot identify the callback.
	path := cachePath("synthetic")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	before := []byte("private legacy cache must remain untouched")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	result, st, err := Search(context.Background(), "synthetic", dir, "mutex lock", 2, namespaceFakeEmbed(&calls), true)
	if err != nil {
		t.Fatal(err)
	}
	assertNamespaceLexical(t, result, st, "embedding_space_unknown")
	if calls != 0 || st.RebuildNeeded || st.RebuildCommand != "" {
		t.Fatalf("opaque callback acquired identity: calls=%d stats=%+v", calls, st)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("opaque search changed retained cache: %v", err)
	}
}

func TestSearchWithSpaceHealthyCacheAndExplicitReindex(t *testing.T) {
	dir := namespaceBaselineFixture(t)
	space := namespaceTestSpace(t, "synthetic-a")
	calls := 0
	embed := namespaceFakeEmbed(&calls)
	result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
	if err != nil || !st.Semantic || st.FallbackReason != "" || len(result) == 0 || result[0].File != "lock.go" || calls != 3 {
		t.Fatalf("fresh semantic calls=%d result=%+v stats=%+v err=%v", calls, result, st, err)
	}
	before := calls
	_, st, err = SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
	if err != nil || !st.Semantic || calls-before != 1 {
		t.Fatalf("compatible cache calls=%d stats=%+v err=%v", calls-before, st, err)
	}
	before = calls
	_, st, err = SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, true)
	if err != nil || !st.Semantic || calls-before != 3 {
		t.Fatalf("explicit rebuild calls=%d stats=%+v err=%v", calls-before, st, err)
	}
	raw, err := os.ReadFile(cachePath("synthetic"))
	if err != nil {
		t.Fatal(err)
	}
	var cached embeddingCache
	if json.Unmarshal(raw, &cached) != nil || cached.SchemaVersion != codeCacheSchemaVersion || cached.Space.Dimensions != 2 || !cached.Space.SameConfiguration(space) || len(cached.Vectors) != 2 {
		t.Fatal("cache lacks exact versioned space", string(raw))
	}
	info, err := os.Stat(cachePath("synthetic"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("cache not private", err)
	}
}

func TestSearchWithSpaceInvalidQueryVectors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector []float32
	}{
		{"empty", nil}, {"nan", []float32{float32(math.NaN()), 1}},
		{"inf", []float32{float32(math.Inf(1)), 1}}, {"zero", []float32{0, 0}},
		{"wrong_dimension", []float32{1, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			space := namespaceTestSpace(t, "synthetic-a")
			var err error
			space, err = space.WithDimensions(2)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			embed := func(context.Context, string) ([]float32, error) { calls++; return tc.vector, nil }
			result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, true)
			if err != nil {
				t.Fatal(err)
			}
			assertNamespaceLexical(t, result, st, "query_vector_invalid")
			if calls != 1 {
				t.Fatalf("invalid query continued into chunks: %d", calls)
			}
			if _, err := os.Lstat(cachePath("synthetic")); !os.IsNotExist(err) {
				t.Fatalf("invalid query persisted cache: %v", err)
			}
		})
	}
}

func TestSearchWithSpaceInvalidChunkVectorsNeverPersistPrefix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector []float32
	}{
		{"empty", nil}, {"nan", []float32{float32(math.NaN()), 1}},
		{"inf", []float32{float32(math.Inf(-1)), 1}}, {"zero", []float32{0, 0}},
		{"wrong_dimension", []float32{1, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			space := namespaceTestSpace(t, "synthetic-a")
			calls := 0
			embed := func(_ context.Context, text string) ([]float32, error) {
				calls++
				if strings.Contains(text, "parser") {
					return tc.vector, nil
				}
				return []float32{1, 0}, nil
			}
			result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
			if err != nil {
				t.Fatal(err)
			}
			assertNamespaceLexical(t, result, st, "chunk_vector_invalid")
			if calls != 3 {
				t.Fatalf("invalid second chunk was not delivered: %d", calls)
			}
			if _, err := os.Lstat(cachePath("synthetic")); !os.IsNotExist(err) {
				t.Fatalf("partial prefix persisted: %v", err)
			}
		})
	}
}

func TestSearchWithSpaceEmbeddingFailuresAreCategorical(t *testing.T) {
	for _, stage := range []string{"query", "chunk"} {
		t.Run(stage, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			space := namespaceTestSpace(t, "synthetic-a")
			embed := func(_ context.Context, text string) ([]float32, error) {
				if stage == "query" || strings.Contains(text, "parser") {
					return nil, errors.New("PRIVATE-provider-error")
				}
				return []float32{1, 0}, nil
			}
			result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
			if err != nil {
				t.Fatal(err)
			}
			assertNamespaceLexical(t, result, st, stage+"_embedding_failed")
			if strings.Contains(st.FallbackReason, "PRIVATE") {
				t.Fatal("provider error leaked")
			}
		})
	}
}

func TestSearchWithSpaceRetainedCacheRefusalsRequireExplicitRebuild(t *testing.T) {
	for _, kind := range []string{"legacy_same_dim", "legacy_other_dim", "malformed", "unknown_field", "version", "model_same_dim", "endpoint_same_dim", "backend_same_dim", "dimension", "empty_vector", "zero_vector", "wrong_vector_dim", "nan", "inf", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			space := namespaceTestSpace(t, "synthetic-a")
			calls := 0
			embed := namespaceFakeEmbed(&calls)
			if _, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false); err != nil || !st.Semantic {
				t.Fatalf("healthy cache setup failed: %+v %v", st, err)
			}
			path := cachePath("synthetic")
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var cached embeddingCache
			if err := json.Unmarshal(body, &cached); err != nil {
				t.Fatal(err)
			}
			want := "cache_invalid"
			switch kind {
			case "legacy_same_dim", "legacy_other_dim":
				legacy := cached.Vectors
				if kind == "legacy_other_dim" {
					for key := range legacy {
						legacy[key] = []float32{1, 0, 0}
					}
				}
				body, err = json.Marshal(legacy)
				want = "cache_legacy_space_unknown"
			case "malformed":
				body = []byte("{private-canary")
			case "unknown_field":
				body = append([]byte(`{"private-canary":true,`), body[1:]...)
			case "version":
				cached.SchemaVersion++
				body, err = json.Marshal(cached)
			case "model_same_dim":
				other := namespaceTestSpace(t, "synthetic-b")
				cached.Space, err = other.WithDimensions(2)
				body, err = json.Marshal(cached)
				want = "cache_space_mismatch"
			case "endpoint_same_dim":
				t.Setenv("COMMANDEM_EMBED_URL", "http://other-synthetic.invalid/v1")
				other, e := memory.CurrentEmbeddingSpace()
				if e != nil {
					t.Fatal(e)
				}
				cached.Space, err = other.WithDimensions(2)
				body, err = json.Marshal(cached)
				want = "cache_space_mismatch"
			case "backend_same_dim":
				helper := filepath.Join(t.TempDir(), "synthetic-embed-helper")
				if e := os.WriteFile(helper, []byte("synthetic-only-not-executed"), 0700); e != nil {
					t.Fatal(e)
				}
				t.Setenv("COMMANDEM_EMBED_MODEL", "apple")
				t.Setenv("COMMANDEM_EMBED_HELPER", helper)
				other, e := memory.CurrentEmbeddingSpace()
				if e != nil {
					t.Fatal(e)
				}
				cached.Space, err = other.WithDimensions(2)
				body, err = json.Marshal(cached)
				want = "cache_space_mismatch"
			case "dimension":
				cached.Space, err = cached.Space.WithDimensions(3)
				for key := range cached.Vectors {
					cached.Vectors[key] = []float32{1, 0, 0}
				}
				body, err = json.Marshal(cached)
				want = "cache_space_mismatch"
			case "empty_vector", "zero_vector", "wrong_vector_dim":
				for key := range cached.Vectors {
					switch kind {
					case "empty_vector":
						cached.Vectors[key] = nil
					case "zero_vector":
						cached.Vectors[key] = []float32{0, 0}
					default:
						cached.Vectors[key] = []float32{1, 0, 0}
					}
					break
				}
				body, err = json.Marshal(cached)
			case "nan":
				body = []byte(`{"schema_version":2,"vectors":{"synthetic":[NaN,1]}}`)
			case "inf":
				body = []byte(`{"schema_version":2,"vectors":{"synthetic":[1e999,1]}}`)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "oversized" {
				file, e := os.OpenFile(path, os.O_WRONLY, 0)
				if e != nil {
					t.Fatal(e)
				}
				if e = file.Truncate(maxCodeCacheBytes + 1); e != nil {
					t.Fatal(e)
				}
				if e = file.Close(); e != nil {
					t.Fatal(e)
				}
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			calls = 0
			result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
			if err != nil {
				t.Fatal(err)
			}
			assertNamespaceLexical(t, result, st, want)
			if calls != 1 || !st.RebuildNeeded || st.RebuildCommand != "commandem context 'synthetic' 'mutex lock' --reindex" {
				t.Fatalf("refusal provenance: calls=%d stats=%+v", calls, st)
			}
			after, err := os.Stat(path)
			if err != nil || !before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() {
				t.Fatalf("refusal mutated cache: %v", err)
			}
			if kind != "oversized" {
				retained, e := os.ReadFile(path)
				if e != nil || string(retained) != string(body) {
					t.Fatalf("refusal changed retained bytes: %v", e)
				}
			}
			calls = 0
			_, st, err = SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, true)
			if err != nil || !st.Semantic || st.RebuildNeeded || calls != 3 {
				t.Fatalf("explicit recovery calls=%d stats=%+v err=%v", calls, st, err)
			}
			rebuilt, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			// Decode independently: fields omitted by the remote envelope must
			// not retain the previous synthetic Apple helper hash and mode.
			var rebuiltCache embeddingCache
			if json.Unmarshal(rebuilt, &rebuiltCache) != nil || !rebuiltCache.Space.SameConfiguration(space) || rebuiltCache.Space.Dimensions != 2 {
				t.Fatal("rebuild did not retain current space")
			}
		})
	}
}

func TestSearchRebuildCommandQuotesLiteralArguments(t *testing.T) {
	got := quoteArgument("project's $(private)")
	if got != "'project'\\''s $(private)'" {
		t.Fatalf("unsafe literal quoting: %q", got)
	}
}

func TestSearchWithSpaceSharedBackendErrorsRemainCategorical(t *testing.T) {
	for _, tc := range []struct {
		err    error
		reason string
	}{
		{memory.ErrEmbeddingInvalidVector, "query_vector_invalid"},
		{memory.ErrEmbeddingEmptyVector, "query_vector_invalid"},
		{memory.ErrEmbeddingConfigurationChanged, "embedding_configuration_changed"},
		{memory.ErrEmbeddingSpaceUnavailable, "embedding_space_unknown"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			space := namespaceTestSpace(t, "synthetic-a")
			embed := func(context.Context, string) ([]float32, error) { return nil, tc.err }
			result, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 2, embed, space, false)
			if err != nil {
				t.Fatal(err)
			}
			assertNamespaceLexical(t, result, st, tc.reason)
		})
	}
}

func TestSearchWithSpaceReusesDuplicateChunkWithinFreshRun(t *testing.T) {
	dir := namespaceBaselineFixture(t)
	write(t, dir, "duplicate.go", "package fixture\n// mutex lock serializes concurrent work\n")
	gitAdd(t, dir)
	space := namespaceTestSpace(t, "synthetic-a")
	calls := 0
	_, st, err := SearchWithSpace(context.Background(), "synthetic", dir, "mutex lock", 4, namespaceFakeEmbed(&calls), space, false)
	if err != nil || !st.Semantic || calls != 3 {
		t.Fatalf("duplicate chunk re-embedded: calls=%d stats=%+v err=%v", calls, st, err)
	}
}
