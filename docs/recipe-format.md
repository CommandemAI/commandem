# Commandem Recipe Format (PRF) v1

PRF is the portable interchange format for Commandem recipes: a versioned,
self-identifying, **round-trippable** contract so a recipe can be exported,
shared as a file, and imported back without loss.

This is deliberately **not** a bid to be an industry standard — the prompt-
template space already has [MCP prompts](https://modelcontextprotocol.io/specification/2025-06-18/server/prompts)
(the wire/interop layer), [Dotprompt](https://github.com/google/dotprompt) (a
file format), and [fabric](https://github.com/danielmiessler/fabric) (a
community corpus). PRF is just Commandem's own contract, defined properly and
designed with adapters (see [Interop](#interop)) so it converges with those
rather than siloing.

## Two representations

The same recipe has two forms; they convert losslessly.

### 1. The recipe file (canonical, human-authored)

One markdown file, `<name>.md`. Optional headers, then the body:

```markdown
+++
title = "SaaS Dashboard"
tags  = ["web", "app", "dashboard", "auth"]
stack = "nextjs"
level = "advanced"
+++
<!-- One-line description. -->
Build a production-quality APP DASHBOARD for **{{project}}** (`{{cwd}}`).
...
```

- **`+++ … +++` (optional) — TOML frontmatter**, the facets. All fields
  optional: `title` (a human-readable display name, distinct from the
  lower-kebab `name`/filename a `recipe run <name>` invocation keys on --
  the Commandem Marketplace storefront shows this prominently with the slug
  demoted small, docs/design-marketplace-preview.md; a recipe with no
  `title` falls back to a humanized form of its name), `tags` (string
  array), `stack` (primary tech), `level`
  (`beginner`|`intermediate`|`advanced`). Reuses the TOML dependency commandem
  already has.
- **`--- … ---` (optional, equivalent) — YAML frontmatter**, the same
  facets. Added by owner decision D1 (2026-10-13,
  [design-agent-builder.md](design-agent-builder.md) section 1.1): recipes
  and plugins accept the Claude skill / agent convention's `---` delimiter
  alongside the original Hugo-style `+++`, decoding into the exact same
  fields -- so a recipe authored for a different marketplace's skill/agent
  convention is accepted as written, and a recipe that wants Dotprompt-style
  frontmatter (see [Interop](#interop)) no longer needs an adapter to get
  past the header. `commandem recipe export`'s PRF bundle keeps writing
  `+++` TOML for commandem's own output -- this is an IMPORT-side widening,
  not a format change to what commandem produces. Decoding is strict
  (`internal/frontmatter`, mirroring `internal/agentdef/codec.go`'s scalar
  typing): an unquoted `yes`/`no`/`on`/`off`/`true`/`false`/`null` or a bare
  number where a string is expected (the "Norway problem" -- YAML's
  `no` silently parses as boolean `false`) is refused rather than coerced;
  quote the value (`stack: "no"`) to use it literally.
- **`<!-- … -->` (optional) — the one-line description.**
- **Body** — markdown with `{{placeholders}}` (see [Variables](#variables)).

Both headers are optional and order-fixed (frontmatter, then description, then
body). Absent = a plain body, the original pre-PRF contract, so every old
recipe still loads. Malformed frontmatter is non-fatal IN EITHER ENCODING:
the block is stripped (so it never leaks into the rendered prompt) and the
recipe just carries no facets -- including a YAML block refused for the
Norway problem above, which reads as "malformed" the same way invalid TOML
does.

**Delimiter rule, exactly.** Only the VERY FIRST bytes of the file are ever
checked for a frontmatter opener (`+++` or `---`, each alone on its own
line), and the match (if any) is made exactly once, against the whole raw
file, before the body is known. A recipe body or a plugin script that itself
opens a later line with `---` (a shell heredoc marker, a markdown horizontal
rule used mid-document) is therefore never mistaken for a second frontmatter
block -- nothing re-scans the body once the one leading block is stripped.
The inherent limit this does NOT remove: a document that legitimately OPENS
with a markdown thematic break (`---` as literally its first line) and later
repeats a standalone `---` elsewhere is the same ambiguity Jekyll and Hugo
accept with this exact convention. A document that opens with a single,
unmatched `---` (no second standalone `---` line anywhere) is safe -- the
regex simply does not match, and the whole file passes through unchanged.
When in doubt, use `+++` for a recipe whose body needs to open with a literal
horizontal rule.

`Category` (`starter` for a `site-*`/`app-*` name, else `analysis`) is
**derived from the name**, never stored in the file.

### 2. The bundle (machine interchange)

A versioned JSON container of many recipes — what `recipe export` writes and
`recipe import` reads:

```json
{
  "format": "polaris.recipe.bundle",
  "schema_version": 1,
  "count": 15,
  "recipes": [
    {
      "name": "site-dashboard",
      "title": "SaaS Dashboard",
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

- **`format`** — the fixed discriminator `polaris.recipe.bundle`. An importer
  **rejects** JSON without it rather than silently mis-parsing, so `recipe
  import` can't be pointed at an arbitrary file and quietly do nothing.
- **`schema_version`** — bumps ONLY on a breaking change to the shape (a
  renamed/removed field); added optional fields are additive and an importer
  tolerates a newer version. Same rule as the `commandem stream` schema.
- **`recipes[]`** — the portable `Record`: intrinsic fields only. `builtin` is
  deliberately **excluded** (it's a local property — was it shipped in this
  binary?); an imported recipe always becomes a user recipe. `category` is
  included for the gallery's facets but **re-derived from the name on import**,
  never trusted from the wire. The full `template` is included so the gallery
  can preview and full-text-search the prompt.

## Round-trip guarantee

`parse(name, ToMarkdown(r))` yields the same recipe (description, facets,
template); a bundle survives `export → JSON → import` unchanged. Both are
pinned by tests (`TestToMarkdownRoundTrip`, `TestBundleRoundTrip`). `builtin` is
the one field that does not round-trip, by design — it describes provenance,
not identity.

## Variables

Rendered by `recipe run` / `Render`:

| Placeholder | Value |
|---|---|
| `{{project}}` `{{cwd}}` | the target project's name and working dir |
| `{{input}}` | free-text from the command line |
| `{{diff}}` `{{staged}}` `{{status}}` `{{files}}` | lazily-computed git context (only if referenced) |
| `{{anything-else}}` | a `--var key=value`, else empty |

## CLI

```bash
commandem recipe export --json          # -> a PRF bundle (builtin-only) on stdout
make recipes-index                    # -> dist/recipes.json (gallery index)
commandem recipe import bundle.json      # install every recipe in a bundle
commandem recipe import shared.md        # install a single recipe file
commandem recipe import x.json --force   # overwrite existing recipes of the same name
```

`export` is **builtin-only** on purpose — it publishes the canonical shipped
corpus, never your private local recipes. `import` installs into your user
recipe dir; a name clash is skipped unless `--force`, and an imported recipe
shadows a same-named builtin (removing it restores the builtin).

## Interop

PRF stays a superset-with-adapters, not a walled garden. The mapping to the
neighbouring formats (import adapters are the natural next rung):

| Format | Their unit | Maps to PRF as |
|---|---|---|
| **fabric** pattern | a dir with `system.md` (+ `user.md`) | `name` = dir name; `template` = the pattern body; `category` = `analysis` |
| **Dotprompt** `.prompt` | YAML frontmatter + Handlebars | frontmatter `→` facets (`stack`/`level` where present); `{{var}}` Handlebars `≈` our `{{var}}`; body `→` template |
| **MCP prompt** | `prompts/get` with `arguments` | **shipped** -- every recipe is exposed over `commandem mcp` as a prompt; `project`/`input` are the arguments, and `{{cwd}}`/git context is filled server-side |

The MCP-prompts direction is the highest-leverage interop, and it ships (phase
33): `commandem mcp` advertises the `prompts` capability and exposes every recipe
(builtins + your own) via `prompts/list` + `prompts/get`, so each becomes a
native slash command in any MCP client (Claude Desktop, Claude Code, ...). The
`project` argument is resolved to a real working dir, so the recipe's
`{{diff}}`/`{{status}}`/`{{files}}` render against the ACTUAL repo -- a
project-context-aware prompt a context-free format cannot produce. That's
adopting the standard that has gravity rather than competing with it.
