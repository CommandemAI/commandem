package registry

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestAttentionExcludeTagsFor pins the layering contract: an explicit
// per-project [attention] exclude_tags OVERRIDES the global list entirely
// (even an empty override disables exclusion for that one project, rather
// than inheriting the fleet-wide default); an absent (nil) per-project
// config inherits the global list verbatim.
func TestAttentionExcludeTagsFor(t *testing.T) {
	global := []string{"research-fixture"}

	// Absent per-project override -> inherits the global list.
	cfg := ProjectConfig{}
	if got := AttentionExcludeTagsFor(cfg, global); !reflect.DeepEqual(got, global) {
		t.Errorf("no override: got %v, want the global list %v", got, global)
	}

	// Explicit per-project override, even empty, replaces the global list
	// outright rather than merging with it.
	cfg = ProjectConfig{Attention: AttentionConfig{ExcludeTags: []string{}}}
	if got := AttentionExcludeTagsFor(cfg, global); len(got) != 0 {
		t.Errorf("explicit empty override: got %v, want an empty list (not the global default)", got)
	}

	cfg = ProjectConfig{Attention: AttentionConfig{ExcludeTags: []string{"client-only"}}}
	if got := AttentionExcludeTagsFor(cfg, global); !reflect.DeepEqual(got, []string{"client-only"}) {
		t.Errorf("custom override: got %v, want [client-only] verbatim (global ignored)", got)
	}
}

// TestResolveAttentionExcluded pins the matcher: a project tag present in
// the effective exclude list reports excluded=true with the matching tag; no
// match reports false; a per-project override that clears the list entirely
// un-excludes a project that WOULD have matched the global default.
func TestResolveAttentionExcluded(t *testing.T) {
	global := []string{"research-fixture"}

	excluded, tag := ResolveAttentionExcluded(ProjectConfig{}, []string{"client-a", "research-fixture"}, global)
	if !excluded || tag != "research-fixture" {
		t.Errorf("got excluded=%v tag=%q, want true/research-fixture", excluded, tag)
	}

	excluded, tag = ResolveAttentionExcluded(ProjectConfig{}, []string{"client-a"}, global)
	if excluded || tag != "" {
		t.Errorf("got excluded=%v tag=%q, want false/\"\" (no matching tag)", excluded, tag)
	}

	// A project's own [attention] exclude_tags = [] opts it OUT of the
	// fleet-wide default, even though it carries the tag that would
	// otherwise match.
	cfg := ProjectConfig{Attention: AttentionConfig{ExcludeTags: []string{}}}
	excluded, tag = ResolveAttentionExcluded(cfg, []string{"research-fixture"}, global)
	if excluded || tag != "" {
		t.Errorf("got excluded=%v tag=%q, want false/\"\" (per-project override disables exclusion)", excluded, tag)
	}
}

// TestLoadFrom_AttentionExcludeTags proves the manifest's [attention]
// exclude_tags round-trips through the real TOML parser with the
// nil-vs-empty-slice distinction intact (absent vs an explicit []).
func TestLoadFrom_AttentionExcludeTags(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.toml", `
name = "a"
working_dir = "/tmp/a"
`)
	write("b.toml", `
name = "b"
working_dir = "/tmp/b"

[attention]
exclude_tags = []
`)
	write("c.toml", `
name = "c"
working_dir = "/tmp/c"

[attention]
exclude_tags = ["only-this"]
`)
	configs, invalid, err := LoadFromCollect(dir)
	if err != nil {
		t.Fatalf("LoadFromCollect: %v", err)
	}
	if len(invalid) != 0 {
		t.Fatalf("unexpected invalid configs: %+v", invalid)
	}
	byName := map[string]ProjectConfig{}
	for _, c := range configs {
		byName[c.Name] = c
	}
	if got := byName["a"].Attention.ExcludeTags; got != nil {
		t.Errorf("project a: ExcludeTags = %#v, want nil (no [attention] table)", got)
	}
	if got := byName["b"].Attention.ExcludeTags; got == nil || len(got) != 0 {
		t.Errorf("project b: ExcludeTags = %#v, want a non-nil empty slice", got)
	}
	if got := byName["c"].Attention.ExcludeTags; !reflect.DeepEqual(got, []string{"only-this"}) {
		t.Errorf("project c: ExcludeTags = %#v, want [only-this]", got)
	}
}
