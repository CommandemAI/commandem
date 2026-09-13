package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModelsCache(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if body != "" {
		if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModelsFiltersHideEmptyAndDuplicates(t *testing.T) {
	writeModelsCache(t, `{"fetched_at":"2026-09-12T00:00:00Z","models":[
		{"slug":"gpt-6-astra","visibility":"list"},
		{"slug":"gpt-reserve","visibility":"hide"},
		{"slug":"","visibility":"list"},
		{"slug":"gpt-6-astra","visibility":"list"},
		{"slug":"gpt-5.5","visibility":"list"}]}`)
	cat, err := Models()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gpt-6-astra", "gpt-5.5"}
	if len(cat.Models) != len(want) {
		t.Fatalf("models = %v, want %v", cat.Models, want)
	}
	for i := range want {
		if cat.Models[i] != want[i] {
			t.Fatalf("models = %v, want %v (order-preserving)", cat.Models, want)
		}
	}
	if cat.FetchedAt != "2026-09-12T00:00:00Z" {
		t.Fatalf("fetched_at = %q, want passthrough", cat.FetchedAt)
	}
}

func TestModelsMissingCacheIsEmptyNotError(t *testing.T) {
	writeModelsCache(t, "")
	cat, err := Models()
	if err != nil {
		t.Fatalf("missing cache must be a normal empty state, got %v", err)
	}
	if len(cat.Models) != 0 {
		t.Fatalf("models = %v, want empty", cat.Models)
	}
}

func TestModelsMalformedCacheIsAnError(t *testing.T) {
	writeModelsCache(t, "{not json")
	if _, err := Models(); err == nil {
		t.Fatal("a malformed vendor cache must surface, never read as empty")
	}
}
