package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// SDK Preview shape goldens. Each pins the KEY SHAPE (top-level keys, plus the
// per-item keys for projects) of one preview-stable --json verb, taken against
// a private HOME with one registered project. It does not pin values. Update a
// golden only with a release note: scripts parse these keys.
func sdkKeys(t *testing.T, raw string, path ...string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	for _, p := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			if len(x) == 0 {
				t.Fatalf("empty list at %s", p)
			}
			v = x[0]
		}
	}
	if l, ok := v.([]any); ok && len(l) > 0 {
		v = l[0]
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object at %v", path)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, "\n") + "\n"
}

func TestSDKPreviewJSONShapeGoldens(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("demo")
	cases := []struct {
		golden string
		args   []string
		path   []string
	}{
		{"status.keys", []string{"status", "--json"}, nil},
		{"status_summary.keys", []string{"status", "--json"}, []string{"summary"}},
		{"projects.keys", []string{"projects", "--json"}, nil},
		{"projects_item.keys", []string{"projects", "--json"}, []string{"projects"}},
		{"queue.keys", []string{"queue", "--json"}, nil},
	}
	for _, tc := range cases {
		out, stderr, code := c.run(tc.args...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", tc.args, code, stderr)
		}
		got := sdkKeys(t, out, tc.path...)
		want, err := os.ReadFile(filepath.Join("testdata", "sdk_preview", tc.golden))
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s drifted.\ngot:\n%s\nwant:\n%s", tc.golden, got, want)
		}
	}
}
