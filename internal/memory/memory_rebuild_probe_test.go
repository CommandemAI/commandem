package memory

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func TestMemoryEmbeddingCompatibilitySelectiveRebuildProbesAndSkipsCompatible(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	embeddingAdmissionBaselineAdd(t, "a", "first synthetic lesson")
	embeddingAdmissionBaselineAdd(t, "b", "second synthetic lesson")
	before, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	seen := []string{}
	embedFn = func(_ context.Context, text string) ([]float32, error) {
		seen = append(seen, text)
		return []float32{1, 0}, nil
	}
	n, err := Rebuild(context.Background())
	after, readErr := os.ReadFile(path())
	want := []string{"commandem embedding dimension probe v1"}
	if err != nil || readErr != nil || n != 0 || !reflect.DeepEqual(seen, want) || string(before) != string(after) {
		t.Fatalf("COMPATIBLE_REBUILD_NOT_SELECTIVE: refreshed=%d observed_calls=%q want one fixed synthetic probe/no lesson calls err=%v readErr=%v", n, seen, err, readErr)
	}
}

func TestMemoryEmbeddingCompatibilitySelectiveRebuildEmptyStoreDoesNotProbe(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) { calls++; return []float32{1, 0}, nil }
	if n, err := Rebuild(context.Background()); err != nil || n != 0 || calls != 0 {
		t.Fatalf("empty-store maintenance invoked embedding: refreshed=%d calls=%d err=%v", n, calls, err)
	}
}
