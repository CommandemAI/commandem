package memory

import (
	"context"
	"math"
	"reflect"
	"testing"
)

// These controls use the pre-existing Embed/embedFn API. They execute no
// provider or helper, so unchanged source can compile and reveal admission RED.
func TestEmbeddingAdmissionExistingEmbed(t *testing.T) {
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-model-a")
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	previous := embedFn
	t.Cleanup(func() { embedFn = previous })
	for _, tc := range []struct {
		name   string
		vector []float32
	}{
		{"empty", nil},
		{"nan", []float32{1, float32(math.NaN())}},
		{"positive_infinity", []float32{1, float32(math.Inf(1))}},
		{"negative_infinity", []float32{1, float32(math.Inf(-1))}},
		{"zero", []float32{0, 0}},
		{"dimension_capacity", append([]float32{1}, make([]float32, 65536)...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embedFn = func(context.Context, string) ([]float32, error) { return tc.vector, nil }
			if _, err := Embed(context.Background(), "synthetic text"); err == nil {
				t.Fatal("EMBEDDING_VECTOR_ADMISSION_MISSING: invalid vector accepted")
			}
		})
	}
	t.Run("healthy", func(t *testing.T) {
		want := []float32{1, -2, 0}
		embedFn = func(context.Context, string) ([]float32, error) { return want, nil }
		got, err := Embed(context.Background(), "synthetic text")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("healthy synthetic vector refused or changed")
		}
	})
}

func TestEmbeddingAdmissionExistingEmbedConfigurationDrift(t *testing.T) {
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-model-a")
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	previous := embedFn
	t.Cleanup(func() { embedFn = previous })
	embedFn = func(context.Context, string) ([]float32, error) {
		t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-model-b")
		return []float32{1, 0}, nil
	}
	if _, err := Embed(context.Background(), "synthetic text"); err == nil {
		t.Fatal("EMBEDDING_CONFIGURATION_DRIFT_ADMISSION_MISSING: changed route accepted")
	}
}
