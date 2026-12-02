#!/usr/bin/env python3
"""Build the static Commandem site into dist/ from the gallery/ templates.

Invoked by `make gallery`, which first writes dist/recipes.json via
`commandem recipe export --json` (builtins only -- a user's private recipes never
leak into a published index). This script then:

  1. Tags the exported builtins with source="builtin".
  2. Parses community submissions in gallery/community/*.md (same PRF recipe
     format as builtins), tags them source="community", and merges them in --
     unless a name shadows a builtin (skipped). This is the community half of
     the searchable gallery: contributors PR a .md file, it shows up here.
  3. Rewrites dist/recipes.json (the served fetch-fallback) with the merged set.
  4. Inlines that data into the self-contained catalog pages (no server, no deps):
       index.html      landing (no recipe data; the token-replace is a no-op)
       gallery.html    searchable recipe gallery
     Source and dist filenames match, so cross-page links work in both layouts.

The .md parser mirrors internal/recipe/recipe.go (frontmatter, then an optional
<!-- description --> comment, then the template body); keep the two in sync.

Frontmatter accepts `+++ TOML +++` (tomllib, a full/correct parser) OR
`--- YAML ---` (owner decision D1, 2026-10-13: docs/design-agent-builder.md
section 1.1). The YAML side is DELIBERATELY NARROW: Python has no stdlib YAML
parser, and this repo's Python tooling has no dependency-install step (no
requirements.txt, nothing pip-installed before `make gallery` runs), so a
PyYAML import would silently break on any machine that hasn't happened to
install it -- unlike the Go side (internal/frontmatter), which can lean on
go.yaml.in/yaml/v3, already a committed module dependency. The chosen option
is: implement only the flat key:value + simple list subset recipes actually
use (tags/stack/level/version), the same narrow-regex approach parse_skill()
below already takes for a skill's name/description frontmatter -- NOT "make
the Go side refuse anything outside the subset", because there is no Go
validation step in this pipeline to refuse through: gallery/community/*.md
is parsed ONLY by this script, never by the commandem binary. The safety net
is structural instead: the front-matter SPAN is found by a literal delimiter
regex (YAML_FM_RE), independent of whether the content between the
delimiters is understood, so a community recipe using YAML features this
narrow parser cannot read (anchors, nested maps, folded scalars for these
fields) still gets its block correctly stripped and its facets simply come
back empty -- the exact "malformed is non-fatal, still stripped" contract
already in place for TOML, never a crash and never leaked frontmatter text.
A contributor who needs richer YAML should use `+++ TOML +++` instead; this
is documented in docs/recipe-format.md.
"""
import json
import os
import pathlib
import re
import sys
import tomllib
from site_content import BEACON_TAG, clean_links, pages, feed, sitemap, clean_route_headers, RESEARCH_ASSETS, apply_launch_state, PUBLIC_SITE_TOKENS, PUBLIC_RELEASE_LIVE, live_gate
from site_styles import version_stylesheets, version_scripts
from site_screenshots import screenshot_urls, version_screenshots, copy_screenshots

root = pathlib.Path(__file__).resolve().parent.parent

# Regenerate the known-issues page and docs block from docs/known-issues.json
# so the site always carries the current list. The isolated package build copies
# only a fixed input list; when the generator or its JSON is not in the copy, say
# so and use the committed gallery/known-issues.html (scripts/test_known_issues.py
# fails if that page is stale, so the committed page is never silently old).
import subprocess
_ki = [root / "scripts" / "known_issues.py", root / "docs" / "known-issues.json", root / "docs" / "known-limitations.md"]
if all(p.is_file() for p in _ki):
    subprocess.run([sys.executable, str(_ki[0]), "--write"], check=True)
else:
    print("known-issues: generator inputs not present in this tree; skipped regeneration, "
          "using the committed gallery/known-issues.html", file=sys.stderr)

# --- .md recipe parser (mirrors internal/recipe/recipe.go) -----------------
FM_RE = re.compile(r"\+\+\+[ \t]*\n(.*?)\n\+\+\+[ \t]*\n", re.S)
YAML_FM_RE = re.compile(r"---[ \t]*\n(.*?)\n---[ \t]*\n", re.S)
DESC_RE = re.compile(r"<!--\s*(.*?)\s*-->\s*\n")

# The narrow YAML scalar subset: a bare unquoted yes/no/on/off/true/false/null
# or a bare number is treated as NOT a recognized string value (the Norway
# problem the Go side's frontmatter.DecodeYAML refuses outright) -- here that
# just means the field is left unset rather than wrongly set to the literal
# "no"/"yes"/etc, matching the non-fatal/no-facet outcome a refusal produces
# on the Go side.
_YAML_SCALAR_AMBIGUOUS = {"y", "yes", "n", "no", "on", "off", "true", "false", "null", "~"}
_YAML_NUMERIC = re.compile(r"^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$")


def _yaml_scalar(raw):
    """Best-effort decode of one bare or quoted YAML scalar into a str, or
    None when it is ambiguous/unrecognized. Quoting always disambiguates."""
    raw = raw.strip()
    if len(raw) >= 2 and raw[0] == raw[-1] and raw[0] in "\"'":
        return raw[1:-1]
    if not raw or raw.lower() in _YAML_SCALAR_AMBIGUOUS or _YAML_NUMERIC.match(raw):
        return None
    return raw


def _parse_yaml_frontmatter(block):
    """Best-effort extraction of tags/stack/level/version from the narrow
    YAML front-matter subset recipes use: flat `key: value` scalar lines, and
    `tags` as either a `[a, b]` flow sequence or a `- item` block sequence.
    Returns a dict holding only the keys it understood -- anything else
    (anchors, nested maps, multi-line folded scalars) is silently skipped,
    never raising, matching the "malformed is non-fatal" contract."""
    fm = {}
    lines = block.splitlines()
    i = 0
    while i < len(lines):
        m = re.match(r"([A-Za-z0-9_]+):[ \t]*(.*)$", lines[i])
        if not m:
            i += 1
            continue
        key, rest = m.group(1), m.group(2).strip()
        if key not in ("title", "tags", "stack", "level", "version"):
            i += 1
            continue
        if key == "tags":
            items = []
            if rest.startswith("[") and rest.endswith("]"):
                items = [v.strip().strip("\"'") for v in rest[1:-1].split(",") if v.strip()]
                i += 1
            elif rest == "":
                i += 1
                while i < len(lines):
                    bm = re.match(r"[ \t]*-\s*(.+)$", lines[i])
                    if not bm:
                        break
                    items.append(bm.group(1).strip().strip("\"'"))
                    i += 1
            else:
                i += 1  # not a sequence this narrow parser understands
            if items:
                fm["tags"] = items
            continue
        val = _yaml_scalar(rest)
        if val is not None:
            fm[key] = val
        i += 1
    return fm


def category(name):
    # Mirrors recipe.Category / starterPrefixes: the build-a-new-project
    # blueprints carry a site-/app-/research-/workspace- prefix. Match Go.
    return "starter" if name.startswith(("site-", "app-", "research-", "workspace-")) else "analysis"


def parse_recipe_md(name, raw):
    r = {"name": name, "category": category(name), "source": "community"}
    fm = None
    m = FM_RE.match(raw)
    if m:
        try:  # malformed TOML is non-fatal -- still strip it, carry no facets
            fm = tomllib.loads(m.group(1))
        except Exception:
            fm = None
        raw = raw[m.end():]
    else:
        ym = YAML_FM_RE.match(raw)
        if ym:
            fm = _parse_yaml_frontmatter(ym.group(1))  # never raises
            raw = raw[ym.end():]
    if fm:
        if fm.get("title"):
            r["title"] = fm["title"]
        if fm.get("tags"):
            r["tags"] = fm["tags"]
        if fm.get("stack"):
            r["stack"] = fm["stack"]
        if fm.get("level"):
            r["level"] = fm["level"]
    dm = DESC_RE.match(raw)
    if dm:
        r["description"] = dm.group(1)
        raw = raw[dm.end():]
    r["template"] = raw.rstrip("\n") + "\n"
    return r


# --- plugin + skill parsers (for the unified storefront) -------------------
# Keyword -> tag derivation, so plugins/skills (which carry no explicit tags)
# still get topic tags on their cards. Small, deterministic, and honest -- it
# only tags what the text actually mentions.
_TAG_KW = {
    "git": "git", "push": "git", "branch": "git", "commit": "git",
    "deploy": "deploy", "pr ": "github", "pull request": "github",
    "lint": "lint", "clean": "cleanup", "standup": "reporting",
    "test": "testing", "review": "review", "audit": "audit",
    "security": "security", "error": "reliability", "fleet": "fleet",
    "status": "fleet", "recall": "memory", "conduct": "orchestration",
    "orchestrat": "orchestration", "debug": "debugging", "reproduce": "debugging",
    "freeze": "performance", "swiftui": "swiftui", "render": "performance",
    "scroll": "performance", "macos": "macos",
}


def derive_tags(text):
    t = (text or "").lower()
    out = []
    for kw, tag in _TAG_KW.items():
        if kw in t and tag not in out:
            out.append(tag)
    return out[:3]


# Plugins are single-file executables; the human-readable summary lives in the
# first "# <name>: <description>" header comment (see examples/plugins/*).
# These are HAND-DROPPED example scripts (the examples/plugins/README.md
# install path: copy to ~/.config/commandem/plugins/, chmod +x) -- NOT
# artifacts that went through the marketplace moderation/manifest pipeline
# in internal/recipehub/plugin.go, so they carry no real `+++ TOML +++`
# PluginManifest (that would also break their shebang-must-be-first-line
# contract). Two OPTIONAL plain-comment conventions give the storefront a
# human title and a disclosed, best-effort capability summary without
# touching how the script actually runs:
#   # title: <Human Title>
#   # capabilities: network=<bool> read_project=<bool> write_project=<bool>
#       exec=<comma list> env=<comma list>
# Unlike a real PluginManifest (internal/recipehub/plugin.go), nothing here
# is enforced by any sandbox -- see docs/plugin-security.md's distinction
# between a marketplace-rail plugin (network=false is runtime-ENFORCED) and
# a hand-dropped script (runs unconfined). The storefront detail dialog
# must say so explicitly (docs/design-marketplace-preview.md's safety
# disclosure), never borrow the marketplace's "enforced" wording for these.
_PLUGIN_TITLE_RE = re.compile(r"^#\s*title:\s*(.+)$")
_PLUGIN_CAPS_RE = re.compile(r"^#\s*capabilities:\s*(.+)$")


def sentence_case(text):
    """Sentence-cases a one-line description for display: capitalize the
    first letter, ensure a trailing period. The plugin header-comment
    convention (`# name: lowercase, no period`) is a code-comment habit, not
    prose; this is the "plain language pass" fix (owner polish review,
    2026-10-21) applied uniformly rather than hand-edited per plugin."""
    text = (text or "").strip()
    if not text:
        return text
    text = text[0].upper() + text[1:]
    if text[-1] not in ".!?":
        text += "."
    return text


def _parse_plugin_caps(line):
    caps = {}
    for tok in line.split():
        if "=" not in tok:
            continue
        key, val = tok.split("=", 1)
        if val.lower() in ("true", "false"):
            caps[key] = val.lower() == "true"
        else:
            caps[key] = [v for v in val.split(",") if v]
    return caps


def example_plugin_install(name):
    """The install line for a hand-dropped example plugin. These scripts are
    NOT published in the marketplace registry, so `commandem plugins install
    <name>` answers 404; the working path is the README's copy + chmod from a
    checkout of examples/plugins."""
    dest = "~/.config/commandem/plugins/" + name
    return "cp examples/plugins/" + name + " " + dest + " && chmod +x " + dest


def parse_plugin(path):
    raw = path.read_text()
    name = path.name
    desc, title, caps = "", "", {}
    lines = raw.splitlines()
    interpreter = lines[0][2:].strip() if lines and lines[0].startswith("#!") else ""
    for line in lines[:12]:
        m = re.match(r"#\s*" + re.escape(name) + r":\s*(.+)", line)
        if m and not desc:
            desc = sentence_case(m.group(1).strip())
            continue
        tm = _PLUGIN_TITLE_RE.match(line)
        if tm:
            title = tm.group(1).strip()
            continue
        cm = _PLUGIN_CAPS_RE.match(line)
        if cm:
            caps = _parse_plugin_caps(cm.group(1))
    out = {
        "kind": "plugin", "name": name, "description": desc, "source": "builtin",
        "install": example_plugin_install(name),
        "tags": derive_tags(name + " " + desc),
        # A plugin is CODE the human reviews before install -- show the source.
        "body": raw.rstrip("\n") + "\n",
        "interpreter": interpreter,
        "capabilities": caps,
        "example_plugin": True,  # hand-dropped, not moderated or sandboxed
    }
    if title:
        out["title"] = title
    return out


# Skills are `.claude/skills/<name>/SKILL.md` capability packages with a YAML
# frontmatter (name + description). We only need those two fields; parse them
# narrowly rather than pull in a YAML dep (stdlib-first, like the Go side).
def parse_skill(md_path):
    raw = md_path.read_text()
    name = md_path.parent.name
    desc, title = "", ""
    fm = re.match(r"---[ \t]*\n(.*?)\n---[ \t]*\n", raw, re.S)
    body = raw
    if fm:
        block, body = fm.group(1), raw[fm.end():]
        lines = block.splitlines()
        for i, ln in enumerate(lines):
            nm = re.match(r"name:\s*(.+)", ln)
            if nm:
                name = nm.group(1).strip().strip("\"'")
            tm = re.match(r"title:\s*(.+)", ln)
            if tm:
                title = tm.group(1).strip().strip("\"'")
            dm = re.match(r"description:\s*(.*)", ln)
            if dm:
                val = dm.group(1).strip()
                if val in (">", ">-", "|", "|-"):  # folded/literal block scalar
                    parts = []
                    for cont in lines[i + 1:]:
                        if cont and not cont[0].isspace():
                            break
                        parts.append(cont.strip())
                    desc = " ".join(p for p in parts if p).strip()
                else:
                    desc = val.strip("\"'")
    out = {
        "kind": "skill", "name": name, "description": desc, "source": "builtin",
        "install": "commandem skills install " + name,
        "tags": derive_tags(name + " " + desc),
        "body": body.strip("\n") + "\n",
    }
    if title:
        out["title"] = title
    # The MEASURED-database entry gate: a skill with an eval.toml declares
    # deterministic [[case]]s and can be scored (commandem measure --skill).
    # Surface the actual cases (prompt + what a pass requires), not just a
    # count, so the storefront preview can show what "measurable" means
    # concretely -- the visible half of "measured, not piled".
    ev = md_path.parent / "eval.toml"
    if ev.is_file():
        try:
            cases = tomllib.loads(ev.read_text()).get("case", [])
            out["eval_cases"] = len(cases)
            out["eval_case_list"] = [
                {"prompt": c.get("prompt", ""), "expect_contains": c.get("expect_contains", [])}
                for c in cases if isinstance(c, dict)
            ]
        except Exception:
            pass
    return out


# --- merge builtins + community --------------------------------------------
export = json.loads((root / "dist" / "recipes.json").read_text())
recipes = export.get("recipes", [])
for r in recipes:
    r["source"] = "builtin"
builtin_names = {r["name"] for r in recipes}

comm_dir = root / "gallery" / "community"
if comm_dir.is_dir():
    for f in sorted(comm_dir.glob("*.md")):
        if f.stem.upper() == "README":
            continue  # the contribution guide, not a recipe
        if f.stem in builtin_names:
            print("skip community %s: shadows a builtin" % f.stem)
            continue
        recipes.append(parse_recipe_md(f.stem, f.read_text()))

recipes.sort(key=lambda r: r["name"])
export["recipes"] = recipes
export["count"] = len(recipes)

# Rewrite the served fallback so it matches the inlined data.
(root / "dist" / "recipes.json").write_text(json.dumps(export, indent=2))

# XSS-safe embedding: a recipe template body must not be able to close the
# <script> block. Escaping "</" -> "<\/" is invisible to JSON.parse.
safe = json.dumps(export).replace("</", "<\\/")

# --- unified storefront: recipes + plugins + skills, one catalog -----------
# The storefront showcases all THREE fleet-capability kinds in one browsable
# surface (one discovery UI; the per-kind trust rails + install mechanisms stay
# distinct). Recipes render+dispatch, plugins install+sandbox-run, skills are
# written into .claude/skills and loaded natively by the agent.
artifacts = []
for r in recipes:
    a = dict(r)
    a["kind"] = "recipe"
    a["body"] = r.get("template", "")
    brief = ' "<your brief>"' if r.get("category") == "starter" else ""
    if r.get("source") == "community":
        a["install"] = "commandem recipe import " + r["name"] + ".md"
    else:
        a["install"] = "commandem recipe run " + r["name"] + " <project>" + brief
    artifacts.append(a)

plug_dir = root / "examples" / "plugins"
if plug_dir.is_dir():
    for f in sorted(plug_dir.iterdir()):
        if not f.is_file() or f.stem.upper() == "README":
            continue
        artifacts.append(parse_plugin(f))

# Pinned upstream plugins come from the Go source of truth
# (internal/recipehub/official.go) via `commandem plugins official --json`,
# written to dist/official-plugins.json by `make recipes-index`. Never
# duplicated here: a missing file is a build error, not an empty section.
_official_path = root / "dist" / "official-plugins.json"
if not _official_path.is_file():
    sys.exit("build-gallery: dist/official-plugins.json missing; run `make recipes-index` first")
for o in json.loads(_official_path.read_text())["official"]:
    artifacts.append({
        "kind": "plugin", "name": o["slug"], "title": o["title"], "version": o["version"],
        "description": o["description"], "source": "third-party", "pinned_upstream": True,
        "author": o["author"],
        "install": "commandem plugins install " + o["slug"],
        "tags": derive_tags(o["slug"] + " " + o["description"]),
        "commit": o["commit"], "archive_url": o["archive_url"], "archive_sha256": o["archive_sha256"],
        "capabilities": {"network": False, "read_project": True, "write_project": True},
        "body": "",
    })

skill_dir = root / "internal" / "skill" / "builtin"
if skill_dir.is_dir():
    for d in sorted(skill_dir.iterdir()):
        sk = d / "SKILL.md"
        if d.is_dir() and sk.is_file():
            artifacts.append(parse_skill(sk))

# Group the catalog into a few human sections instead of one flat 38-card
# grid (owner finding, 2026-10-21: "38 identical tiles, no grouping"). Rule
# is DETERMINISTIC and based on fields every item already carries (kind,
# recipe category, name prefix), plus a small, explicit per-skill override
# map -- there are only 4 builtin skills today, so naming each is clearer
# than a tag heuristic that could silently misfile a new one. A recipe/
# plugin needs no entry here: the kind/category/name rule covers it, and a
# new skill added later should get a line added alongside these four (see
# docs/design-marketplace-preview.md's "Information architecture" section).
SKILL_SECTION = {
    "commandem-fleet": "Fleet operations",
    "frontend-design": "Start a project",
    "causal-debugging": "Review & quality",
    "swiftui-render-doctrine": "Review & quality",
}


def section_for(a):
    if a["kind"] == "plugin":
        return "Fleet operations"
    if a["kind"] == "skill":
        return SKILL_SECTION.get(a["name"], "Review & quality")
    # recipe
    if a["name"].startswith("research-"):
        return "Research"
    if a.get("category") == "starter":
        return "Start a project"
    return "Review & quality"


# A small, explicit "quick picks" row across sections -- NOT a ranking
# claim, just a few representative items so a first-time visitor isn't
# dropped straight into 38 cards. Keep this list short; it duplicates into
# its normal section too (featured is additive, never a filter).
FEATURED = {
    ("plugin", "watermark-remover"), ("recipe", "site-landing"), ("recipe", "review-diff"),
    ("plugin", "commandem-deploy"), ("skill", "commandem-fleet"),
}

for a in artifacts:
    a["section"] = section_for(a)
    a["featured"] = (a["kind"], a["name"]) in FEATURED

artifacts.sort(key=lambda a: (a["kind"], a["name"]))
store = {"artifacts": artifacts, "count": len(artifacts)}
(root / "dist" / "storefront.json").write_text(json.dumps(store, indent=2))
store_safe = json.dumps(store).replace("</", "<\\/")
_by_kind = {}
for a in artifacts:
    _by_kind[a["kind"]] = _by_kind.get(a["kind"], 0) + 1
print("storefront: " + ", ".join("%d %s" % (n, k) for k, n in sorted(_by_kind.items())))

# The live community registry the gallery fetches approved submissions from
# (POLARIS_RECIPE_REGISTRY overrides; empty disables the merge). A trailing-slash
# is trimmed client-side. Kept as a plain string token so index (which doesn't
# use it) simply carries an unused constant.
registry_url = (os.environ.get("COMMANDEM_RECIPE_REGISTRY")
                or os.environ.get("POLARIS_RECIPE_REGISTRY")
                or "/api/registry").strip().rstrip("/")
if registry_url != "/api/registry":
    raise SystemExit("Website registry must use /api/registry; external client endpoints are refused.")

if PUBLIC_RELEASE_LIVE:
    try:
        live_gate(root)
    except ValueError as error:
        raise SystemExit("Refusing to build the LIVE site: " + str(error))

shot_urls = screenshot_urls(root)
for name in pages(root):
    src = root / "gallery" / name
    if not src.is_file():
        raise SystemExit("Required public page is missing: " + name)
    out = (src.read_text()
           .replace("__RECIPES_JSON__", safe)
           .replace("__STOREFRONT_JSON__", store_safe)
           .replace("__REGISTRY_URL__", registry_url))
    out = apply_launch_state(out)
    for _token, _value in PUBLIC_SITE_TOKENS.items():
        out = out.replace(_token, _value)
    (root / "dist" / name).write_text(clean_links(version_screenshots(
        root, version_scripts(root, version_stylesheets(root, out)), shot_urls)))
    print("wrote dist/" + name)

# Copy the landing's GUI screenshots (committed snapshot renders -- fixture
# data, no secrets; regenerate with POLARIS_SNAPSHOT_SCALE=2 make snapshots then
# refresh gallery/shots/). Local assets keep the page self-contained -- no CDN.
import shutil

# Social share card (Open Graph / Twitter). Copied so <meta og:image> resolves.
_og = root / "gallery" / "og-card.png"
if _og.is_file():
    shutil.copy2(_og, root / "dist" / "og-card.png")
    print("copied og-card.png")

copy_screenshots(root, shot_urls)
print("copied %d reviewed screenshot(s) and content aliases to dist/shots/" % len(shot_urls))

# Copy Cloudflare Pages routing and response-header contracts.
for _name in ("_redirects", "_headers"):
    _src = root / "gallery" / _name
    if _src.is_file():
        shutil.copy2(_src, root / "dist" / _name)
        print("copied %s to dist/" % _name)

# Append clean-route HTML freshness rules, derived from the reviewed page list.
# A clean URL (/privacy) only matches the broad /* rule, which carries no
# max-age, so without these each HTML page falls to undefined browser heuristic
# caching on the custom domain. Generated (not hand-authored) so Journal
# articles can never ship a page with no freshness policy.
_headers_out = root / "dist" / "_headers"
if _headers_out.is_file():
    with _headers_out.open("a") as fh:
        fh.write(clean_route_headers(root))
    print("appended clean-route freshness rules to dist/_headers")

# Copy the favicon (the command-hub brand mark) into dist/.
fav = root / "gallery" / "favicon.svg"
if fav.exists():
    shutil.copy2(fav, root / "dist" / "favicon.svg")
    print("copied favicon.svg to dist/")

# Static passthrough assets: PWA manifest + Apple touch icon (referenced from
# the <head>), plus robots.txt / sitemap.xml for crawlers. Each is copied
# verbatim if present so the built site is self-contained.
for _name in ("apple-touch-icon.png", "manifest.webmanifest", "robots.txt", "site.js", "site.css", "content.css", "content.js", "reference.js", "clickwindow.css", "clickwindow.js", "clickwindow-manifest.js"):
    _src = root / "gallery" / _name
    if _src.is_file():
        shutil.copy2(_src, root / "dist" / _name)
        print("copied %s to dist/" % _name)

# RFC 9116 security contact, served at /.well-known/security.txt.
_sec = root / "gallery" / ".well-known" / "security.txt"
if _sec.is_file():
    (root / "dist" / ".well-known").mkdir(parents=True, exist_ok=True)
    shutil.copy2(_sec, root / "dist" / ".well-known" / "security.txt")
    print("copied .well-known/security.txt to dist/")

for _name, _content in (("feed.xml", feed(root)), ("sitemap.xml", sitemap(root))):
    if (root / "gallery" / _name).read_text() != _content:
        raise SystemExit(_name + " differs from reviewed publication metadata")
    (root / "dist" / _name).write_text(_content)

community = sum(1 for r in recipes if r.get("source") == "community")
print("recipes: %d builtin + %d community" % (len(recipes) - community, community))

# Research downloads are exact reviewed inputs, never a private-tree glob.
for name in RESEARCH_ASSETS:
    source = root / "gallery" / name
    target = root / "dist" / name
    if source.is_symlink() or not source.is_file():
        raise SystemExit("Required reviewed research asset missing or linked: " + name)
    target.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(source, target)
    print("copied reviewed research asset " + name)

# Cloudflare Web Analytics (owner decision 2026-12-02). Pages-level injection is
# not active on the live site, so the public beacon tag is added here, once per
# built HTML page, so every current and future page gets exactly one. The token
# is public by design. The CSP in gallery/_headers allows the two hosts.
_beaconed = 0
for _page in sorted((root / "dist").rglob("*.html")):
    _html = _page.read_text(encoding="utf-8")
    if "beacon.min.js" in _html or "</body>" not in _html:
        continue
    _page.write_text(_html.replace("</body>", BEACON_TAG + "</body>", 1), encoding="utf-8")
    _beaconed += 1
print("added Cloudflare Web Analytics beacon to %d page(s)" % _beaconed)
