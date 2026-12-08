---
mission_id: m-d9904e45
---

# Marketplace preview: see it before you install it

Design, 2026-10-21. Mission `m-d9904e45`, "Marketplace you can preview before
you install".

## Causal chain

- **Trigger.** Owner, on the live storefront (https://commandem.ai/storefront):
  "the marketplace looks like garbage. no one wants to download anything they
  can't preview easily."
- **Evidence.** A coordinator review of a 1300px live render of the deployed
  page found: no real preview (a card is a monospace slug + type badge + a
  one-line description + hashtags; a recipe's actual prompt, a plugin's
  source/capabilities, and a skill's SKILL.md/eval cases are all invisible
  before install); titles are internal slugs (`commandem-clean`, `app-api`)
  rendered in monospace; badge clutter (PLUGIN/RECIPE/SKILL + starter +
  community + up to 3 `#tag` chips on every one of 38 identical tiles, no
  grouping or featured set); a safety-relevant plugin (`commandem-push-branch`,
  which pushes to `origin`) renders identically to a harmless one
  (`commandem-standup`); a duplicate older page (`gallery/gallery.html`,
  "Commandem Recipes") lists the same recipes in a second layout; and a
  permanent "Showing the bundled catalog. Checking community updates..."
  line that never resolves either way. Separately, the owner asked why the
  page's header doesn't match the rest of the site, and a follow-up render
  found the shared nav overflowing at 390px and the hero title running off
  screen on that one page.
- **Mechanism.** `gallery/storefront.html` already had a `<dialog>`-based
  detail view (opens on card click, shows the install command and the raw
  `body` text) from an earlier pass, but it stops at "show the raw text" --
  no highlighting, no capability framing, no rendered example, no deep link,
  no section grouping, and the card itself still led with the slug. Separately,
  the page carries a second, DEAD copy of nav CSS (`nav`, `nav .navwrap`, `nav
  a.link`, `nav .gh`, a `@media(max-width:640px)` block) left over from before
  the page adopted the shared `.site-nav` component in `site.css` (used by all
  40+ other pages, media breakpoint 700px). It targets classes (`.navwrap`,
  `.link`, `.gh`) that don't exist in the real markup, but the bare `nav{...}`
  tag-selector rules (`position: sticky`, a second `padding`/`gap`) still
  apply to the real `<nav class="site-nav">` element and fight the shared
  rules at a different breakpoint -- the overflow's proximate cause.
  `gallery/playground.html` carries the identical dead block (same
  `navwrap` string); flagged to the coordinator, not fixed here (shared-CSS
  authorship is `claude-sitecaptions`'s, and `playground.html` is out of this
  Mission's scope).
- **Change.** This document, then: (1) a `title` facet/field on recipes,
  plugins, and skills so a card leads with a human name; (2) a real preview
  for every kind, opened in place with a deep-linkable `#slug` URL; (3) a
  calmer grid grouped into a few named sections plus a small featured row;
  (4) an explicit, honest capability disclosure for plugins; (5) a real
  loading-status line; (6) `gallery/gallery.html` folded into the storefront;
  (7) the storefront header rebuilt to the shared breadcrumb/eyebrow/h1/lead
  pattern, and the dead nav CSS deleted so the shared nav's own (correct)
  responsive rules are the only ones in effect at 390px.
- **Confidence.** Grouping rule, capability wording, and the nav bug are
  verified against the real built output (see "Verification" in the lane
  report). The featured-row *choice* of items is a curatorial judgment call,
  not a measured claim.

## Information architecture

### Card (grid view)

Before: `h2` = slug in monospace, a row of badges (kind, category, community,
measured, verdict), a one-line description, then a row of up to 3 `#tag`
chips -- every card the same shape regardless of how much there is to say.

After, per card:

- **Title first** (human-readable, from the new `title` field; falls back to
  a humanized slug -- see "Title fallback" below), the slug demoted to a
  small, muted caption under it (`<span class="slug">`). The slug is still
  visible (it's the exact string `recipe run`/`plugins install`/`skills
  install` need) -- just no longer the loudest text on the card.
- **At most one kind badge + one source marker** (`community`, when it
  applies). Everything else -- tags, category, measured/verdict, eval-case
  count -- moves into the detail preview. A plugin that touches the network
  or writes files gets one small, quiet capability marker glyph next to its
  kind badge (not prose; see "Capability marker" below) -- enough to tell
  `commandem-push-branch` apart from `commandem-standup` at a glance without
  turning the grid back into a badge farm.
- Clicking (or `Enter`/`Space` on a focused card) opens the detail preview
  for that item. The whole card remains one `<button>` (unchanged), so
  keyboard/AT behavior carries over.

### Sections + featured row

38 same-shaped tiles with only a sidebar filter is the thing the owner
reacted to. The grid is grouped into a small, fixed set of named sections,
computed deterministically server-side (`build-gallery.py`'s `section_for`)
from fields every item already carries:

| Section | Rule |
|---|---|
| **Start a project** | recipe with `category == "starter"` (excluding `research-*`), plus the `frontend-design` skill |
| **Review & quality** | every other (non-starter) recipe, plus `causal-debugging` and `swiftui-render-doctrine` |
| **Fleet operations** | every plugin, plus the `commandem-fleet` skill |
| **Research** | any recipe whose name starts with `research-` (builtin `research-repro` and any community `research-*` submission) |

Recipes and plugins bucket by an existing field (category / kind); skills are
a small, explicit `SKILL_SECTION` map in `build-gallery.py` because there are
only four of them today -- naming each is clearer than inventing a tag
heuristic that could silently misfile a fifth. **Adding a new skill means
adding one line to that map** (a lint-by-reading gap, not a runtime one: an
unmapped skill still renders, just defaults to "Review & quality").

A small **Featured** row (`FEATURED` set in `build-gallery.py`, currently
`site-landing`, `review-diff`, `commandem-push-branch`, `commandem-fleet`) renders
above the sections as a few one-line quick-pick buttons that open the same
detail dialog. This is explicitly a curated "a few representative items so a
first visit isn't 38 cards," not a ranking or popularity claim -- the design
doc says so because the UI doesn't have room to.

A registry-merged item (fetched live from `POLARIS_RECIPE_REGISTRY`,
`mergeRegistry` in the existing JS) carries no `section` from the Python
build (it was never in `build-gallery.py`'s pass). The client computes the
same section rule in JS (`sectionFor`, a direct port of `section_for`) so a
live community submission still lands in a sensible bucket rather than a
silent "Uncategorized" pile.

### Title fallback

Every kind now carries an optional `title`:

- **Recipes** — a new `title` TOML/YAML frontmatter facet
  (`internal/recipe`, `docs/recipe-format.md`), additive and
  round-trip-safe (pinned by `TestRecipeTitleFacet`, extended into
  `TestToMarkdownRoundTrip`/`TestBundleRoundTrip` via `sameFacets`). Set on
  all 25 builtin recipes.
- **Skills** — a `title:` key in the SKILL.md YAML frontmatter, alongside
  `name`/`description`. Harmless to the agent loader (`internal/skill`'s
  `parseFrontmatter` only reads `name`/`description`; an unknown YAML key is
  ordinary frontmatter and ignored, the same tolerance every Claude-skill
  frontmatter extension relies on). Set on all 4 builtin skills -- partly
  because a naive slug-humanizer would mangle `swiftui-render-doctrine` into
  "Swiftui Render Doctrine" (losing the brand capitalization "SwiftUI");
  explicit titles get this right.
- **Plugins (`examples/plugins/*`)** — these are hand-dropped example
  scripts (copied straight to `~/.config/commandem/plugins/`, per their own
  README), not artifacts that went through the marketplace manifest pipeline
  (`internal/recipehub/plugin.go`'s `PluginManifest`). A real
  `+++ TOML +++` header would also break them: a shell script's interpreter
  line must be the literal first line of the file. So these use two new
  plain-comment conventions instead, placed right after the existing
  `# <name>: <description>` line (which is unaffected): `# title: <Human
  Title>` and `# capabilities: network=<bool> read_project=<bool>
  write_project=<bool> exec=<comma list> env=<comma list>`. Comments are
  inert to `bash`/`sh`/`zsh`, so this changes nothing about how the scripts
  install or run (verified with `bash -n` against all five after editing).
- **Anything without a title** (a community submission, or a future item
  someone forgets to title) falls back client-side to a humanized slug:
  split on `-`/`_`, title-case each word, with a tiny acronym exception list
  (`API`, `CLI`, `UI`, `ID`, `PR`, `SQL`) so the common cases don't read as
  "Api" / "Cli". This is **disclosed as a fallback, not a feature** -- an
  acronym-heavy or oddly-capitalized name (`research-ml` -> "Research Ml")
  still looks a little off; the fix for a real submission is adding a
  `title`, not teaching the humanizer every brand name in existence.

## The preview (detail dialog)

Opens in place (the existing native `<dialog>`, `showModal()`), gets a
stable, deep-linkable URL (`#<kind>-<name>`, e.g. `#recipe-site-landing`), and
closes on `Esc` or the close button, returning focus to the card that opened
it (tracked via a `lastTrigger` reference, since the native `<dialog>`
auto-focus-trap does not by itself know which element to return focus to).
Loading the page with a matching `#` hash opens that item's preview
immediately (so a link to one specific recipe/plugin/skill actually lands on
it, not just the grid).

Per-kind content, replacing the old "just the raw body text":

- **Recipe.** The full prompt template, rendered with `{{placeholder}}`
  tokens wrapped in a highlighted `<mark>` span (a plain regex pass over the
  escaped text -- no template engine, no eval). A second, explicitly labeled
  block directly under it, **"Example with sample project values,"** shows
  the SAME template with `{{project}}` / `{{cwd}}` / `{{input}}` / `{{diff}}`
  / `{{staged}}` / `{{status}}` / `{{files}}` substituted with clearly
  fictional sample values (`acme-api`, `/Users/you/Code/acme-api`, a sample
  diff hunk, ...) -- enough to show what a rendered prompt actually looks
  like without touching the visitor's real repo or shelling out to git from
  a static page. One-click copy of the install command (unchanged behavior,
  now also copies from the example block).
- **Plugin.** The manifest facts available for this kind (title, declared
  interpreter -- read off the script's own shebang line, `/bin/bash` etc. --
  and the capability box), then the full source with a small in-house shell
  syntax highlighter (comments, quoted strings, `$VAR`/`${VAR}`, `$(...)`
  command substitution, and a fixed keyword list -- a handful of regex
  passes over escaped text, not a real parser; "lightweight, in-house" per
  the task, matching the site's no-framework/no-CDN doctrine). The
  capability box uses the **exact same enforced-vs-declared wording** the
  CLI already prints (`cmd/commandem/pluginmarket.go`'s
  `printCapabilityBox`): `network` reads either "(ENFORCED: runs
  network-denied via sandbox)" or "(allowed; NOT confined)" depending on the
  declared value; every other row reads "(declared, not enforced)". **Safety
  disclosure, stated plainly in the dialog, not just in this doc:** every
  plugin shown here is one of the five hand-dropped `examples/plugins/*`
  scripts -- it never went through the marketplace moderation queue, the
  manifest schema, the publish-token system, or the deny-network sandbox
  documented in `docs/plugin-security.md`. So even `network: false` here
  means only "the catalog's own comment says so," never "the runtime
  enforces it" -- that enforcement exists only for a plugin actually
  installed off the moderated registry rail. The dialog hint text says this
  explicitly rather than borrowing the marketplace's "enforced" language for
  a script that was never run through that pipeline. A community/registry
  plugin (fetched live, `sourceUnavailable: true`) keeps its prior
  "inspect before installing, no source review certified" hint unchanged.
- **Skill.** The description, rendered prominently, then **its eval cases**
  (if `eval.toml` exists) as a short list of prompt -> "must mention: ..."
  pairs -- not just the "◆ measurable · N cases" count the card already
  carries, but what those cases actually check, so "measured, not piled" is
  inspectable, not just asserted. The SKILL.md body follows in the existing
  `<pre>` block. A community/registry skill (no source, carries only a
  measured `verdict`) keeps its existing hint.

## Loading status line

Before: a permanent, never-updated `<p id="catalog-status">` reading
"Showing the bundled catalog. Checking community updates..." -- a lie by
omission once the fetch (which may never even fire, or may fail) settles one
way or the other. After: the element is empty/hidden by default (the baked
catalog is already on screen, nothing to report), and only shows text WHILE
an actual community-registry fetch is in flight ("Checking for community
updates..."), clearing to nothing on success (new items simply appear) or to
a short, dismissable "Community catalog unavailable; showing the bundled set"
on failure/timeout. `role="status"` is kept so a screen reader hears the
transition, but only when there is one.

## `gallery/gallery.html`

`scripts/verify-site.py`'s `REQUIRED` set and `test/e2e/site_launch_inventory_test.go`
both expect `gallery.html` to exist in `dist/`, and `scripts/site_content.py`'s
`LEGACY_PAGES` includes it in the sitemap -- so it cannot simply be deleted.
Folded by replacing its content with a minimal, self-contained redirect page
(meta-refresh + a visible "This page moved" link + `rel=canonical` pointing
at `/storefront`), the same treatment a retired URL gets anywhere else on the
web, plus a `/gallery  /storefront  301` rule added to `gallery/_redirects`
(ahead of the existing catch-all) so the clean URL redirects too.
`gallery/community/README.md`'s "see it in the gallery" / `open
dist/gallery.html` references are updated to point at the storefront, since
that's where a contributor's recipe now actually shows up.

## What did not change

- The underlying data sources (`dist/recipes.json`, the Go `recipe export`
  CLI, `examples/plugins/*`'s actual behavior, `internal/skill/builtin/*`'s
  actual content) are unchanged except for the additive `title` fields and
  plugin comment lines above -- nothing a script or an agent depends on
  moved or renamed.
- The per-kind trust model is unchanged: a recipe still renders+dispatches,
  a plugin still installs+runs (sandboxed only via the real marketplace
  rail, never via this catalog), a skill is still written into
  `.claude/skills`. The preview makes the EXISTING boundaries visible; it
  does not loosen or tighten any of them.
- `gallery/site.css` / `gallery/content.css` (shared, owned by a concurrent
  lane) are untouched. Every new rule lives in `storefront.html`'s own
  scoped `<style>` block.
