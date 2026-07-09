#!/usr/bin/env python3
"""Build the static Polaris site into dist/ from the gallery/ templates.

Invoked by `make gallery`, which first writes dist/recipes.json via
`polaris recipe export --json`. Produces self-contained HTML files (no server,
no external deps): the landing page, the recipe gallery, and the playground --
plus leaves dist/recipes.json for a served deployment (the data-driven pages
fetch it as a fallback).

Source and dist filenames match, so cross-page links work in both layouts:
  index.html      landing (no recipe data; the token-replace is a no-op)
  gallery.html    searchable recipe gallery (recipe data inlined)
  playground.html interactive demos (recipe data inlined)
"""
import pathlib

root = pathlib.Path(__file__).resolve().parent.parent
data = (root / "dist" / "recipes.json").read_text()
# XSS-safe embedding: a recipe template body must not be able to close the
# <script> block. Escaping "</" -> "<\/" is invisible to JSON.parse.
safe = data.replace("</", "<\\/")

for name in ["index.html", "gallery.html", "playground.html"]:
    tpl = (root / "gallery" / name).read_text()
    out = tpl.replace("__RECIPES_JSON__", safe)
    (root / "dist" / name).write_text(out)
    print("wrote dist/" + name)
