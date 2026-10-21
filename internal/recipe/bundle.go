package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// The Commandem Recipe Format (PRF): a versioned, portable interchange format for
// recipes. `recipe export` writes a Bundle; `recipe import` reads one back,
// round-tripping without loss. See docs/recipe-format.md for the spec.
//
// There are two representations of the same thing:
//   - the RECIPE FILE (markdown: optional `+++ TOML +++` facets, optional
//     `<!-- description -->`, then the templated body) -- the canonical,
//     human-authored single unit; parse() reads it, ToMarkdown() writes it.
//   - the BUNDLE (this file's JSON) -- a versioned container of many recipes,
//     for machine interchange and the public gallery.

const (
	// BundleFormat is the self-identifying discriminator so an importer can
	// reject unrelated JSON instead of silently mis-parsing it.
	BundleFormat = "commandem.recipe.bundle"
	// LegacyBundleFormat is the pre-rename tag. ParseBundle still accepts it so
	// a bundle exported before the Polaris->Commandem rename imports cleanly
	// (round-trip back-compat); only new bundles carry BundleFormat.
	LegacyBundleFormat = "polaris.recipe.bundle"
	// BundleSchemaVersion bumps ONLY on a breaking change to the Bundle/Record
	// shape (a renamed or removed field); added optional fields are additive
	// and an importer tolerates a newer version. Same discipline as the
	// `commandem stream` schema.
	BundleSchemaVersion = 1
)

// Record is the portable form of a recipe: its intrinsic fields only. `builtin`
// (a local property -- was it shipped in this binary?) is deliberately excluded
// so a bundle carries a recipe's identity, not where it happened to live; an
// imported recipe always becomes a user recipe. `category` is included for the
// gallery's facets but re-derived from the name on import (never trusted from
// the wire).
type Record struct {
	Name        string   `json:"name"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category"`
	Tags        []string `json:"tags,omitempty"`
	Stack       string   `json:"stack,omitempty"`
	Level       string   `json:"level,omitempty"`
	Version     string   `json:"version,omitempty"`
	Template    string   `json:"template"`
	MCPServers  []string `json:"mcp_servers,omitempty"`
	Globs       []string `json:"globs,omitempty"`
}

// Bundle is a versioned container of recipes -- the on-the-wire interchange unit.
type Bundle struct {
	Format        string   `json:"format"`
	SchemaVersion int      `json:"schema_version"`
	Count         int      `json:"count"`
	Recipes       []Record `json:"recipes"`
}

func toRecord(r Recipe) Record {
	return Record{
		Name: r.Name, Title: r.Title, Description: r.Description, Category: r.Category,
		Tags: r.Tags, Stack: r.Stack, Level: r.Level, Version: r.Version,
		Template: r.Template, MCPServers: r.MCPServers, Globs: r.Globs,
	}
}

// ToRecipe rehydrates a portable record into a (user) Recipe. Category is
// re-derived from the name and Builtin is forced false -- an imported recipe is
// yours, never a builtin, whatever the wire claimed.
func (rec Record) ToRecipe() Recipe {
	return Recipe{
		Name:        rec.Name,
		Title:       rec.Title,
		Description: rec.Description,
		Category:    Category(rec.Name),
		Tags:        rec.Tags,
		Stack:       rec.Stack,
		Level:       rec.Level,
		Version:     rec.Version,
		Template:    strings.TrimRight(rec.Template, "\n") + "\n",
		Builtin:     false,
		MCPServers:  rec.MCPServers,
		Globs:       rec.Globs,
	}
}

// NewBundle builds a bundle from a set of recipes (e.g. LoadBuiltin's result).
func NewBundle(recipes []Recipe) Bundle {
	recs := make([]Record, len(recipes))
	for i, r := range recipes {
		recs[i] = toRecord(r)
	}
	return Bundle{
		Format:        BundleFormat,
		SchemaVersion: BundleSchemaVersion,
		Count:         len(recs),
		Recipes:       recs,
	}
}

// ParseBundle decodes and validates a bundle. It tolerates a NEWER
// schema_version (additive fields are ignored) but rejects JSON that isn't a
// commandem recipe bundle, so `recipe import` can't be pointed at an arbitrary
// file and silently do nothing.
func ParseBundle(data []byte) (Bundle, error) {
	var b Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return Bundle{}, fmt.Errorf("not a valid recipe bundle: %w", err)
	}
	if b.Format != BundleFormat && b.Format != LegacyBundleFormat {
		got := b.Format
		if got == "" {
			got = "<none>"
		}
		return Bundle{}, fmt.Errorf("not a commandem recipe bundle (format=%s, want %s)", got, BundleFormat)
	}
	if b.SchemaVersion < 1 {
		return Bundle{}, fmt.Errorf("unsupported bundle schema_version %d", b.SchemaVersion)
	}
	return b, nil
}

// ParseFile parses a single recipe markdown file into a (user) Recipe -- the
// single-file side of `recipe import`. name is the recipe name (the filename
// without .md).
func ParseFile(name, raw string) Recipe {
	return parse(name, raw, false)
}

// ToMarkdown renders a recipe back to its canonical on-disk form: optional
// `+++ TOML +++` facets, optional `<!-- description -->`, then the body. It is
// the inverse of parse -- parse(name, ToMarkdown(r)) round-trips the
// description, facets, and template -- which is what makes the format lossless
// through an export/import cycle.
func ToMarkdown(r Recipe) string {
	var b strings.Builder
	if r.Title != "" || len(r.Tags) > 0 || r.Stack != "" || r.Level != "" || r.Version != "" || len(r.MCPServers) > 0 || len(r.Globs) > 0 {
		b.WriteString("+++\n")
		if r.Title != "" {
			fmt.Fprintf(&b, "title   = %s\n", strconv.Quote(r.Title))
		}
		if len(r.Tags) > 0 {
			quoted := make([]string, len(r.Tags))
			for i, t := range r.Tags {
				quoted[i] = strconv.Quote(t)
			}
			fmt.Fprintf(&b, "tags    = [%s]\n", strings.Join(quoted, ", "))
		}
		if r.Stack != "" {
			fmt.Fprintf(&b, "stack   = %s\n", strconv.Quote(r.Stack))
		}
		if r.Level != "" {
			fmt.Fprintf(&b, "level   = %s\n", strconv.Quote(r.Level))
		}
		if r.Version != "" {
			fmt.Fprintf(&b, "version = %s\n", strconv.Quote(r.Version))
		}
		for _, facet := range []struct {
			name   string
			values []string
		}{{"mcp_servers", r.MCPServers}, {"globs", r.Globs}} {
			if len(facet.values) == 0 {
				continue
			}
			quoted := make([]string, len(facet.values))
			for i, value := range facet.values {
				quoted[i] = strconv.Quote(value)
			}
			fmt.Fprintf(&b, "%s = [%s]\n", facet.name, strings.Join(quoted, ", "))
		}
		b.WriteString("+++\n")
	}
	if r.Description != "" {
		fmt.Fprintf(&b, "<!-- %s -->\n", r.Description)
	}
	b.WriteString(strings.TrimRight(r.Template, "\n"))
	b.WriteString("\n")
	return b.String()
}

// Install writes an imported recipe into the user dir as canonical markdown. A
// name clash with an existing recipe FILE is skipped unless force (returns
// false, nil); a builtin of the same name is simply shadowed, as any user
// recipe would be. The name must be lower-kebab so it maps to a filename.
//
// A VERSIONED recipe (Version != "") instead flows through the per-version
// immutability path (version.go): a new version is frozen as an immutable
// snapshot and force is irrelevant, while re-installing an existing version
// with different content is REFUSED (bump the version). Unversioned recipes are
// unchanged -- the original overwrite semantics below.
func Install(r Recipe, force bool) (bool, error) {
	if !nameRe.MatchString(r.Name) {
		return false, fmt.Errorf("recipe name %q must be lower-case letters, digits, and dashes", r.Name)
	}
	if r.Version != "" {
		return installVersioned(r)
	}
	dir, err := userDir()
	if err != nil {
		return false, err
	}
	path := filepath.Join(dir, r.Name+".md")
	if !force {
		if _, err := os.Stat(path); err == nil {
			return false, nil
		}
	}
	if err := store.WriteAtomic(path, []byte(ToMarkdown(r)), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
