package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestJSONVerbsEmptyStateEmitObject guards the --json contract on the
// empty-state path: with --json, a consumer must get a JSON object on stdout,
// never human "commandem:" help text. Regression: monitor + links printed two
// `commandem:` lines to stdout (not stderr) when no project had a check / links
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

// TestNewJSONVerbsEmitEmptyArray guards the v2 conductor --json verbs (recall,
// queue --receipts) on the empty-state path: their array field must be [] not
// null, so array consumers (jq '.results[]', JS, an MCP agent) don't choke.
// Regression: a nil Go slice marshals to null (audit M5).
func TestNewJSONVerbsEmitEmptyArray(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cases := []struct {
		name string
		args []string
		key  string
	}{
		{"recall", []string{"recall", "nonexistent-xyzzy", "--json"}, "results"},
		{"recall --recent", []string{"recall", "--recent", "--json"}, "lessons"},
		{"queue --receipts", []string{"queue", "--receipts", "--json"}, "receipts"},
	}
	for _, c := range cases {
		code, out := execVerb(t, c.args...)
		if code != 0 {
			t.Errorf("%s exit = %d, want 0", c.name, code)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &obj); err != nil {
			t.Errorf("%s: not valid JSON: %v (got %.80q)", c.name, err, out)
			continue
		}
		v, ok := obj[c.key]
		if !ok {
			t.Errorf("%s: missing key %q", c.name, c.key)
			continue
		}
		if v == nil {
			t.Errorf("%s: %q is null on empty state; must be [] (audit M5)", c.name, c.key)
			continue
		}
		if _, isArr := v.([]any); !isArr {
			t.Errorf("%s: %q must be a JSON array, got %T", c.name, c.key, v)
		}
	}
}
