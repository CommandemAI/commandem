#!/usr/bin/env python3
"""Inline the PRF recipe bundle into gallery/index.html -> dist/gallery.html.

Invoked by `make gallery`, which first writes dist/recipes.json via
`polaris recipe export --json`. Produces a single self-contained HTML file (no
server, no external deps) plus leaves dist/recipes.json for a served deployment.
"""
import pathlib

root = pathlib.Path(__file__).resolve().parent.parent
tpl = (root / "gallery" / "index.html").read_text()
data = (root / "dist" / "recipes.json").read_text()
# XSS-safe embedding: a recipe template body must not be able to close the
# <script> block. Escaping "</" -> "<\/" is invisible to JSON.parse.
safe = data.replace("</", "<\\/")
out = tpl.replace("__RECIPES_JSON__", safe)
(root / "dist" / "gallery.html").write_text(out)
print("wrote dist/gallery.html")
