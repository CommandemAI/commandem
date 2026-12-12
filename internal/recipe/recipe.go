// Package recipe is commandem's reusable prompt library: named, parameterized
// prompt templates you apply to a project. It ships a curated starter set
// (embedded, so a fresh install is useful immediately) and merges in your own
// recipes from the support dir. A rendered recipe is plain text -- pipe it into
// `commandem ask`, `commandem chat`, or your clipboard. The value is the same one
// the power-user prompt-pattern tools (fabric et al.) provide, kept in-scope as
// coding-coordination: the prompts are about reviewing, testing, explaining, and
// refactoring the code commandem already coordinates.
package recipe

import (
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/frontmatter"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

//go:embed builtin/*.md
var builtinFS embed.FS

// Recipe is one prompt template.
type Recipe struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Template    string `json:"template"`
	Builtin     bool   `json:"builtin"`
	// Category groups the library: "analysis" (run against an existing
	// project) vs "starter" (a build-a-new-project blueprint). Additive
	// --json key; derived from the name prefix (Category).
	Category string `json:"category"`
	// Title is an optional human-readable display name ("Backend API
	// Service") distinct from Name (the lower-kebab slug a filename and a
	// `recipe run <name>` invocation both key on). Surfaces the storefront's
	// "a human title, slug shown small" pattern (docs/design-marketplace-
	// preview.md) without renaming anything a script or filename depends on.
	// Additive/omitempty -- a recipe with no `title` facet simply has none,
	// and every caller falls back to humanizing Name.
	Title string `json:"title,omitempty"`
	// Facets from an optional `+++ TOML +++` frontmatter block, for the
	// searchable public gallery: free-form Tags, the primary Stack
	// (go/astro/nextjs/...), and a difficulty Level. All additive/omitempty
	// -- a recipe with no frontmatter simply has none of these.
	Tags  []string `json:"tags,omitempty"`
	Stack string   `json:"stack,omitempty"`
	Level string   `json:"level,omitempty"`
	// Dependency declarations are inert data. Parsing does not attach MCP
	// servers, validate preset names, evaluate globs or authorize execution.
	MCPServers []string `json:"mcp_servers,omitempty"`
	Globs      []string `json:"globs,omitempty"`
	// Version opts a recipe into per-version IMMUTABILITY (version.go): once a
	// (name, version) pair is recorded via Install, its content can never
	// change under that version -- a later install with different bytes is
	// refused; you bump the version instead. Empty = unversioned, which keeps
	// the original overwrite semantics (fully back-compatible). Parsed from the
	// frontmatter `version` key; additive/omitempty on the wire.
	Version string `json:"version,omitempty"`
}

// Recipe categories (the Recipe.Category field).
const (
	CategoryAnalysis = "analysis"
	CategoryStarter  = "starter"
)

// starterPrefixes are the build-a-new-project blueprint families: a web/service
// surface ("site-"/"app-") or a reproducible-research repo ("research-", the
// reproducible-research family: research-repro, research-pipeline, research-ml, ...
// whose quality bar is reproducibility/provenance rather than a11y/Lighthouse),
// plus create-only lightweight workspaces ("workspace-"). Workspace starters
// deliberately assume no language toolchain or coding-health requirements.
// build-gallery.py mirrors this list -- keep them in lockstep.
var starterPrefixes = []string{"site-", "app-", "research-", "workspace-"}

// Category derives a recipe's category from its name: the starter blueprints
// carry a starterPrefixes prefix by convention; everything else is an analysis
// recipe run against an existing project. The ONE place the prefix rule lives.
func Category(name string) string {
	for _, p := range starterPrefixes {
		if strings.HasPrefix(name, p) {
			return CategoryStarter
		}
	}
	return CategoryAnalysis
}

var descRe = regexp.MustCompile(`^<!--\s*(.*?)\s*-->\s*\n`)

// recipeFacets is the frontmatter manifest shape, decoded from either a
// `+++ TOML +++` block (Hugo style, commandem's own export format) or a
// `--- YAML ---` block (the Claude skill / agent convention; owner decision
// D1, 2026-10-13, the agent builder design note (internal) section 1.1) -- the SAME
// struct either way, so a recipe authored for a different marketplace's
// skill/agent convention is accepted as written.
type recipeFacets struct {
	Title      string   `toml:"title" yaml:"title"`
	Tags       []string `toml:"tags" yaml:"tags"`
	Stack      string   `toml:"stack" yaml:"stack"`
	Level      string   `toml:"level" yaml:"level"`
	Version    string   `toml:"version" yaml:"version"`
	MCPServers []string `toml:"mcp_servers" yaml:"mcp_servers"`
	Globs      []string `toml:"globs" yaml:"globs"`
}

// parse peels an optional frontmatter block, then an optional
// `<!-- description -->` comment, off the front; the remainder is the template.
// Both are optional and order-fixed (frontmatter, then description, then body),
// so a recipe with neither is just its body -- the original contract.
func parse(name, raw string, builtin bool) Recipe {
	r := Recipe{Name: name, Builtin: builtin, Category: Category(name)}
	raw = parseFrontmatter(raw, &r)
	if m := descRe.FindStringSubmatch(raw); m != nil {
		r.Description = m[1]
		raw = raw[len(m[0]):]
	}
	r.Template = strings.TrimRight(raw, "\n") + "\n"
	return r
}

// parseFrontmatter strips a leading `+++ TOML +++` or `--- YAML ---` block
// and fills the recipe's facets. Malformed content is non-fatal in EITHER
// encoding: the block is still stripped (so it never leaks into the
// rendered prompt) and the recipe simply carries no facets -- unchanged
// behavior for TOML, and the same contract extended to YAML. A YAML block
// with an unquoted yes/no/on/off/true/false/null or a bare number in a
// string field (the Norway problem) is refused by frontmatter.DecodeYAML,
// which this function also treats as "malformed, strip and carry no
// facets" rather than silently setting the field from the coerced value.
func parseFrontmatter(raw string, r *Recipe) string {
	format, block, rest, ok := frontmatter.Peel(raw)
	if !ok {
		return raw
	}
	var fm recipeFacets
	var err error
	switch format {
	case frontmatter.TOML:
		_, err = toml.Decode(block, &fm)
	case frontmatter.YAML:
		err = frontmatter.DecodeYAML([]byte(block), &fm)
	}
	if err == nil {
		r.Title = fm.Title
		r.Tags, r.Stack, r.Level, r.Version = fm.Tags, fm.Stack, fm.Level, fm.Version
		r.MCPServers, r.Globs = fm.MCPServers, fm.Globs
	}
	return rest
}

// userDir is ~/Library/Application Support/commandem/recipes.
func userDir() (string, error) {
	base := support.Dir()
	if base == "" {
		return "", fmt.Errorf("could not resolve the commandem support dir")
	}
	return filepath.Join(base, "recipes"), nil
}

// loadBuiltinMap parses the embedded builtin recipes into a name->Recipe map.
func loadBuiltinMap() map[string]Recipe {
	byName := map[string]Recipe{}
	entries, _ := builtinFS.ReadDir("builtin")
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		byName[name] = parse(name, string(b), true)
	}
	return byName
}

func sortedRecipes(byName map[string]Recipe) []Recipe {
	out := make([]Recipe, 0, len(byName))
	for _, r := range byName {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LoadBuiltin returns only the embedded builtin recipes -- no user merge, no
// shadowing -- sorted by name. This is the canonical shipped library that
// `recipe export` publishes to the searchable gallery, so a user's private
// local recipe never leaks into a published index.
func LoadBuiltin() ([]Recipe, error) {
	return sortedRecipes(loadBuiltinMap()), nil
}

// ParseMarkdown parses a raw recipe .md (optional frontmatter + optional
// `<!-- description -->` + template body) into a Recipe. Exported for the recipe
// hub, which parses community submissions server-side.
func ParseMarkdown(name, raw string) Recipe { return parse(name, raw, false) }

// BuiltinNames returns the set of shipped recipe names, so the hub can refuse a
// submission that would shadow a builtin.
func BuiltinNames() map[string]bool {
	names := map[string]bool{}
	for n := range loadBuiltinMap() {
		names[n] = true
	}
	return names
}

// SaveUser writes a raw recipe .md into the user recipe dir as <name>.md -- the
// install side of `recipe install` (fetch a recipe from a registry, save it).
func SaveUser(name, raw string) error {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("recipe name %q must be a single filename component", name)
	}
	dir, err := userDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(dir, name+".md"), []byte(raw), 0o644)
}

// Load returns every recipe, user recipes shadowing a builtin of the same name,
// sorted by name.
func Load() ([]Recipe, error) {
	byName := loadBuiltinMap()

	if dir, err := userDir(); err == nil {
		if ents, err := os.ReadDir(dir); err == nil {
			for _, e := range ents {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					continue
				}
				name := strings.TrimSuffix(e.Name(), ".md")
				byName[name] = parse(name, string(b), false) // user shadows builtin
			}
		}
	}

	return sortedRecipes(byName), nil
}

// Get returns one recipe by name.
func Get(name string) (Recipe, error) {
	all, err := Load()
	if err != nil {
		return Recipe{}, err
	}
	for _, r := range all {
		if r.Name == name {
			return r, nil
		}
	}
	return Recipe{}, fmt.Errorf("no recipe %q (see `commandem recipe ls`)", name)
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Save writes a user recipe (creating or overriding). An empty description is
// fine. The name must be lower-kebab so it maps cleanly to a filename.
func Save(name, description, template string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("recipe name %q must be lower-case letters, digits, and dashes", name)
	}
	dir, err := userDir()
	if err != nil {
		return err
	}
	var sb strings.Builder
	if description != "" {
		fmt.Fprintf(&sb, "<!-- %s -->\n", description)
	}
	sb.WriteString(strings.TrimRight(template, "\n"))
	sb.WriteString("\n")
	return store.WriteAtomic(filepath.Join(dir, name+".md"), []byte(sb.String()), 0o644)
}

// Remove deletes a USER recipe. A builtin can't be removed (only shadowed);
// removing a shadowing user copy restores the builtin.
func Remove(name string) error {
	dir, err := userDir()
	if err != nil {
		return err
	}
	p := filepath.Join(dir, name+".md")
	if _, err := os.Stat(p); err != nil {
		return fmt.Errorf("no user recipe %q to remove", name)
	}
	return os.Remove(p)
}

// Vars are the substitution values available to a template.
type Vars struct {
	Project string
	CWD     string
	Input   string            // free-text from the command line
	Custom  map[string]string // --var key=value
	// GitFilter, when set, post-processes each git-derived variable
	// (diff/staged/status/files) before substitution. The MCP prompts surface
	// uses it to redact, bound and frame repository text; nil keeps the raw
	// value (the CLI `recipe run` path).
	GitFilter func(key, val string) string
}

var placeholderRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// Render substitutes {{placeholders}}. Custom vars win; then the builtins
// project/cwd/input and the lazily-computed git vars diff/staged/status/files
// (run against CWD only when referenced). An unknown placeholder renders empty.
func Render(tmpl string, v Vars) string {
	cache := map[string]string{}
	resolve := func(key string) string {
		if val, ok := v.Custom[key]; ok {
			return val
		}
		switch key {
		case "project":
			return v.Project
		case "cwd":
			return v.CWD
		case "input":
			return v.Input
		case "diff", "staged", "status", "files":
			if val, ok := cache[key]; ok {
				return val
			}
			val := gitVar(key, v.CWD)
			if v.GitFilter != nil {
				val = v.GitFilter(key, val)
			}
			cache[key] = val
			return val
		}
		return ""
	}
	return placeholderRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		key := placeholderRe.FindStringSubmatch(m)[1]
		return resolve(key)
	})
}

// gitVar computes a git-derived substitution against cwd. Failures (not a repo,
// no git) render empty -- the recipe still works, just without that context.
func gitVar(key, cwd string) string {
	if cwd == "" {
		return ""
	}
	var args []string
	switch key {
	case "diff":
		args = []string{"diff", "HEAD"}
	case "staged":
		args = []string{"diff", "--cached"}
	case "status":
		args = []string{"status", "--short"}
	case "files":
		args = []string{"diff", "HEAD", "--name-only"}
	default:
		return ""
	}
	cmd := exec.Command("git", append([]string{"-C", cwd}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	s := strings.TrimRight(string(out), "\n")
	if key == "files" && s != "" {
		// Render as a bullet list for prompt readability.
		var b strings.Builder
		for _, f := range strings.Split(s, "\n") {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		return strings.TrimRight(b.String(), "\n")
	}
	return s
}
