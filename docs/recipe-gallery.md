# The recipe gallery (public, searchable)

Commandem ships a **recipe library**: named, parameterized prompt templates you
apply to a project (`commandem recipe`). The library is a first-class feature and
the source for a **public, searchable gallery** — a browsable database of the
shipped recipes (analysis prompts + build-a-project starter blueprints).

This doc is the data contract between the CLI (the source of truth) and any
front-end that renders the gallery. The gallery site itself is static-first and
consumes a generated JSON index; commandem never hosts it.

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
  TOML dependency commandem already has (no YAML). All fields optional:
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
commandem recipe export --json      # -> the versioned index on stdout
make recipes-index                # -> writes dist/recipes.json
```

`recipe export` emits a **Commandem Recipe Format (PRF) bundle** — the versioned,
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
discipline as the `commandem stream` schema. The full `template` is included so
the gallery can preview it and full-text search over the prompt.

## The gallery site

The gallery is `gallery/gallery.html` — a single self-contained static file with
**no framework and no external dependency**, dogfooding the very quality bar the
recipes preach (static-first, minimal deps, design tokens, a11y AA, light +
dark). It provides:

- **Search** — full-text over `name` + `description` + `tags` + `template`.
- **Facets** — toggle chips for `category` / `level` / `stack` (derived from the
  data).
- **Detail** — click a recipe for its full template, a copy button, and a
  ready-to-run `commandem recipe run <name> <project>` command (starters include a
  `"<brief>"` slot).

Build it with:

```bash
make gallery        # -> dist/{index,gallery,playground}.html + dist/recipes.json
open dist/index.html   # the landing page; links to the gallery + playground
```

The site is three self-contained pages whose source and dist filenames match,
so cross-links work in both layouts: `index.html` (the landing / front door,
static — no recipe data), `gallery.html` (this searchable gallery), and
`playground.html` (the interactive demos). `build-gallery.py` inlines the recipe
data into the last two.

## The playground (`gallery/playground.html`)

A sibling page, same self-contained no-framework doctrine, with two 100%
client-side demos (no server, no tokens):

- **Recipe playground** — pick a recipe, type a brief, and watch the
  `{{placeholders}}` render live, exactly like `commandem recipe run`. The git
  vars (`{{diff}}`/`{{status}}`/`{{files}}`) show a sample; the page is honest
  that Commandem fills them from the real repo's git server-side (the
  project-context rendering a static library can't do).
- **Route explainer** — a faithful JS port of `internal/llm` `EstimateComplexity`
  + the `Route` policy: paste a task and see its complexity tier and which model
  tier it routes to (with the "lean on local" promotion). The port is verified
  byte-identical to the Go scorer against `complexity_test.go`'s cases; keep the
  two in sync (the Go source is the oracle).

`make gallery` inlines the recipe data into both pages; both fall back to
`fetch('./recipes.json')`. The route explainer needs no data, so it works even
un-built.

## Community recipes (`gallery/community/`)

The gallery is a growing database, not just the shipped library. A contributor
drops a recipe file at `gallery/community/<name>.md` (the same PRF recipe format
as builtins) and opens a PR; `build-gallery.py` parses it — its `.md` parser
mirrors `internal/recipe/recipe.go` (frontmatter, then an optional
`<!-- description -->`, then the template) — tags it `source: "community"`, and
merges it into the index. The gallery shows a **community** badge; because
`recipe import` is file-only (no URL fetch), a community card's command is the
import form (`commandem recipe import <name>.md`) with a hint to save the template
first. A community name can't shadow a builtin (the build skips it), and
`recipe export` stays builtin-only, so a user's private recipes never leak into
a published index. See `gallery/community/README.md` for the contributor rules;
validate a submission locally with `commandem recipe import gallery/community/<name>.md`.

`make gallery` runs `recipe export`, then `scripts/build-gallery.py` merges
community recipes and inlines the combined bundle into the pages (XSS-safe `</`
escaping). The result is files you can open directly (works from `file://`) or
host anywhere (GitHub Pages, an S3 bucket, ...). The pages also fall back to
`fetch('./recipes.json')` (which the build rewrites with the merged set) when the
inline placeholder isn't filled, so a dev can serve the dir during iteration.
`dist/` is gitignored — the gallery build owns the generated artifacts.
