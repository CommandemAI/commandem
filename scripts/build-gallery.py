#!/usr/bin/env python3
"""Inline the PRF recipe bundle into the static gallery pages.

Invoked by `make gallery`, which first writes dist/recipes.json via
`polaris recipe export --json`. Produces self-contained HTML files (no server,
no external deps) -- the gallery and the playground -- plus leaves
dist/recipes.json for a served deployment (both pages fetch it as a fallback).
"""
import pathlib

root = pathlib.Path(__file__).resolve().parent.parent
data = (root / "dist" / "recipes.json").read_text()
# XSS-safe embedding: a recipe template body must not be able to close the
# <script> block. Escaping "</" -> "<\/" is invisible to JSON.parse.
safe = data.replace("</", "<\\/")

for src, dst in [("index.html", "gallery.html"), ("playground.html", "playground.html")]:
    tpl = (root / "gallery" / src).read_text()
    out = tpl.replace("__RECIPES_JSON__", safe)
    (root / "dist" / dst).write_text(out)
    print("wrote dist/" + dst)
