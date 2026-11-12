package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Claude's model catalog (owner 2026-11-03): fable is selectable, exact IDs
// ride alongside the aliases, discovery reads the CLI's own catalog cache, and
// `ultra` is not declared because claude 2.1.317 --effort rejects it.
func TestClisCatalogDeclaresClaudeFableAndDiscovery(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, errb, code := c.run("clis", "--catalog", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb)
	}
	var env struct {
		Catalog []struct {
			ID     string `json:"id"`
			Models struct {
				Static []struct {
					ID    string `json:"id"`
					Label string `json:"label"`
				} `json:"static"`
				DiscoverCmd  []string `json:"discover_cmd"`
				EffortLevels []string `json:"effort_levels"`
			} `json:"models"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	for _, e := range env.Catalog {
		if e.ID != "claude" {
			continue
		}
		ids := map[string]string{}
		for _, m := range e.Models.Static {
			ids[m.ID] = m.Label
		}
		for _, want := range []string{"sonnet", "opus", "haiku", "claude-fable-5-1"} {
			if _, ok := ids[want]; !ok {
				t.Fatalf("claude static models lack %q: %v", want, ids)
			}
		}
		// The bare fable alias is catalog-conditional (offered only when
		// Claude's local catalog lists it), never a static declaration.
		if _, ok := ids["fable"]; ok {
			t.Fatalf("bare fable alias must not be static: %v", ids)
		}
		if !slices.Equal(e.Models.DiscoverCmd, []string{"model", "--agent", "claude", "--json"}) {
			t.Fatalf("discover_cmd = %v", e.Models.DiscoverCmd)
		}
		if slices.Contains(e.Models.EffortLevels, "ultra") {
			t.Fatal("ultra declared for claude")
		}
		return
	}
	t.Fatal("claude missing from catalog")
}

func TestModelAgentClaudeListsCatalogWithExactIDs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, ".claude", "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := `{"fetchedAt":1793729737050,"catalog":{"surface":"cc","config":{"models":[
	{"id":"claude-opus-5-5","name":"Opus 5.5","short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"max"}]}},
	{"id":"claude-fable-5-1","name":"Fable 5.1","short_name":"Fable","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"max"}]}},
	{"id":"claude-fable-5","name":"Fable 5","short_name":"Fable","section":"overflow"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "x-cc.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code := c.run("model", "--agent", "claude", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb)
	}
	var got struct {
		Agent     string   `json:"agent"`
		Models    []string `json:"models"`
		FetchedAt string   `json:"fetched_at"`
		Catalog   []struct {
			ID, Alias, Section string
		} `json:"catalog"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Agent != "claude" || !slices.Equal(got.Models, []string{"opus", "fable"}) || len(got.Catalog) != 3 ||
		got.Catalog[1].ID != "claude-fable-5-1" || got.FetchedAt == "" {
		t.Fatalf("catalog = %+v", got)
	}
}

func TestModelAgentClaudeMissingCacheIsEmptyNotError(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("model", "--agent", "claude", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var got struct {
		Models []string `json:"models"`
	}
	if json.Unmarshal([]byte(out), &got) != nil || got.Models == nil || len(got.Models) != 0 {
		t.Fatalf("want explicit empty list: %s", out)
	}
}

func TestModelAgentClaudeJSONReportsCatalogStatus(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("model", "--agent", "claude", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var got struct {
		Status string `json:"catalog_status"`
	}
	if json.Unmarshal([]byte(out), &got) != nil || got.Status != "empty" {
		t.Fatalf("missing cache want catalog_status empty: %s", out)
	}
}
