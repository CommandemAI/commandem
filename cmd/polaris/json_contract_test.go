package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestJSONVerbsEmptyStateEmitObject guards the --json contract on the
// empty-state path: with --json, a consumer must get a JSON object on stdout,
// never human "polaris:" help text. Regression: monitor + links printed two
// `polaris:` lines to stdout (not stderr) when no project had a check / links
// command configured, so `monitor --json | jq` choked on non-JSON.
//
// HOME is seeded to an empty temp dir, so the registry is empty and both
// verbs take the "nothing configured" branch.
func TestJSONVerbsEmptyStateEmitObject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for _, verb := range []string{"monitor", "links"} {
		code, out := execVerb(t, verb, "--json")
		if code != 0 {
			t.Errorf("%s --json (empty state) exit = %d, want 0", verb, code)
		}
		trimmed := strings.TrimSpace(out)
		if !strings.HasPrefix(trimmed, "{") {
			t.Errorf("%s --json must emit a JSON object on stdout, got: %.80q", verb, trimmed)
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			t.Errorf("%s --json stdout is not valid JSON: %v (got %.80q)", verb, err, trimmed)
		}
	}
}
