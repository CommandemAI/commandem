package coderag

import (
	"context"
	"math"
	"path/filepath"
	"testing"
)

// Existing-API instrument: only temporary tracked files, private support state,
// and synthetic callbacks. No configured provider or owner repository is used.
func namespaceBaselineFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	dir := t.TempDir()
	gitInit(t, dir)
	write(t, dir, "lock.go", "package fixture\n// mutex lock serializes concurrent work\n")
	write(t, dir, "parse.go", "package fixture\n// parser builds grammar tokens\n")
	gitAdd(t, dir)
	return dir
}

func TestCodeRAGNamespaceBaselineHealthyLexicalOpposite(t *testing.T) {
	dir := namespaceBaselineFixture(t)
	result, st, err := Search(context.Background(), "synthetic", dir, "mutex lock", 2, nil, false)
	if err != nil || st.Semantic || len(result) == 0 || result[0].File != "lock.go" {
		t.Fatalf("LEXICAL_CONTROL: result=%+v stats=%+v err=%v", result, st, err)
	}
}

func TestCodeRAGNamespaceBaselineOpaqueCacheMustNotCrossCallbacks(t *testing.T) {
	for _, secondDimension := range []int{2, 3} {
		t.Run(string(rune('0'+secondDimension)), func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			first := func(_ context.Context, text string) ([]float32, error) {
				if contains(text, "parser") {
					return []float32{0, 1}, nil
				}
				return []float32{1, 0}, nil
			}
			if _, _, err := Search(context.Background(), "synthetic", dir, "mutex lock", 2, first, false); err != nil {
				t.Fatal(err)
			}
			calls := 0
			second := func(_ context.Context, text string) ([]float32, error) {
				calls++
				v := make([]float32, secondDimension)
				if contains(text, "serializes") {
					v[1] = 1
				} else {
					v[0] = 1
				}
				return v, nil
			}
			result, st, err := Search(context.Background(), "synthetic", dir, "mutex lock", 2, second, false)
			if err != nil {
				t.Fatal(err)
			}
			// An opaque callback permits no cross-call cache identity claim.
			// Safe behavior is lexical fallback or fully fresh semantic work.
			if st.Semantic && (calls != 3 || len(result) == 0 || result[0].File != "parse.go") {
				t.Fatalf("UNBOUND_SPACE_CACHE_REUSED: dim=%d callback_calls=%d semantic=%v result=%+v", secondDimension, calls, st.Semantic, result)
			}
			if !st.Semantic && (len(result) == 0 || result[0].File != "lock.go") {
				t.Fatalf("LEXICAL_FALLBACK_BROKEN: result=%+v", result)
			}
		})
	}
}

func TestCodeRAGNamespaceBaselineInvalidVectorsCannotClaimSemantic(t *testing.T) {
	cases := []struct {
		name         string
		query, chunk []float32
	}{
		{"query_nan", []float32{float32(math.NaN()), 1}, []float32{1, 0}},
		{"query_inf", []float32{float32(math.Inf(1)), 1}, []float32{1, 0}},
		{"query_zero", []float32{0, 0}, []float32{1, 0}},
		{"chunk_empty", []float32{1, 0}, nil},
		{"chunk_nan", []float32{1, 0}, []float32{float32(math.NaN()), 1}},
		{"chunk_inf", []float32{1, 0}, []float32{float32(math.Inf(-1)), 1}},
		{"chunk_zero", []float32{1, 0}, []float32{0, 0}},
		{"dimension_mismatch", []float32{1, 0, 0}, []float32{1, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := namespaceBaselineFixture(t)
			calls := 0
			embed := func(_ context.Context, text string) ([]float32, error) {
				calls++
				if text == "mutex lock" {
					return tc.query, nil
				}
				return tc.chunk, nil
			}
			result, st, err := Search(context.Background(), "synthetic", dir, "mutex lock", 2, embed, true)
			if err != nil {
				t.Fatal(err)
			}
			if st.Semantic {
				t.Fatalf("INVALID_VECTOR_ADMITTED: case=%s calls=%d result=%+v", tc.name, calls, result)
			}
			if len(result) == 0 || result[0].File != "lock.go" {
				t.Fatalf("LEXICAL_FALLBACK_BROKEN: result=%+v", result)
			}
			for _, r := range result {
				if math.IsNaN(r.Score) || math.IsInf(r.Score, 0) {
					t.Fatalf("NONFINITE_RESULT: %+v", r)
				}
			}
		})
	}
}
