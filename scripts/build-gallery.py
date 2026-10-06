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
"""
import json
import os
import pathlib
import re
import tomllib
from site_content import pages, feed, sitemap, clean_route_headers
from site_styles import version_stylesheets, version_scripts
from site_screenshots import screenshot_urls, version_screenshots, copy_screenshots

root = pathlib.Path(__file__).resolve().parent.parent

# --- .md recipe parser (mirrors internal/recipe/recipe.go) -----------------
FM_RE = re.compile(r"\+\+\+[ \t]*\n(.*?)\n\+\+\+[ \t]*\n", re.S)
DESC_RE = re.compile(r"<!--\s*(.*?)\s*-->\s*\n")


def category(name):
    # Mirrors recipe.Category / starterPrefixes: the build-a-new-project
    # blueprints carry a site-/app-/research-/workspace- prefix. Match Go.
    return "starter" if name.startswith(("site-", "app-", "research-", "workspace-")) else "analysis"


def parse_recipe_md(name, raw):
    r = {"name": name, "category": category(name), "source": "community"}
    m = FM_RE.match(raw)
    if m:
        try:  # malformed TOML is non-fatal -- still strip it, carry no facets
            fm = tomllib.loads(m.group(1))
            if fm.get("tags"):
                r["tags"] = fm["tags"]
            if fm.get("stack"):
                r["stack"] = fm["stack"]
            if fm.get("level"):
                r["level"] = fm["level"]
        except Exception:
            pass
        raw = raw[m.end():]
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
def parse_plugin(path):
    raw = path.read_text()
    name = path.name
    desc = ""
    for line in raw.splitlines()[:8]:
        m = re.match(r"#\s*" + re.escape(name) + r":\s*(.+)", line)
        if m:
            desc = m.group(1).strip()
            break
    return {
        "kind": "plugin", "name": name, "description": desc, "source": "builtin",
        "install": "commandem plugins install " + name,
        "tags": derive_tags(name + " " + desc),
        # A plugin is CODE the human reviews before install -- show the source.
        "body": raw.rstrip("\n") + "\n",
    }


# Skills are `.claude/skills/<name>/SKILL.md` capability packages with a YAML
# frontmatter (name + description). We only need those two fields; parse them
# narrowly rather than pull in a YAML dep (stdlib-first, like the Go side).
def parse_skill(md_path):
    raw = md_path.read_text()
    name = md_path.parent.name
    desc = ""
    fm = re.match(r"---[ \t]*\n(.*?)\n---[ \t]*\n", raw, re.S)
    body = raw
    if fm:
        block, body = fm.group(1), raw[fm.end():]
        lines = block.splitlines()
        for i, ln in enumerate(lines):
            nm = re.match(r"name:\s*(.+)", ln)
            if nm:
                name = nm.group(1).strip().strip("\"'")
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
    # The MEASURED-database entry gate: a skill with an eval.toml declares
    # deterministic [[case]]s and can be scored (commandem measure --skill).
    # Count them so the storefront can show "measurable - N cases" -- the
    # visible half of "measured, not piled".
    ev = md_path.parent / "eval.toml"
    if ev.is_file():
        try:
            cases = tomllib.loads(ev.read_text()).get("case", [])
            out["eval_cases"] = len(cases)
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

skill_dir = root / "internal" / "skill" / "builtin"
if skill_dir.is_dir():
    for d in sorted(skill_dir.iterdir()):
        sk = d / "SKILL.md"
        if d.is_dir() and sk.is_file():
            artifacts.append(parse_skill(sk))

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

shot_urls = screenshot_urls(root)
for name in pages(root):
    src = root / "gallery" / name
    if not src.is_file():
        raise SystemExit("Required public page is missing: " + name)
    out = (src.read_text()
           .replace("__RECIPES_JSON__", safe)
           .replace("__STOREFRONT_JSON__", store_safe)
           .replace("__REGISTRY_URL__", registry_url))
    (root / "dist" / name).write_text(version_screenshots(
        root, version_scripts(root, version_stylesheets(root, out)), shot_urls))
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
for _name in ("apple-touch-icon.png", "manifest.webmanifest", "robots.txt", "site.js", "site.css", "content.css", "content.js", "reference.js"):
    _src = root / "gallery" / _name
    if _src.is_file():
        shutil.copy2(_src, root / "dist" / _name)
        print("copied %s to dist/" % _name)

for _name, _content in (("feed.xml", feed(root)), ("sitemap.xml", sitemap(root))):
    if (root / "gallery" / _name).read_text() != _content:
        raise SystemExit(_name + " differs from reviewed publication metadata")
    (root / "dist" / _name).write_text(_content)

community = sum(1 for r in recipes if r.get("source") == "community")
print("recipes: %d builtin + %d community" % (len(recipes) - community, community))
