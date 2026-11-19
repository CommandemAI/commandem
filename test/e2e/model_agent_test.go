package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `model --agent codex` is the Go-owned model-catalog contract (provider-audit
// finding 7 / phase 395.4): the desktop and any other client read Codex's
// vendor catalog through the CLI instead of a Swift-side once-per-launch file
// read. The harness HOME is hermetic, so the reader's ~/.codex fallback lands
// inside it.
func TestModelAgentCodexListsTheVendorCatalog(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := `{"fetched_at":"2026-09-12T00:00:00Z","models":[
		{"slug":"gpt-6-astra","visibility":"list"},
		{"slug":"gpt-hidden","visibility":"hide"},
		{"slug":"gpt-5.5","visibility":"list"}]}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}

	out, errb, code := c.run("model", "--agent", "codex", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Agent     string   `json:"agent"`
		Models    []string `json:"models"`
		FetchedAt string   `json:"fetched_at"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.Agent != "codex" || len(got.Models) != 2 ||
		got.Models[0] != "gpt-6-astra" || got.Models[1] != "gpt-5.5" {
		t.Fatalf("catalog = %+v, want the 2 visible slugs in order", got)
	}
	if got.FetchedAt != "2026-09-12T00:00:00Z" {
		t.Fatalf("fetched_at = %q, want the vendor stamp passed through", got.FetchedAt)
	}
}

func TestModelAgentMissingCacheIsEmptyJSONNotError(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("model", "--agent", "codex", "--json")
	if code != 0 {
		t.Fatalf("a missing vendor cache is a normal state, got exit %d", code)
	}
	if !strings.Contains(out, `"models": []`) {
		t.Fatalf("want an explicit empty list, got: %s", out)
	}
}

func TestModelAgentUnsupportedProviderTeaches(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	_, errb, code := c.run("model", "--agent", "no-such-agent")
	if code == 0 {
		t.Fatal("unsupported provider must be a clear error, not a silent empty")
	}
	if !strings.Contains(errb, "supports: codex") {
		t.Fatalf("the error should name what IS supported, got: %s", errb)
	}
}
