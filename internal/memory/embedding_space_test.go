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
)

func embeddingSpaceFixture(t *testing.T) EmbeddingSpace {
	t.Helper()
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-model")
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	space, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	return space
}

func TestEmbeddingSpaceConfigurationAndObservedDimensions(t *testing.T) {
	config := embeddingSpaceFixture(t)
	if config.Dimensions != 0 || config.ModelRevision != "unknown" || config.Backend != "remote" || config.Compatible(config) || !config.SameConfiguration(config) {
		t.Fatal("configuration descriptor claims bound dimensions or attestation")
	}
	a, err := config.WithDimensions(2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := config.WithDimensions(3)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Compatible(a) || a.Compatible(b) || !a.SameConfiguration(b) || a.Compatible(config) {
		t.Fatal("dimension admission confused configuration with vector compatibility")
	}
	for _, n := range []int{-1, 0, MaxEmbeddingDimensions + 1} {
		if _, err := config.WithDimensions(n); !errors.Is(err, ErrEmbeddingInvalidVector) {
			t.Fatal("invalid dimension admitted")
		}
	}
	for _, edit := range []func(*EmbeddingSpace){
		func(s *EmbeddingSpace) { s.SchemaVersion++ }, func(s *EmbeddingSpace) { s.Backend = "unknown" }, func(s *EmbeddingSpace) { s.ModelHash = "raw-model-canary" },
		func(s *EmbeddingSpace) { s.EndpointHash = "raw-endpoint-canary" }, func(s *EmbeddingSpace) { s.HelperHash = embeddingDigest([]byte("unexpected")) }, func(s *EmbeddingSpace) { s.Mode = "unknown" }, func(s *EmbeddingSpace) { s.ModelRevision = "attested" }, func(s *EmbeddingSpace) { s.Dimensions = -1 },
	} {
		changed := a
		edit(&changed)
		if a.Compatible(changed) || changed.SameConfiguration(changed) {
			t.Fatal("malformed space admitted")
		}
	}
}

func TestEmbeddingSpaceEndpointModelAndCredentialBoundaries(t *testing.T) {
	first := embeddingSpaceFixture(t)
	t.Setenv("COMMANDEM_EMBED_URL", "HTTPS://user:PRIVATE_CREDENTIAL@EMBEDDING.INVALID/v1/")
	t.Setenv("COMMANDEM_EMBED_KEY", "PRIVATE_KEY")
	second, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	if !first.SameConfiguration(second) {
		t.Fatal("credentials, case or trailing slash changed service identity")
	}
	t.Setenv("COMMANDEM_EMBED_URL", "https://other.invalid/v1")
	third, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	if first.SameConfiguration(third) {
		t.Fatal("different endpoint reused namespace")
	}
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1?route=other&token=PRIVATE_QUERY")
	query, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	if first.SameConfiguration(query) {
		t.Fatal("endpoint query silently dropped from identity")
	}
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1")
	t.Setenv("COMMANDEM_EMBED_MODEL", "different-model")
	model, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	if first.SameConfiguration(model) {
		t.Fatal("same-dimension model switch reused namespace")
	}
	for _, space := range []EmbeddingSpace{first, second, third, query, model} {
		raw, _ := json.Marshal(space)
		for _, secret := range []string{"PRIVATE", "embedding.invalid", "other.invalid", "fixture-model", "different-model"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("namespace serialized raw configuration or credentials")
			}
		}
	}
	for _, bad := range []string{"", "file:///private-endpoint", "https://[PRIVATE_INVALID"} {
		t.Setenv("COMMANDEM_EMBED_URL", bad)
		if _, err := CurrentEmbeddingSpace(); !errors.Is(err, ErrEmbeddingSpaceUnavailable) || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("invalid endpoint accepted or echoed")
		}
	}
}

func TestEmbeddingVectorAdmission(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector []float32
		dim    int
		want   error
	}{
		{"empty", nil, 0, ErrEmbeddingEmptyVector}, {"nan", []float32{float32(math.NaN())}, 0, ErrEmbeddingInvalidVector},
		{"infinite", []float32{float32(math.Inf(1))}, 0, ErrEmbeddingInvalidVector}, {"zero", []float32{0, 0}, 0, ErrEmbeddingInvalidVector},
		{"wrong_dimension", []float32{1, 0}, 3, ErrEmbeddingInvalidVector}, {"negative_dimension", []float32{1}, -1, ErrEmbeddingInvalidVector},
		{"overflow_dimension", append([]float32{1}, make([]float32, MaxEmbeddingDimensions)...), 0, ErrEmbeddingInvalidVector},
		{"finite_large", []float32{math.MaxFloat32, -math.MaxFloat32}, 2, nil}, {"healthy", []float32{1, -2, 0}, 0, nil},
		{"exact_capacity", append([]float32{1}, make([]float32, MaxEmbeddingDimensions-1)...), MaxEmbeddingDimensions, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateVector(tc.vector, tc.dim); !errors.Is(err, tc.want) {
				t.Fatalf("vector admission = %v", err)
			}
		})
	}
}

func TestEmbeddingBoundCallbacksRefuseObservableDrift(t *testing.T) {
	space := embeddingSpaceFixture(t)
	previous := embedFn
	t.Cleanup(func() { embedFn = previous })
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) { calls++; return []float32{1, 0}, nil }
	vector, bound, err := EmbedWithSpace(context.Background(), "synthetic")
	if err != nil || !reflect.DeepEqual(vector, []float32{1, 0}) || bound.Dimensions != 2 || !space.SameConfiguration(bound) || calls != 1 {
		t.Fatal("healthy embedding was not bound to observed dimension")
	}
	fn := EmbedForSpace(bound)
	if _, err := fn(context.Background(), "synthetic"); err != nil || calls != 2 {
		t.Fatal("bound callback refused unchanged configuration")
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "different-model")
	if _, err := fn(context.Background(), "synthetic"); !errors.Is(err, ErrEmbeddingConfigurationChanged) || calls != 2 {
		t.Fatal("changed configuration reached backend")
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-model")
	embedFn = func(context.Context, string) ([]float32, error) {
		calls++
		t.Setenv("COMMANDEM_EMBED_URL", "https://changed.invalid/v1")
		return []float32{1, 0}, nil
	}
	if _, _, err := EmbedWithSpace(context.Background(), "synthetic"); !errors.Is(err, ErrEmbeddingConfigurationChanged) {
		t.Fatal("mid-call route change was mislabeled")
	}
	t.Setenv("COMMANDEM_EMBED_URL", "https://embedding.invalid/v1")
	embedFn = func(context.Context, string) ([]float32, error) { return []float32{1, 0, 0}, nil }
	if _, err := fn(context.Background(), "synthetic"); !errors.Is(err, ErrEmbeddingInvalidVector) {
		t.Fatal("bound callback admitted wrong dimension")
	}
	embedFn = func(context.Context, string) ([]float32, error) { return nil, errors.New("PRIVATE_BACKEND_ERROR") }
	if _, _, err := EmbedWithSpace(context.Background(), "synthetic"); !errors.Is(err, ErrEmbeddingBackendFailed) || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal("backend error was not categorical")
	}
}

func TestEmbeddingAppleRequestedModeAndHelperBytes(t *testing.T) {
	if !embeddingHelperSupported() {
		t.Skip("descriptor-safe helper identity supported on Darwin/Linux")
	}
	embeddingSpaceFixture(t)
	helper := filepath.Join(t.TempDir(), "helper-not-executed")
	if err := os.WriteFile(helper, []byte("synthetic-helper-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "apple")
	t.Setenv("COMMANDEM_EMBED_HELPER", helper)
	t.Setenv("POLARIS_EMBED_NL", "")
	first, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	if first.Mode != "sentence-preferred-contextual-fallback-v1" || first.ModelRevision != "unknown" || first.Dimensions != 0 {
		t.Fatal("Apple requested pipeline was presented as effective engine or known dimension")
	}
	t.Setenv("POLARIS_EMBED_NL", "sentence")
	explicit, err := CurrentEmbeddingSpace()
	if err != nil || !first.SameConfiguration(explicit) {
		t.Fatal("same requested pipeline changed namespace")
	}
	t.Setenv("POLARIS_EMBED_NL", "contextual")
	contextual, err := CurrentEmbeddingSpace()
	if err != nil || first.SameConfiguration(contextual) {
		t.Fatal("requested Apple mode switch reused namespace")
	}
	if err := os.WriteFile(helper, []byte("synthetic-helper-b"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := CurrentEmbeddingSpace()
	if err != nil || contextual.SameConfiguration(changed) {
		t.Fatal("helper replacement at same path reused namespace")
	}
	alias := filepath.Join(t.TempDir(), "helper-alias")
	if err := os.Symlink(helper, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_EMBED_HELPER", alias)
	if _, err := CurrentEmbeddingSpace(); !errors.Is(err, ErrEmbeddingSpaceUnavailable) {
		t.Fatal("helper leaf symlink followed")
	}
	raw, _ := json.Marshal(changed)
	if strings.Contains(string(raw), helper) || strings.Contains(string(raw), "synthetic-helper") {
		t.Fatal("helper path or bytes serialized")
	}
}
