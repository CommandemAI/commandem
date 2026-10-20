package recipe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const dependencyFacetBody = "Keep {{project}} literal.\n---\nBody marker remains.\n"

var dependencyFacetServers = []string{"playwright", "quoted\\server\"name", "local-fixture"}
var dependencyFacetGlobs = []string{"**/*.go", "docs/*.md", "literal[[]name"}

func dependencyFacetWire(t *testing.T, value any) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func requireDependencyFacetArrays(t *testing.T, value any, servers, globs []string) {
	t.Helper()
	fields := dependencyFacetWire(t, value)
	for _, tc := range []struct {
		key  string
		want []string
	}{{"mcp_servers", servers}, {"globs", globs}} {
		var got []string
		if err := json.Unmarshal(fields[tc.key], &got); err != nil {
			t.Errorf("facet %s missing or invalid: %v", tc.key, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("facet %s = %q, want ordered %q", tc.key, got, tc.want)
		}
	}
}

func dependencyFacetInput(t *testing.T, format string) string {
	t.Helper()
	switch format {
	case "toml":
		return "+++\ntags = [\"test\", \"fixture\"]\nstack = \"go\"\nlevel = \"advanced\"\nversion = \"1.0.0\"\nmcp_servers = [\"playwright\", \"quoted\\\\server\\\"name\", \"local-fixture\"]\nglobs = [\"**/*.go\", \"docs/*.md\", \"literal[[]name\"]\n+++\n<!-- Synthetic dependency facets. -->\n" + dependencyFacetBody
	case "yaml":
		return "---\ntags: [\"test\", \"fixture\"]\nstack: \"go\"\nlevel: \"advanced\"\nversion: \"1.0.0\"\nmcp_servers: [\"playwright\", 'quoted\\server\"name', \"local-fixture\"]\nglobs: [\"**/*.go\", \"docs/*.md\", \"literal[[]name\"]\n---\n<!-- Synthetic dependency facets. -->\n" + dependencyFacetBody
	}
	t.Fatalf("unknown fixture encoding %q", format)
	return ""
}

func requireDependencyFacetLegacyFields(t *testing.T, r Recipe) {
	t.Helper()
	if r.Name != "facet-fixture" || r.Description != "Synthetic dependency facets." || r.Category != CategoryAnalysis ||
		r.Stack != "go" || r.Level != "advanced" || r.Version != "1.0.0" || !reflect.DeepEqual(r.Tags, []string{"test", "fixture"}) || r.Template != dependencyFacetBody {
		t.Fatalf("instrument_invalid: existing fields/body changed: %+v", r)
	}
}

func TestRecipeDependencyFacetsParse(t *testing.T) {
	for _, format := range []string{"toml", "yaml"} {
		t.Run(format, func(t *testing.T) {
			r := ParseMarkdown("facet-fixture", dependencyFacetInput(t, format))
			requireDependencyFacetLegacyFields(t, r)
			requireDependencyFacetArrays(t, r, dependencyFacetServers, dependencyFacetGlobs)
		})
	}
}

func TestRecipeDependencyFacetsMarkdownRoundTrip(t *testing.T) {
	for _, facet := range []string{"mcp_servers", "globs"} {
		t.Run(facet, func(t *testing.T) {
			// Existing JSON decoding constructs a recipe without referring to a
			// not-yet-added Go field: baseline failures must remain semantic.
			input := map[string]any{"name": "facets-only", "template": dependencyFacetBody, facet: []string{"literal\\value\"quoted", "**/*.go"}}
			data, _ := json.Marshal(input)
			var r Recipe
			if err := json.Unmarshal(data, &r); err != nil {
				t.Fatal(err)
			}
			md := ToMarkdown(r)
			if !strings.HasPrefix(md, "+++\n") || !strings.Contains(md, facet+" = [") {
				t.Errorf("facets-only metadata was not emitted as TOML: %q", md)
			}
			got := ParseFile(r.Name, md)
			if got.Template != dependencyFacetBody {
				t.Fatalf("body changed through canonical markdown: %q", got.Template)
			}
			fields := dependencyFacetWire(t, got)
			var values []string
			if err := json.Unmarshal(fields[facet], &values); err != nil || !reflect.DeepEqual(values, input[facet]) {
				t.Errorf("facets-only roundtrip lost %s: %q (%v)", facet, values, err)
			}
		})
	}
}

func TestRecipeDependencyFacetsBundleRoundTrip(t *testing.T) {
	for _, format := range []string{BundleFormat, LegacyBundleFormat} {
		t.Run(format, func(t *testing.T) {
			record := map[string]any{"name": "facet-fixture", "description": "Synthetic dependency facets.", "category": "untrusted", "tags": []string{"test", "fixture"}, "stack": "go", "level": "advanced", "version": "1.0.0", "template": dependencyFacetBody, "mcp_servers": dependencyFacetServers, "globs": dependencyFacetGlobs, "future_extension": true}
			data, _ := json.Marshal(map[string]any{"format": format, "schema_version": 1, "count": 1, "recipes": []any{record}})
			bundle, err := ParseBundle(data)
			if err != nil || len(bundle.Recipes) != 1 {
				t.Fatalf("bundle fixture not admitted: %v", err)
			}
			r := bundle.Recipes[0].ToRecipe()
			requireDependencyFacetLegacyFields(t, r)
			if r.Builtin {
				t.Fatal("portable recipe became builtin")
			}
			got := ParseFile(r.Name, ToMarkdown(r))
			requireDependencyFacetLegacyFields(t, got)
			requireDependencyFacetArrays(t, got, dependencyFacetServers, dependencyFacetGlobs)
			exported := NewBundle([]Recipe{got})
			if exported.Format != BundleFormat || exported.SchemaVersion != 1 || exported.Count != 1 {
				t.Fatal("additive facets changed existing bundle header")
			}
			requireDependencyFacetArrays(t, exported.Recipes[0], dependencyFacetServers, dependencyFacetGlobs)
		})
	}
}

func TestRecipeDependencyFacetsVersionIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	base := ParseFile("facet-fixture", dependencyFacetInput(t, "toml"))
	changed := ParseFile("facet-fixture", strings.Replace(dependencyFacetInput(t, "toml"), "local-fixture", "different-fixture", 1))
	if base.Template != changed.Template || base.Version != changed.Version {
		t.Fatal("instrument_invalid: facet-only variant changed body/version")
	}
	if ContentHash(base) == ContentHash(changed) {
		t.Error("facet-only change did not alter immutable content identity")
	}
	if wrote, err := Install(base, false); err != nil || !wrote {
		t.Fatalf("initial version install: wrote=%t err=%v", wrote, err)
	}
	if wrote, err := Install(base, true); err != nil || wrote {
		t.Fatalf("identical reinstall lost idempotence: wrote=%t err=%v", wrote, err)
	}
	if wrote, err := Install(changed, true); err == nil || wrote {
		t.Errorf("changed facets under existing version must refuse: wrote=%t err=%v", wrote, err)
	}
	stored, err := GetVersion(base.Name, base.Version)
	if err != nil {
		t.Fatal(err)
	}
	requireDependencyFacetLegacyFields(t, stored)
	requireDependencyFacetArrays(t, stored, dependencyFacetServers, dependencyFacetGlobs)
	dir, err := userDir()
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(filepath.Join(dir, base.Name+".md"))
	if err != nil || string(current) != ToMarkdown(base) {
		t.Fatal("refused facet update changed current version bytes")
	}
}

func TestRecipeDependencyFacetsHealthyLegacy(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"body_only", dependencyFacetBody},
		{"known_only", "+++\ntags = [\"legacy\"]\nstack = \"go\"\nfuture_extension = [1, 2]\n+++\n" + dependencyFacetBody},
		{"empty_arrays", "+++\nmcp_servers = []\nglobs = []\n+++\n" + dependencyFacetBody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ParseMarkdown("legacy", tc.raw)
			if r.Template != dependencyFacetBody {
				t.Fatalf("legacy body changed: %q", r.Template)
			}
			if tc.name == "known_only" && (r.Stack != "go" || !reflect.DeepEqual(r.Tags, []string{"legacy"})) {
				t.Fatal("legacy metadata changed")
			}
			for _, value := range []any{r, NewBundle([]Recipe{r}).Recipes[0]} {
				fields := dependencyFacetWire(t, value)
				for _, key := range []string{"mcp_servers", "globs"} {
					if _, exists := fields[key]; exists {
						t.Errorf("absent/empty additive key %s must remain omitted", key)
					}
				}
			}
		})
	}
}

func TestRecipeDependencyFacetsMalformedHeaders(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"toml_scalar", "+++\ntags = [\"must-drop\"]\nmcp_servers = \"playwright\"\n+++\n"},
		{"toml_number_element", "+++\ntags = [\"must-drop\"]\nglobs = [42]\n+++\n"},
		{"yaml_scalar", "---\ntags: [\"must-drop\"]\nglobs: \"**/*.go\"\n---\n"},
		{"yaml_ambiguous_element", "---\ntags: [\"must-drop\"]\nmcp_servers: [on]\n---\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ParseMarkdown("malformed", tc.raw+"<!-- Synthetic malformed header. -->\n"+dependencyFacetBody)
			if r.Template != dependencyFacetBody || r.Description != "Synthetic malformed header." {
				t.Fatalf("malformed header leaked into body/description: %+v", r)
			}
			if len(r.Tags) != 0 || r.Stack != "" || r.Level != "" || r.Version != "" {
				t.Error("malformed dependency facet retained a partial header")
			}
			fields := dependencyFacetWire(t, r)
			for _, key := range []string{"mcp_servers", "globs"} {
				if _, exists := fields[key]; exists {
					t.Errorf("malformed dependency facet %s was exposed", key)
				}
			}
		})
	}
}

func TestRecipeDependencyFacetsMalformedBundle(t *testing.T) {
	for _, field := range []string{"mcp_servers", "globs"} {
		for _, bad := range []any{"not-an-array", []any{42}} {
			t.Run(field+"/"+strings.ReplaceAll(string(mustDependencyFacetJSON(t, bad)), "/", "_"), func(t *testing.T) {
				record := map[string]any{"name": "malformed", "template": dependencyFacetBody, field: bad}
				data, _ := json.Marshal(map[string]any{"format": BundleFormat, "schema_version": 1, "count": 1, "recipes": []any{record}})
				if _, err := ParseBundle(data); err == nil {
					t.Error("malformed typed dependency facet bundle accepted")
				}
			})
		}
	}
}

func mustDependencyFacetJSON(t *testing.T, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
