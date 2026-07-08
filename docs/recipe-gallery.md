# The recipe gallery (public, searchable)

Polaris ships a **recipe library**: named, parameterized prompt templates you
apply to a project (`polaris recipe`). The library is a first-class feature and
the source for a **public, searchable gallery** — a browsable database of the
shipped recipes (analysis prompts + build-a-project starter blueprints).

This doc is the data contract between the CLI (the source of truth) and any
front-end that renders the gallery. The gallery site itself is static-first and
consumes a generated JSON index; polaris never hosts it.

## The recipe file format

A recipe is one markdown file, `<name>.md`. Two optional headers, then the
template body:

```markdown
+++
tags  = ["web", "app", "dashboard", "auth"]
stack = "nextjs"
level = "advanced"
+++
<!-- One-line description shown in `recipe ls` and the gallery card. -->
Build a production-quality APP DASHBOARD for **{{project}}** (`{{cwd}}`).
...
```

- **`+++ … +++` (optional) — TOML frontmatter**, the gallery facets. Reuses the
  TOML dependency polaris already has (no YAML). All fields optional:
  - `tags` — free-form string array for search/filter.
  - `stack` — the primary tech (`go`, `astro`, `nextjs`, `html-css`, …);
    omitted for language-agnostic analysis recipes.
  - `level` — `beginner` | `intermediate` | `advanced`.
- **`<!-- … -->` (optional) — the one-line description.**
- **Body** — plain markdown with `{{placeholders}}`: `{{project}}` `{{cwd}}`
  `{{input}}`, the lazy git vars `{{diff}}` `{{staged}}` `{{status}}`
  `{{files}}`, and any `--var key=value`.

Both headers are optional and order-fixed (frontmatter, then description, then
body). A recipe with neither is just its body — the original, unchanged
contract, so every pre-frontmatter recipe still loads. Malformed frontmatter is
non-fatal: the block is stripped (it never leaks into the rendered prompt) and
the recipe simply carries no facets.

**Category is derived, not stored:** a `site-*` / `app-*` name is a `starter`
blueprint; everything else is an `analysis` recipe. That prefix rule lives in
exactly one place (`recipe.Category`).

## The gallery index (`recipe export`)

```bash
polaris recipe export --json      # -> the versioned index on stdout
make recipes-index                # -> writes dist/recipes.json
```

`recipe export` emits a **Polaris Recipe Format (PRF) bundle** — the versioned,
self-identifying interchange format ([full spec](recipe-format.md)) — of the
**builtin (shipped) library only**, so a published index can't leak a user's
private local recipes. Shape:

```json
{
  "format": "polaris.recipe.bundle",
  "schema_version": 1,
  "count": 15,
  "recipes": [
    {
      "name": "site-dashboard",
      "description": "Starter: an authenticated SaaS-style dashboard ...",
      "category": "starter",
      "tags": ["web", "app", "dashboard", "auth"],
      "stack": "nextjs",
      "level": "advanced",
      "template": "Build a production-quality APP DASHBOARD ..."
    }
  ]
}
```

The same bundle is what `recipe import` reads back (round-trippable), so the
gallery is a window onto a portable format, not a one-way dump. `schema_version`
bumps only on a breaking change; added optional fields are additive — the same
discipline as the `polaris stream` schema. The full `template` is included so
the gallery can preview it and full-text search over the prompt.

## Building the gallery site

The gallery is a static searchable catalog, so build it with our own
`site-docs` blueprint and a client-side search index (Pagefind or a small
prebuilt JSON index) over `dist/recipes.json`:

- **Facets** from `category` / `stack` / `level` / `tags`.
- **Full-text** over `name` + `description` + `template`.
- **Per-recipe page** rendering the template with a `polaris recipe run <name>
  <project> "<brief>"` copy button.

Regenerate the index from source whenever the builtin recipes change
(`make recipes-index`); `dist/` is gitignored, so the gallery build owns the
generated artifact.
