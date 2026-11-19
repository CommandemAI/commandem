"""Clickable-window contract: manifest screens, reviewed images, no-JS fallback.

The manifest is a JS object file; it is parsed here by node (no network).
Run: python3 scripts/test_clickwindow.py
"""
import json
import re
import subprocess
import unittest
from pathlib import Path

import site_screenshots

ROOT = Path(__file__).resolve().parent.parent
GALLERY = ROOT / "gallery"


def manifest():
    js = (GALLERY / "clickwindow-manifest.js").read_text()
    code = "var window={};" + js + ";process.stdout.write(JSON.stringify(window.COMMANDEM_CLICKWINDOW))"
    out = subprocess.run(["node", "-e", code], check=True, capture_output=True, text=True).stdout
    return json.loads(out)


SPECIAL_TARGETS = {"@sidebar"}  # the sidebar collapse/expand toggle, not a screen


class ClickWindowTests(unittest.TestCase):
    def setUp(self):
        self.m = manifest()
        self.screens = self.m["screens"]

    def test_screens_are_well_formed(self):
        ids = [s["id"] for s in self.screens]
        self.assertEqual(len(ids), len(set(ids)))
        for s in self.screens:
            self.assertRegex(s["id"], r"^[a-z0-9-]+$")
            self.assertTrue(s["label"].strip())
            self.assertGreaterEqual(len(s["alt"].strip()), 20, s["id"] + " needs real alt text")
            self.assertGreater(s["width"], 0)
            self.assertGreater(s["height"], 0)
        self.assertGreaterEqual(len(ids), 2)
        self.assertIn("not a live app", self.m["caption"])

    def test_hotspots_are_in_bounds_and_target_real_screens(self):
        ids = {s["id"] for s in self.screens}
        for s in self.screens:
            self.assertTrue(s.get("hotspots"), s["id"] + " has no hotspots")
            for h in s["hotspots"]:
                self.assertIn(h["target"], ids | SPECIAL_TARGETS)
                self.assertTrue(h["label"].strip())
                for k in ("x", "y", "w", "h"):
                    self.assertTrue(0 <= h[k] <= 100, (s["id"], h))
                self.assertLessEqual(h["x"] + h["w"], 100)
                self.assertLessEqual(h["y"] + h["h"], 100)
                self.assertGreater(h["w"], 0)
                self.assertGreater(h["h"], 0)

    def test_every_image_is_a_reviewed_screenshot(self):
        for s in self.screens:
            for img in [s] + ([s["dark"]] if s.get("dark") else []):
                for key in ("src", "webp"):
                    if img.get(key):
                        name = img[key].removeprefix("./shots/")
                        self.assertIn(name, site_screenshots.SCREENSHOTS, img[key])
                        self.assertTrue((GALLERY / "shots" / name).is_file(), img[key])

    def test_no_js_fallback_matches_first_screen(self):
        html = (GALLERY / "index.html").read_text()
        mount = re.search(r"<section[^>]*data-clickwindow.*?</section>", html, re.S)
        self.assertTrue(mount, "mount point missing from index.html")
        first = self.screens[0]
        self.assertIn('src="%s"' % first["src"], mount[0])
        self.assertIn('alt="%s"' % first["alt"], mount[0])
        self.assertIn("not a live app", mount[0])

    def test_every_screen_has_both_sidebar_variants_with_a_toggle(self):
        ids = {s["id"] for s in self.screens}
        for s in self.screens:
            variants = s.get("variants") or {}
            self.assertEqual(sorted(variants), ["collapsed", "expanded"], s["id"])
            for name, v in variants.items():
                suffix = "-expanded" if name == "expanded" else ""
                self.assertEqual(v["src"], "./shots/cw-%s%s.png" % (s["id"], suffix))
                self.assertEqual(v["webp"], "./shots/cw-%s%s.webp" % (s["id"], suffix))
                for key in ("src", "webp"):
                    shot = v[key].removeprefix("./shots/")
                    self.assertIn(shot, site_screenshots.SCREENSHOTS, shot)
                    self.assertTrue((GALLERY / "shots" / shot).is_file(), shot)
                self.assertGreaterEqual(len(v["alt"].strip()), 20, s["id"] + " " + name + " needs alt text")
                toggles = [h for h in v["hotspots"] if h["target"] == "@sidebar"]
                self.assertEqual(len(toggles), 1, "%s/%s needs exactly one sidebar toggle" % (s["id"], name))
                for h in v["hotspots"]:
                    self.assertIn(h["target"], ids | SPECIAL_TARGETS, (s["id"], name, h))
                    for k in ("x", "y", "w", "h"):
                        self.assertTrue(0 <= h[k] <= 100, (s["id"], name, h))
                    self.assertLessEqual(h["x"] + h["w"], 100)
                    self.assertLessEqual(h["y"] + h["h"], 100)
            # The toolbar buttons shift with the sidebar width, so the two variants
            # must not share hotspot geometry for the same tab chip.
            exp = {h["label"]: h["x"] for h in variants["expanded"]["hotspots"]}
            col = {h["label"]: h["x"] for h in variants["collapsed"]["hotspots"]}
            for label in set(exp) & set(col):
                if label in ("Chat", "Overview", "Plan"):
                    self.assertNotEqual(exp[label], col[label], s["id"] + " " + label)

    def test_default_is_expanded_and_matches_the_no_js_image(self):
        first = self.screens[0]
        self.assertEqual(first["src"], first["variants"]["expanded"]["src"])
        self.assertEqual(self.m.get("defaultSidebar"), "expanded")

    def test_script_keeps_the_toggle_state_and_is_keyboard_reachable(self):
        js = (GALLERY / "clickwindow.js").read_text()
        self.assertIn("@sidebar", js)
        self.assertIn("aria-pressed", js)
        self.assertIn("cw-sidebar", js)  # a real button beside the tab chips

    def test_no_shipped_caption_claims_real_project_data(self):
        """Captures are example data with cost figures hidden; a caption or alt
        text saying "real project data" (or "real window capture") is a privacy
        claim that no longer holds and must fail the build."""
        pages = sorted(GALLERY.glob("*.html")) + [GALLERY / "clickwindow-manifest.js"]
        for page in pages:
            text = page.read_text()
            self.assertNotRegex(text, r"(?i)real project data", page.name)
            self.assertNotRegex(text, r"(?i)real window capture", page.name)

    def test_no_inline_script_or_remote_urls(self):
        for name in ("clickwindow.js", "clickwindow.css", "clickwindow-manifest.js"):
            text = (GALLERY / name).read_text()
            self.assertNotRegex(text, r"https?://", name)
            self.assertNotIn("eval(", text)


if __name__ == "__main__":
    import sys
    sys.path.insert(0, str(ROOT / "scripts"))
    unittest.main()
