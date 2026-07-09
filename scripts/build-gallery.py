#!/usr/bin/env python3
"""Build the static Polaris site into dist/ from the gallery/ templates.

Invoked by `make gallery`, which first writes dist/recipes.json via
`polaris recipe export --json` (builtins only -- a user's private recipes never
leak into a published index). This script then:

  1. Tags the exported builtins with source="builtin".
  2. Parses community submissions in gallery/community/*.md (same PRF recipe
     format as builtins), tags them source="community", and merges them in --
     unless a name shadows a builtin (skipped). This is the community half of
     the searchable gallery: contributors PR a .md file, it shows up here.
  3. Rewrites dist/recipes.json (the served fetch-fallback) with the merged set.
  4. Inlines that data into the self-contained pages (no server, no deps):
       index.html      landing (no recipe data; the token-replace is a no-op)
       gallery.html    searchable recipe gallery
       playground.html interactive demos
     Source and dist filenames match, so cross-page links work in both layouts.

The .md parser mirrors internal/recipe/recipe.go (frontmatter, then an optional
<!-- description --> comment, then the template body); keep the two in sync.
"""
import json
import pathlib
import re
import tomllib

root = pathlib.Path(__file__).resolve().parent.parent

# --- .md recipe parser (mirrors internal/recipe/recipe.go) -----------------
FM_RE = re.compile(r"\+\+\+[ \t]*\n(.*?)\n\+\+\+[ \t]*\n", re.S)
DESC_RE = re.compile(r"<!--\s*(.*?)\s*-->\s*\n")


def category(name):
    # Mirrors recipe.Category: the starter blueprints carry a site-/app- prefix.
    return "starter" if name.startswith("site-") or name.startswith("app-") else "analysis"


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

for name in ["index.html", "gallery.html", "playground.html"]:
    tpl = (root / "gallery" / name).read_text()
    out = tpl.replace("__RECIPES_JSON__", safe)
    (root / "dist" / name).write_text(out)
    print("wrote dist/" + name)

community = sum(1 for r in recipes if r.get("source") == "community")
print("recipes: %d builtin + %d community" % (len(recipes) - community, community))
