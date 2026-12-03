"""Clickable-window contract: manifest screens, reviewed images, no-JS fallback.

The manifest is a JS object file; it is parsed here by node (no network).
Run: python3 scripts/test_clickwindow.py
"""
import json
import re
import subprocess
import unittest
from pathlib import Path

import png_luminance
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


# Known label boxes (pixel extents of the label ink in the 1440x900 capture), measured from the
# committed PNGs. They tie each hotspot to what is actually drawn: the box must hold bright
# pixels in the image, and the hotspot must cover the whole box.
# Tab labels sit in the y 52..68 band; the toolbar icons (Bridge is "dial.medium", Review is
# "checkmark.rectangle.stack" in ProductLanguage.swift) sit in y 10..30 and never move.
TAB_Y = (52, 68)
ICON_Y = (10, 30)
TOOLBAR = {"Bridge pane": (502, 516, *ICON_Y), "Review pane": (531, 543, *ICON_Y)}


def tabs(chat, bridge, plan):
    return {"Chat": (*chat, *TAB_Y), "Overview": (*bridge, *TAB_Y), "Plan": (*plan, *TAB_Y)}


COLLAPSED_TABS = tabs((197, 246), (265, 320), (345, 384))
TAB_LABEL_BOXES = {
    ("plan", "single-collapsed"): {**tabs((197, 246), (266, 318), (344, 384)), **TOOLBAR},
    ("plan", "dual-collapsed"): {**tabs((197, 246), (266, 318), (344, 384)), **TOOLBAR},
    ("plan", "single-expanded"): {**tabs((457, 506), (526, 578), (604, 644)), **TOOLBAR},
    ("plan", "dual-expanded"): {**tabs((457, 475), (495, 505), (532, 572)), **TOOLBAR},
    ("overview", "single-collapsed"): {**COLLAPSED_TABS, **TOOLBAR},
    ("overview", "dual-collapsed"): {**COLLAPSED_TABS, **TOOLBAR},
    ("overview", "single-expanded"): {**tabs((397, 446), (465, 520), (545, 584)), **TOOLBAR},
    ("overview", "dual-expanded"): {**tabs((397, 415), (434, 489), (512, 522)), **TOOLBAR},
    ("chat", "dual-collapsed"): {"Chat": (197, 247, *TAB_Y), "Bridge": (267, 319, *TAB_Y), "Plan": (345, 384, *TAB_Y), **TOOLBAR},
}
for _screen in ("bridge", "review"):  # pane screens have no tab row: only the toolbar icons
    for _variant in ("dual-expanded", "dual-collapsed", "single-expanded", "single-collapsed"):
        TAB_LABEL_BOXES[(_screen, _variant)] = dict(TOOLBAR)
INK_LUMINANCE = 105
MIN_INK_PIXELS = 15


def ink_pixels(path, x0, x1, y0, y1):
    """Pixels brighter than INK_LUMINANCE inside the box, read with the repo's own PNG decoder."""
    width, height, color_type, channels, palette, raw, row_bytes, stride = png_luminance._decode(path)
    count = 0
    for y, row in enumerate(png_luminance._unfilter_rows(raw, height, row_bytes, stride, channels)):
        if y < y0:
            continue
        if y > y1:
            break
        for x, (r, g, b) in enumerate(png_luminance._row_rgb(row, width, color_type, channels, palette)):
            if x0 <= x <= x1 and 0.299 * r + 0.587 * g + 0.114 * b > INK_LUMINANCE:
                count += 1
    return count


class TabHotspotTests(unittest.TestCase):
    def variant(self, screen, variant):
        screens = {s["id"]: s for s in manifest()["screens"]}
        return screens[screen]["variants"][variant]

    def test_label_boxes_hold_label_ink_in_the_image(self):
        # Guards the table itself: a box over empty pixels would make the hotspot check vacuous.
        for (screen, variant), boxes in TAB_LABEL_BOXES.items():
            v = self.variant(screen, variant)
            path = ROOT / "gallery" / v["src"].lstrip("./")
            for label, (x0, x1, y0, y1) in boxes.items():
                n = ink_pixels(path, x0, x1, y0, y1)
                self.assertGreaterEqual(n, MIN_INK_PIXELS, f"{screen}/{variant} {label}: only {n} label pixels in its box")

    def test_each_tab_hotspot_covers_its_label(self):
        for (screen, variant), boxes in TAB_LABEL_BOXES.items():
            v = self.variant(screen, variant)
            by_label = {h["label"]: h for h in v["hotspots"]}
            for label, (x0, x1, y0, y1) in boxes.items():
                h = by_label[label]
                left, right = h["x"] / 100 * 1440, (h["x"] + h["w"]) / 100 * 1440
                top, bottom = h["y"] / 100 * 900, (h["y"] + h["h"]) / 100 * 900
                self.assertTrue(left <= x0 and right >= x1 and top <= y0 and bottom >= y1,
                                f"{screen}/{variant} {label}: hotspot x {left:.0f}-{right:.0f} y {top:.0f}-{bottom:.0f} "
                                f"does not cover the label at x {x0}-{x1}, y {y0}-{y1}")


if __name__ == "__main__":
    import sys
    sys.path.insert(0, str(ROOT / "scripts"))
    unittest.main()
