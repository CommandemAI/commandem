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


SPECIAL_TARGETS = {"@sidebar", "@panes", "@state"}  # view toggles and state openers, not screens
PANES = ("dual", "single")
SIDEBARS = ("expanded", "collapsed")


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

    def test_every_screen_has_all_four_variants(self):
        want = {"%s-%s" % (p, sb) for p in PANES for sb in SIDEBARS}
        ids = {s["id"] for s in self.screens}
        states = {st["id"] for st in self.m.get("states", [])}
        for s in self.screens:
            variants = s.get("variants") or {}
            self.assertEqual(set(variants), want, s["id"] + " must carry every panes x sidebar variant")
            for key, v in variants.items():
                for k in ("src", "webp"):
                    shot = v[k].removeprefix("./shots/")
                    self.assertIn(shot, site_screenshots.SCREENSHOTS, shot)
                    self.assertTrue((GALLERY / "shots" / shot).is_file(), shot)
                self.assertGreaterEqual(len(v["alt"].strip()), 20, s["id"] + " " + key + " needs alt text")
                toggles = [h for h in v["hotspots"] if h["target"] == "@sidebar"]
                self.assertEqual(len(toggles), 1, "%s/%s needs exactly one sidebar toggle" % (s["id"], key))
                panes = [h for h in v["hotspots"] if h["target"] == "@panes"]
                # The titlebar pane button exists only with the expanded sidebar.
                self.assertEqual(len(panes), 1 if key.endswith("expanded") else 0, (s["id"], key))
                for h in v["hotspots"]:
                    self.assertIn(h["target"], ids | SPECIAL_TARGETS, (s["id"], key, h))
                    if h["target"] == "@state":
                        self.assertIn(h["state"], states, (s["id"], key, h))
                    for k in ("x", "y", "w", "h"):
                        self.assertTrue(0 <= h[k] <= 100, (s["id"], key, h))
                    self.assertLessEqual(h["x"] + h["w"], 100)
                    self.assertLessEqual(h["y"] + h["h"], 100)

    def test_toolbar_hotspots_shift_with_the_sidebar(self):
        for s in self.screens:
            v = s["variants"]
            for p in PANES:
                exp = {h["label"]: h["x"] for h in v[p + "-expanded"]["hotspots"]}
                col = {h["label"]: h["x"] for h in v[p + "-collapsed"]["hotspots"]}
                for label in set(exp) & set(col):
                    if label in ("Chat", "Overview", "Plan"):
                        self.assertNotEqual(exp[label], col[label], (s["id"], p, label))

    def test_default_is_dual_expanded_and_matches_the_no_js_image(self):
        first = self.screens[0]
        self.assertEqual(self.m.get("defaultPanes"), "dual")
        self.assertEqual(self.m.get("defaultSidebar"), "expanded")
        self.assertEqual(first["src"], first["variants"]["dual-expanded"]["src"])

    def test_states_have_no_dangling_references(self):
        states = self.m.get("states", [])
        self.assertGreaterEqual(len(states), 5)
        by_id = {st["id"]: st for st in states}
        self.assertEqual(len(by_id), len(states), "duplicate state id")
        opened = set()
        for s in self.screens:
            for key, v in s["variants"].items():
                for h in v["hotspots"]:
                    if h["target"] == "@state":
                        opened.add(h["state"])
                        st = by_id[h["state"]]
                        self.assertEqual((st["from"], st["variant"]), (s["id"], key),
                                         "state %s opens from %s/%s" % (st["id"], s["id"], key))
        self.assertEqual(opened, set(by_id), "every state needs an opener and every opener a state")
        for st in states:
            self.assertTrue(st["label"].strip())
            self.assertGreaterEqual(len(st["alt"].strip()), 20, st["id"])
            for k in ("src", "webp"):
                shot = st[k].removeprefix("./shots/")
                self.assertIn(shot, site_screenshots.SCREENSHOTS, shot)
                self.assertTrue((GALLERY / "shots" / shot).is_file(), shot)

    def test_script_handles_both_toggles_states_and_escape(self):
        js = (GALLERY / "clickwindow.js").read_text()
        for needle in ("@sidebar", "@panes", "defaultPanes", "Escape", "aria-pressed", "cw-sidebar", "cw-panes", "cw-state-close"):
            self.assertIn(needle, js)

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
