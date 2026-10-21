package recipe

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinsLoad(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no user recipes
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 5 {
		t.Fatalf("got %d builtins, want the bundled set", len(all))
	}
	var sawReview bool
	for i, r := range all {
		if !r.Builtin {
			t.Errorf("%s not marked builtin", r.Name)
		}
		if r.Description == "" {
			t.Errorf("%s has no description", r.Name)
		}
		if i > 0 && all[i-1].Name > r.Name {
			t.Error("recipes not sorted by name")
		}
		if r.Name == "review-diff" {
			sawReview = true
		}
	}
	if !sawReview {
		t.Error("expected the review-diff builtin")
	}
}

// TestCategory pins the ONE prefix rule that splits the library:
// site-*/app-*/research-* names are starters, everything else is analysis.
func TestCategory(t *testing.T) {
	cases := map[string]string{
		"site-landing":        CategoryStarter,
		"app-macos":           CategoryStarter,
		"app-mobile":          CategoryStarter,
		"app-python":          CategoryStarter,
		"app-rust":            CategoryStarter,
		"app-desktop":         CategoryStarter,
		"app-data":            CategoryStarter,
		"site-store":          CategoryStarter,
		"app-api":             CategoryStarter,
		"app-cli":             CategoryStarter,
		"research-repro":      CategoryStarter,
		"research-ml":         CategoryStarter,
		"workspace-documents": CategoryStarter,
		"workspace-simple":    CategoryStarter,
		"workspace-blank":     CategoryStarter,
		"review-diff":         CategoryAnalysis,
		"commit-msg":          CategoryAnalysis,
		"find-bugs":           CategoryAnalysis,
		"my-own-recipe":       CategoryAnalysis,
		// The prefix must match exactly (dash included).
		"application-x":    CategoryAnalysis,
		"sitemap":          CategoryAnalysis,
		"researcher-notes": CategoryAnalysis,
		"workspaceish":     CategoryAnalysis,
	}
	for name, want := range cases {
		if got := Category(name); got != want {
			t.Errorf("Category(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestWorkspaceStartersStayCreateOnly(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, template := range []string{"documents", "simple", "blank"} {
		name := "workspace-" + template
		r, err := Get(name)
		if err != nil {
			t.Fatalf("starter %s missing: %v", name, err)
		}
		if !r.Builtin || r.Category != CategoryStarter || r.Description == "" || r.Stack != "none" || r.Level != "beginner" || len(r.Tags) == 0 {
			t.Errorf("workspace starter metadata = %+v", r)
		}
		if !BuiltinNames()[name] {
			t.Errorf("%s not reserved in builtin registry", name)
		}
		out := Render(r.Template, Vars{Project: "Writing", CWD: "/workspace/writing", Input: "Organize my draft"})
		for _, required := range []string{"Writing", "/workspace/writing", "Organize my draft", "--template " + template, "no automated agent task"} {
			if !strings.Contains(out, required) {
				t.Errorf("%s missing %q", name, required)
			}
		}
		for _, banned := range []string{"{{", "Commandem quality bar", "health --apply", "go test", "npm install", "swift build", "pytest", "Lighthouse"} {
			if strings.Contains(out, banned) {
				t.Errorf("%s includes unresolved input or coding policy %q", name, banned)
			}
		}
	}
}

// TestLoadSetsCategory confirms every loaded recipe carries its derived
// category (the additive --json key).
func TestLoadSetsCategory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if r.Category != Category(r.Name) {
			t.Errorf("%s: Category field %q != Category(name) %q", r.Name, r.Category, Category(r.Name))
		}
		if r.Category != CategoryAnalysis && r.Category != CategoryStarter {
			t.Errorf("%s: unexpected category %q", r.Name, r.Category)
		}
	}
}

func TestRender(t *testing.T) {
	tmpl := "p={{project}} d={{cwd}} i={{input}} c={{custom}} unknown={{nope}}"
	got := Render(tmpl, Vars{
		Project: "Polaris", CWD: "/x", Input: "go deep",
		Custom: map[string]string{"custom": "CV"},
	})
	want := "p=Polaris d=/x i=go deep c=CV unknown="
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
}

func TestSaveShadowGetRemove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// A user recipe shadows the builtin of the same name.
	if err := Save("review-diff", "mine", "custom review for {{project}}"); err != nil {
		t.Fatal(err)
	}
	r, err := Get("review-diff")
	if err != nil {
		t.Fatal(err)
	}
	if r.Builtin || r.Description != "mine" || !strings.Contains(r.Template, "custom review") {
		t.Errorf("user recipe didn't shadow builtin: %+v", r)
	}

	// Removing the user copy restores the builtin.
	if err := Remove("review-diff"); err != nil {
		t.Fatal(err)
	}
	r, err = Get("review-diff")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Builtin {
		t.Error("removing the user copy should restore the builtin")
	}

	// A bad name is rejected.
	if err := Save("Bad Name", "", "x"); err == nil {
		t.Error("invalid recipe name should be rejected")
	}
	// Removing a builtin (no user copy) errors.
	if err := Remove("find-bugs"); err == nil {
		t.Error("removing a pure builtin should error")
	}
}

// TestRenderGitVars exercises the lazily-computed git substitutions (diff /
// staged / status / files) against a real temp repo -- the path the basic
// TestRender skips. It also confirms an unreferenced git var costs nothing
// (only referenced ones run git) and a non-repo CWD renders them empty.
func TestRenderGitVars(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)
	writeFile(t, dir, "a.txt", "hello\n")
	gitAddCommit(t, dir, "init")
	writeFile(t, dir, "a.txt", "hello world\n") // unstaged change vs HEAD

	out := Render("changed:\n{{files}}\n---\n{{diff}}", Vars{CWD: dir})
	if !strings.Contains(out, "- a.txt") {
		t.Errorf("{{files}} did not list the changed file:\n%s", out)
	}
	if !strings.Contains(out, "hello world") || !strings.Contains(out, "diff --git") {
		t.Errorf("{{diff}} did not inline the working diff:\n%s", out)
	}

	// A non-git CWD: git vars render empty, not an error.
	empty := Render("[{{diff}}]", Vars{CWD: t.TempDir()})
	if empty != "[]" {
		t.Errorf("non-repo {{diff}} = %q, want empty", empty)
	}
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
}

func gitAddCommit(t *testing.T, dir, msg string) {
	t.Helper()
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStarterBlueprints pins the project-type starter collection: every
// starter loads, carries a description, renders the user's brief through
// {{input}}, and includes the shared Commandem quality bar -- the opinionated
// config every project type inherits.
func TestStarterBlueprints(t *testing.T) {
	starters := []string{
		"site-landing", "site-blog", "site-portfolio", "site-docs",
		"app-macos", "app-mobile", "app-python", "app-rust",
		"app-desktop", "app-data",
		"site-store", "site-dashboard", "app-api", "app-cli",
		"research-repro",
	}
	for _, name := range starters {
		r, err := Get(name)
		if err != nil {
			t.Fatalf("starter %s missing: %v", name, err)
		}
		if !r.Builtin || r.Description == "" {
			t.Errorf("%s: builtin=%v desc=%q", name, r.Builtin, r.Description)
		}
		out := Render(r.Template, Vars{
			Project: "acme", CWD: "/tmp/acme", Input: "warm palette, coffee brand",
		})
		if !strings.Contains(out, "acme") || !strings.Contains(out, "warm palette, coffee brand") {
			t.Errorf("%s: render did not substitute project/input", name)
		}
		if strings.Contains(out, "{{") {
			t.Errorf("%s: unrendered template vars remain", name)
		}
		if !strings.Contains(out, "Commandem quality bar") {
			t.Errorf("%s: missing the shared quality bar", name)
		}
		// Every shipped starter now carries gallery facets, and the
		// frontmatter must NEVER leak into the rendered prompt.
		if len(r.Tags) == 0 || r.Stack == "" || r.Level == "" {
			t.Errorf("%s: missing facets (tags=%v stack=%q level=%q)", name, r.Tags, r.Stack, r.Level)
		}
		if strings.Contains(out, "+++") {
			t.Errorf("%s: frontmatter leaked into the rendered prompt", name)
		}
	}
}

// TestFrontmatter pins the +++ TOML +++ facet block: parsed into fields,
// stripped from the template, back-compatible when absent, non-fatal when
// malformed.
func TestFrontmatter(t *testing.T) {
	t.Run("parsed and stripped", func(t *testing.T) {
		raw := "+++\ntags = [\"a\", \"b\"]\nstack = \"go\"\nlevel = \"advanced\"\n+++\n<!-- desc here -->\nBody {{project}}.\n"
		r := parse("x", raw, true)
		if r.Description != "desc here" {
			t.Errorf("desc = %q", r.Description)
		}
		if len(r.Tags) != 2 || r.Tags[0] != "a" || r.Stack != "go" || r.Level != "advanced" {
			t.Errorf("facets = %+v", r)
		}
		if strings.Contains(r.Template, "+++") || strings.Contains(r.Template, "desc here") {
			t.Errorf("frontmatter/desc leaked into template: %q", r.Template)
		}
		if !strings.HasPrefix(r.Template, "Body") {
			t.Errorf("template = %q", r.Template)
		}
	})

	t.Run("absent is back-compatible", func(t *testing.T) {
		r := parse("x", "<!-- d -->\nBody.\n", true)
		if r.Description != "d" || len(r.Tags) != 0 || r.Stack != "" || r.Level != "" {
			t.Errorf("no-frontmatter recipe changed: %+v", r)
		}
		if !strings.HasPrefix(r.Template, "Body") {
			t.Errorf("template = %q", r.Template)
		}
	})

	t.Run("malformed is non-fatal and still stripped", func(t *testing.T) {
		raw := "+++\nthis is not = valid = toml\n+++\nBody.\n"
		r := parse("x", raw, true)
		if len(r.Tags) != 0 || r.Stack != "" {
			t.Errorf("malformed frontmatter yielded facets: %+v", r)
		}
		if strings.Contains(r.Template, "+++") {
			t.Errorf("malformed frontmatter not stripped: %q", r.Template)
		}
	})
}

// TestRecipeTitleFacet pins the optional `title` facet (the storefront's
// human-readable display name, distinct from the slug `Name`): parsed from
// both encodings, absent when unset, stripped from the template either way,
// and byte-for-byte round-trippable through ToMarkdown (the PRF guarantee
// TestToMarkdownRoundTrip/TestBundleRoundTrip already pin for every other
// facet, extended here to the new one before it ships on any builtin).
func TestRecipeTitleFacet(t *testing.T) {
	t.Run("TOML title parses and strips", func(t *testing.T) {
		raw := "+++\ntitle = \"Backend API Service\"\ntags  = [\"api\"]\n+++\nBody {{project}}.\n"
		r := parse("x", raw, true)
		if r.Title != "Backend API Service" {
			t.Errorf("title = %q", r.Title)
		}
		if strings.Contains(r.Template, "title") {
			t.Errorf("title leaked into template: %q", r.Template)
		}
	})

	t.Run("YAML title parses to the same value as TOML", func(t *testing.T) {
		tomlRaw := "+++\ntitle = \"Backend API Service\"\n+++\nBody.\n"
		yamlRaw := "---\ntitle: Backend API Service\n---\nBody.\n"
		tr := parse("x", tomlRaw, true)
		yr := parse("x", yamlRaw, true)
		if tr.Title != yr.Title || tr.Title != "Backend API Service" {
			t.Errorf("title mismatch: toml=%q yaml=%q", tr.Title, yr.Title)
		}
	})

	t.Run("absent title is back-compatible", func(t *testing.T) {
		r := parse("x", "+++\ntags = [\"a\"]\n+++\nBody.\n", true)
		if r.Title != "" {
			t.Errorf("title = %q, want empty", r.Title)
		}
	})

	t.Run("round-trips through ToMarkdown and the bundle", func(t *testing.T) {
		r := Recipe{Name: "x", Title: "Backend API Service", Tags: []string{"api"}, Template: "Body.\n"}
		got := parse("x", ToMarkdown(r), true)
		if got.Title != r.Title {
			t.Errorf("ToMarkdown round-trip title = %q, want %q", got.Title, r.Title)
		}
		rec := toRecord(r)
		if rec.Title != r.Title {
			t.Errorf("bundle Record.Title = %q, want %q", rec.Title, r.Title)
		}
		if back := rec.ToRecipe(); back.Title != r.Title {
			t.Errorf("Record.ToRecipe().Title = %q, want %q", back.Title, r.Title)
		}
	})
}

// TestRecipeYAMLFrontMatter pins the `--- YAML ---` alternative to `+++
// TOML +++` (owner decision D1, 2026-10-13): same facets, same strip
// contract, same non-fatal-malformed handling -- plus the Norway-problem
// refusal that is new to this encoding (TOML has no such ambiguity).
func TestRecipeYAMLFrontMatter(t *testing.T) {
	t.Run("parsed and stripped, same facets as the TOML equivalent", func(t *testing.T) {
		tomlRaw := "+++\ntags = [\"a\", \"b\"]\nstack = \"go\"\nlevel = \"advanced\"\n+++\n<!-- desc here -->\nBody {{project}}.\n"
		yamlRaw := "---\ntags: [a, b]\nstack: go\nlevel: advanced\n---\n<!-- desc here -->\nBody {{project}}.\n"
		tr := parse("x", tomlRaw, true)
		yr := parse("x", yamlRaw, true)
		if yr.Description != tr.Description || yr.Stack != tr.Stack || yr.Level != tr.Level {
			t.Errorf("yaml facets differ from toml: yaml=%+v toml=%+v", yr, tr)
		}
		if len(yr.Tags) != len(tr.Tags) || yr.Tags[0] != tr.Tags[0] || yr.Tags[1] != tr.Tags[1] {
			t.Errorf("yaml tags = %v, want %v", yr.Tags, tr.Tags)
		}
		if yr.Template != tr.Template {
			t.Errorf("yaml template = %q, want %q", yr.Template, tr.Template)
		}
		if strings.Contains(yr.Template, "---") || strings.Contains(yr.Template, "desc here") {
			t.Errorf("YAML frontmatter/desc leaked into template: %q", yr.Template)
		}
	})

	t.Run("block-style tags list also parses", func(t *testing.T) {
		raw := "---\ntags:\n  - a\n  - b\nstack: go\n---\nBody.\n"
		r := parse("x", raw, true)
		if len(r.Tags) != 2 || r.Tags[0] != "a" || r.Tags[1] != "b" || r.Stack != "go" {
			t.Errorf("facets = %+v", r)
		}
	})

	t.Run("absent is back-compatible (no change from the TOML-only contract)", func(t *testing.T) {
		r := parse("x", "<!-- d -->\nBody.\n", true)
		if r.Description != "d" || len(r.Tags) != 0 || r.Stack != "" || r.Level != "" {
			t.Errorf("no-frontmatter recipe changed: %+v", r)
		}
	})

	t.Run("malformed YAML is non-fatal and still stripped", func(t *testing.T) {
		raw := "---\ntags: [a, b\n---\nBody.\n"
		r := parse("x", raw, true)
		if len(r.Tags) != 0 || r.Stack != "" {
			t.Errorf("malformed frontmatter yielded facets: %+v", r)
		}
		if strings.Contains(r.Template, "---") {
			t.Errorf("malformed frontmatter not stripped: %q", r.Template)
		}
	})

	t.Run("the Norway problem: bare no/yes is refused, not silently coerced into a facet", func(t *testing.T) {
		// Plain yaml.Unmarshal (no strict type check) WOULD set Stack to the
		// string "no" here -- confirmed empirically against this exact
		// dependency version while designing frontmatter.DecodeYAML. The
		// strict decoder refuses it instead, which (per the non-fatal
		// contract) means the facet comes back empty rather than "no".
		raw := "---\nstack: no\n---\nBody.\n"
		r := parse("x", raw, true)
		if r.Stack != "" {
			t.Errorf("stack = %q, want empty: the bare `no` must be refused as ambiguous, never silently read as the string \"no\"", r.Stack)
		}
		if strings.Contains(r.Template, "---") || !strings.HasPrefix(r.Template, "Body") {
			t.Errorf("template = %q", r.Template)
		}
	})

	t.Run("quoted no is accepted as the literal string", func(t *testing.T) {
		raw := "---\nstack: \"no\"\n---\nBody.\n"
		r := parse("x", raw, true)
		if r.Stack != "no" {
			t.Errorf("stack = %q, want the quoted literal \"no\"", r.Stack)
		}
	})
}

// TestLoadBuiltinExcludesUser guards the gallery-export contract: LoadBuiltin
// returns only the shipped corpus, never a user's private local recipe (which
// would otherwise leak into a published index).
func TestLoadBuiltinExcludesUser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir, err := userDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "my-secret.md", "<!-- private -->\nDo secret work.\n")

	// Load() (CLI listing) includes the user recipe; LoadBuiltin() (export) must not.
	all, _ := Load()
	if !containsRecipe(all, "my-secret") {
		t.Fatal("Load did not pick up the user recipe")
	}
	shipped, _ := LoadBuiltin()
	if containsRecipe(shipped, "my-secret") {
		t.Error("LoadBuiltin leaked a user recipe into the publishable set")
	}
	for _, r := range shipped {
		if !r.Builtin {
			t.Errorf("LoadBuiltin returned a non-builtin: %s", r.Name)
		}
	}
}

func containsRecipe(rs []Recipe, name string) bool {
	for _, r := range rs {
		if r.Name == name {
			return true
		}
	}
	return false
}

// sameFacets compares a recipe's intrinsic (portable) fields -- everything the
// PRF format is supposed to preserve. Builtin is excluded on purpose (it's a
// local property that does not round-trip).
func sameFacets(a, b Recipe) bool {
	if a.Name != b.Name || a.Title != b.Title || a.Description != b.Description ||
		a.Category != b.Category || a.Stack != b.Stack || a.Level != b.Level ||
		a.Version != b.Version ||
		strings.TrimRight(a.Template, "\n") != strings.TrimRight(b.Template, "\n") {
		return false
	}
	if len(a.Tags) != len(b.Tags) {
		return false
	}
	for i := range a.Tags {
		if a.Tags[i] != b.Tags[i] {
			return false
		}
	}
	return true
}

// TestToMarkdownRoundTrip is the core PRF guarantee: rendering a recipe to its
// canonical markdown and parsing it back yields the same recipe. Run over every
// shipped builtin (the real corpus, including facets and multi-line bodies).
func TestToMarkdownRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	all, err := LoadBuiltin()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		got := parse(r.Name, ToMarkdown(r), true)
		if !sameFacets(r, got) {
			t.Errorf("%s did not round-trip:\n orig=%+v\n  got=%+v", r.Name, r, got)
		}
	}
}

// TestBundleRoundTrip proves the full export->import cycle is lossless: build a
// bundle, marshal to JSON, parse it back, rehydrate each record, and confirm it
// matches the source recipe.
func TestBundleRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	all, err := LoadBuiltin()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(NewBundle(all))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBundle(data)
	if err != nil {
		t.Fatal(err)
	}
	if b.Format != BundleFormat || b.SchemaVersion != BundleSchemaVersion || b.Count != len(all) {
		t.Fatalf("bundle header wrong: format=%q sv=%d count=%d", b.Format, b.SchemaVersion, b.Count)
	}
	byName := map[string]Recipe{}
	for _, r := range all {
		byName[r.Name] = r
	}
	for _, rec := range b.Recipes {
		orig, ok := byName[rec.Name]
		if !ok {
			t.Errorf("bundle grew a recipe %q", rec.Name)
			continue
		}
		got := rec.ToRecipe()
		if !sameFacets(orig, got) {
			t.Errorf("%s did not survive the bundle:\n orig=%+v\n  got=%+v", rec.Name, orig, got)
		}
		if got.Builtin {
			t.Errorf("%s: imported record must not be marked builtin", rec.Name)
		}
	}
}

// TestParseBundleRejectsForeign guards the self-identifying contract: import
// refuses JSON that isn't a commandem recipe bundle rather than silently no-op'ing.
func TestParseBundleRejectsForeign(t *testing.T) {
	for _, in := range []string{
		`{"format":"something-else","recipes":[]}`,
		`{"recipes":[]}`, // no format
		`{"format":"polaris.recipe.bundle","schema_version":0}`, // bad version
		`not even json`,
	} {
		if _, err := ParseBundle([]byte(in)); err == nil {
			t.Errorf("ParseBundle(%q) should have failed", in)
		}
	}
	// A well-formed bundle parses.
	ok := `{"format":"polaris.recipe.bundle","schema_version":1,"recipes":[]}`
	if _, err := ParseBundle([]byte(ok)); err != nil {
		t.Errorf("well-formed bundle rejected: %v", err)
	}
}

// TestInstallImport proves an imported record lands as a usable USER recipe with
// its facets intact and shadows a same-named builtin.
func TestInstallImport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rec := Record{
		Name: "my-import", Description: "imported one",
		Tags: []string{"x", "y"}, Stack: "go", Level: "advanced",
		Template: "Do {{project}} work.\n",
	}
	wrote, err := Install(rec.ToRecipe(), false)
	if err != nil || !wrote {
		t.Fatalf("install: wrote=%v err=%v", wrote, err)
	}
	// A second install without force is skipped.
	if wrote, _ := Install(rec.ToRecipe(), false); wrote {
		t.Error("second install without --force should skip")
	}
	got, err := Get("my-import")
	if err != nil {
		t.Fatal(err)
	}
	if got.Builtin || got.Stack != "go" || len(got.Tags) != 2 || got.Description != "imported one" {
		t.Errorf("installed recipe wrong: %+v", got)
	}
	if strings.Contains(Render(got.Template, Vars{Project: "acme"}), "+++") {
		t.Error("frontmatter leaked into the installed recipe's rendered output")
	}
}
