package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	claudesource "github.com/CommandemAI/commandem/internal/sources/claude"
)

// opE2EPrivateRouteCatalog supplies evidence only to the two explicitly opted-in
// authorizing controls. The parallel tests never mutate the parent's environment
// or inspect its Profile registry. The returned home is passed to the real binary.
func opE2EPrivateRouteCatalog(t *testing.T, c *cli) string {
	t.Helper()
	info, err := os.Stat(c.home)
	if !filepath.IsAbs(c.home) || err != nil || !info.IsDir() {
		t.Fatal("INSTRUMENT_INVALID_OP_E2E_PRIVATE_HOME")
	}
	home := filepath.Join(c.home, "claude-route-home")
	dir := filepath.Join(home, "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	var models []map[string]any
	for _, alias := range []string{"Opus", "Sonnet", "Haiku"} {
		var options []map[string]string
		for _, level := range levels {
			options = append(options, map[string]string{"id": level})
		}
		models = append(models, map[string]any{"short_name": alias, "section": "main", "thinking": map[string]any{"type": "effort", "effort_options": options}})
	}
	raw, err := json.Marshal(map[string]any{"version": 2, "fetchedAt": int64(1791941286198), "catalog": map[string]any{"surface": "cc", "config": map[string]any{"models": models}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture-cc.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := claudesource.ModelsAt(home)
	if err != nil || !reflect.DeepEqual(catalog.Models, []string{"opus", "sonnet", "haiku"}) {
		t.Fatalf("INSTRUMENT_INVALID_OP_E2E_CATALOG: models=%v err=%v", catalog.Models, err)
	}
	for _, alias := range catalog.Models {
		if !reflect.DeepEqual(catalog.Efforts[alias], levels) {
			t.Fatalf("INSTRUMENT_INVALID_OP_E2E_EFFORTS: model=%s", alias)
		}
	}
	return home
}
