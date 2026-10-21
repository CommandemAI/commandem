# The recipe gallery (public, searchable)

> **Superseded as a live page (2026-10-21):** `gallery/gallery.html` folded
> into the Commandem Marketplace storefront (`gallery/storefront.html`,
> `https://commandem.app/storefront`), which shows recipes alongside plugins
> and skills with a real preview per item (see
> `docs/design-marketplace-preview.md`). `gallery.html` itself now just
> redirects there. The **data contract** below (the recipe `.md` format, the
> PRF bundle) is unchanged and still the source of truth; only the dedicated
> recipe-only page is retired.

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
  TOML dependency commandem already has. All fields optional:
  - `tags` — free-form string array for search/filter.
  - `stack` — the primary tech (`go`, `astro`, `nextjs`, `html-css`, …);
    omitted for language-agnostic analysis recipes.
  - `level` — `beginner` | `intermediate` | `advanced`.
- **`--- … ---` (optional, equivalent) — YAML frontmatter**, the same
  facets (owner decision D1, 2026-10-13 -- see
  [recipe-format.md](recipe-format.md) for the full delimiter rule and the
  Norway-problem refusal). On the Go side (`internal/recipe`, the CLI's own
  parser) this is a full, strict YAML decode. The **gallery build's Python
  mirror** (`scripts/build-gallery.py`, used only for
  `gallery/community/*.md`) understands a narrower subset -- flat `key:
  value` scalars plus a flow or block `tags` list -- because this repo's
  Python tooling has no dependency-install step and pulling in a non-stdlib
  YAML library was rejected for that reason (see the module docstring at the
  top of `build-gallery.py` for the full reasoning). A community submission
  whose YAML stays inside that subset renders identically to the Go side; one
  that uses richer YAML (anchors, nested maps, folded scalars) still gets its
  frontmatter block correctly stripped (never leaked into the card), but the
  facets silently come back empty -- use `+++` TOML for anything beyond flat
  scalars and a simple tag list.
- **`<!-- … -->` (optional) — the one-line description.**
- **Body** — plain markdown with `{{placeholders}}`: `{{project}}` `{{cwd}}`
  `{{input}}`, the lazy git vars `{{diff}}` `{{staged}}` `{{status}}`
  `{{files}}`, and any `--var key=value`.

Both headers are optional and order-fixed (frontmatter, then description, then
body). A recipe with neither is just its body — the original, unchanged
contract, so every pre-frontmatter recipe still loads. Malformed frontmatter is
non-fatal in either encoding: the block is stripped (it never leaks into the
rendered prompt) and the recipe simply carries no facets.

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
make gallery        # -> dist/*.html + inlined catalog data and local assets
make site-verify    # -> build, checker fixtures, links, review and package checks
open dist/index.html   # the landing page; links to the recipe gallery
```

The builder uses the explicit page inventory in `scripts/site_content.py`,
including the landing, catalogs, handbook guides and references, Journal,
privacy, security and 404 page. Source and dist filenames match, so `.html`
cross-links work in both layouts, including direct `file://` preview.
`build-gallery.py` inlines recipe data into the gallery and marketplace data
into the storefront. Docs has task primers and local search; scripted
findability checks are available through `make docs-a11y`. Human task finding
and live screen-reader acceptance remain open under
[Mission 637](design-637-website-documentation-guides.md).

Before deployment, `make site-verify` also compares `dist/` with an isolated
build from tracked website inputs and a freshly compiled CLI's builtin recipe
export. Missing files, extra files, stale bytes and linked files fail the gate.
The check preserves the inspected output, including unexpected files: inspect
and resolve a failure rather than deleting unknown output automatically.
To inspect an already prepared package without rebuilding that package, run
`python3 scripts/verify_site_package.py --dist /path/to/package`.
This verifies local packaging; hosted cache behavior and deployment approval
remain separate.

> **Historical removal (2026-07), superseded by the current build:** the old
> interactive `playground.html` (a client-side
> recipe-templating demo + a JS port of the model-router) was dropped — it was
> a fragile toy next to the real library, and the site now focuses squarely on
> the recipes. The current builder includes a later playground simulation;
> neither that simulation nor the historical toy runs a real agent.

## Community recipes (`gallery/community/`)

The gallery is a growing database, not just the shipped library. A contributor
drops a recipe file at `gallery/community/<name>.md` (the same PRF recipe format
as builtins) and opens a PR; `build-gallery.py` parses it — its `.md` parser
mirrors `internal/recipe/recipe.go` (frontmatter in either `+++` TOML or `---`
YAML -- the latter via a narrow stdlib-only subset, see above -- then an
optional `<!-- description -->`, then the template) — tags it
`source: "community"`, and merges it into the index. The gallery shows a **community** badge; because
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
