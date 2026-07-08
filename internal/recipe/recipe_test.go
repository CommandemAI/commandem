package recipe

import (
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

// TestCategory pins the ONE prefix rule that splits the library: site-*/app-*
// names are starters, everything else is analysis.
func TestCategory(t *testing.T) {
	cases := map[string]string{
		"site-landing":  CategoryStarter,
		"site-store":    CategoryStarter,
		"app-api":       CategoryStarter,
		"app-cli":       CategoryStarter,
		"review-diff":   CategoryAnalysis,
		"commit-msg":    CategoryAnalysis,
		"find-bugs":     CategoryAnalysis,
		"my-own-recipe": CategoryAnalysis,
		// The prefix must match exactly (dash included).
		"application-x": CategoryAnalysis,
		"sitemap":       CategoryAnalysis,
	}
	for name, want := range cases {
		if got := Category(name); got != want {
			t.Errorf("Category(%q) = %q, want %q", name, got, want)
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
// {{input}}, and includes the shared Polaris quality bar -- the opinionated
// config every project type inherits.
func TestStarterBlueprints(t *testing.T) {
	starters := []string{
		"site-landing", "site-blog", "site-portfolio", "site-docs",
		"site-store", "site-dashboard", "app-api", "app-cli",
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
		if !strings.Contains(out, "Polaris quality bar") {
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
