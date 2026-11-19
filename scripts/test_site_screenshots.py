"""Byte identity, bounded publication and offline screenshot regression controls."""
import json
from pathlib import Path
import tempfile
import unittest
import site_screenshots as shots
import png_luminance


class ScreenshotTests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)
        self.root = Path(self.folder.name)
        (self.root / "gallery/shots").mkdir(parents=True)
        (self.root / "dist").mkdir()
        for name in shots.SCREENSHOTS:
            (self.root / "gallery/shots" / name).write_bytes(b"fixture:" + name.encode())
        self.png = "23-plan-current.png"
        self.webp = "23-plan-current.webp"
        self.source = self.root / "gallery/index.html"
        self.built = self.root / "dist/index.html"
        self.html = ('<a href="./shots/' + self.png + '">Full size</a>'
                     '<picture><source srcset="./shots/' + self.webp + ' 1x, ./shots/' + self.png + ' 2x">'
                     '<img src="./shots/' + self.png + '" width="980" alt="Plan"></picture>')
        self.source.write_text(self.html)
        self.publish()

    def publish(self):
        self.urls = shots.screenshot_urls(self.root)
        shots.copy_screenshots(self.root, self.urls)
        self.built.write_text(shots.version_screenshots(self.root, self.source.read_text(), self.urls))

    def errors(self):
        return shots.screenshot_errors(self.root, ["index.html"])

    def alias(self, name):
        return self.root / "dist" / self.urls[name].removeprefix("./")

    def test_identity_is_stable_and_source_offline_urls_are_unchanged(self):
        before = dict(self.urls)
        first = self.built.read_text()
        self.publish()
        self.assertEqual(before, self.urls)
        self.assertEqual(first, self.built.read_text())
        self.assertEqual(self.source.read_text(), self.html)
        self.assertIn(self.urls[self.png], first)
        self.assertIn(self.urls[self.webp] + " 1x, " + self.urls[self.png] + " 2x", first)
        self.assertNotIn("?v=", first)
        self.assertEqual(shots.version_screenshots(self.root, first), first)
        self.assertEqual(self.errors(), [])
        expected = set(shots.SCREENSHOTS) | {url.removeprefix("./shots/") for url in self.urls.values()}
        self.assertEqual({p.name for p in (self.root / "dist/shots").iterdir()}, expected)

    def test_changed_png_and_webp_bytes_change_only_their_identity(self):
        before = dict(self.urls)
        for name in (self.png, self.webp):
            (self.root / "gallery/shots" / name).write_bytes(b"changed fixture:" + name.encode())
        changed = shots.screenshot_urls(self.root)
        self.assertNotEqual(before[self.png], changed[self.png])
        self.assertNotEqual(before[self.webp], changed[self.webp])
        for name in set(shots.SCREENSHOTS) - {self.png, self.webp}:
            self.assertEqual(before[name], changed[name])
        self.assertTrue(any("stale" in error for error in self.errors()))
        self.publish()
        self.assertEqual(self.errors(), [])
        self.assertFalse((self.root / "dist" / before[self.png].removeprefix("./")).exists())
        self.assertEqual((self.root / "dist/shots" / self.png).read_bytes(),
                         (self.root / "gallery/shots" / self.png).read_bytes())

    def test_missing_alias_legacy_asset_and_source_are_refused(self):
        for path in (self.alias(self.png), self.root / "dist/shots" / self.png):
            payload = path.read_bytes()
            path.unlink()
            self.assertTrue(any("missing built screenshot" in error for error in self.errors()))
            path.write_bytes(payload)
        (self.root / "gallery/shots" / self.png).unlink()
        self.assertTrue(any("missing or linked reviewed screenshot" in error for error in self.errors()))
        with self.assertRaises(ValueError):
            shots.screenshot_urls(self.root)

    def test_unversioned_stale_and_suffixed_urls_are_refused(self):
        for url in ("./shots/" + self.png, "./shots/23-plan-current.0000000000000000.png",
                    self.urls[self.png] + "?v=old", self.urls[self.png] + "#old",
                    "./shots/./" + self.png, "./shots/23-plan-current%2Epng"):
            self.built.write_text('<img src="' + url + '">')
            self.assertTrue(self.errors(), url)

    def test_removed_reference_or_srcset_candidate_is_refused(self):
        for html in ("<p>Missing picture</p>", self.built.read_text().replace(self.urls[self.webp] + " 1x, ", "")):
            self.built.write_text(html)
            self.assertIn("index.html: built screenshot references differ from reviewed source", self.errors())

    def test_source_dist_byte_mismatch_and_old_unused_alias_are_refused(self):
        for path in (self.alias(self.png), self.root / "dist/shots" / self.png):
            payload = path.read_bytes()
            path.write_bytes(b"wrong source bytes")
            self.assertTrue(any("differs from reviewed source" in error for error in self.errors()))
            path.write_bytes(payload)
        (self.root / "dist/shots/23-plan-current.0000000000000000.png").write_bytes(b"stale alias")
        self.assertTrue(any("unreviewed or stale" in error for error in self.errors()))

    def test_no_arbitrary_tree_files_or_external_urls_are_versioned_or_published(self):
        # The allowlist, not a glob, decides which bytes can be read/copied.
        (self.root / "gallery/shots/private.png").write_bytes(b"not public")
        (self.root / "gallery/private.txt").write_text("not a screenshot")
        untouched = ('<img src="https://example.invalid/shots/' + self.png + '">'
                     '<source srcset="//example.invalid/shots/' + self.webp + ' 1x">'
                     '<script>const example = \'<img src="./shots/' + self.png + '">\';</script>'
                     '<img src="./og-card.png"><a href="./docs.html">Docs</a>')
        self.assertEqual(shots.version_screenshots(self.root, untouched), untouched)
        self.publish()
        self.assertFalse((self.root / "dist/shots/private.png").exists())
        self.assertFalse((self.root / "dist/private.txt").exists())
        for url in ("./shots/private.png", "./shots/../shots/private.png"):
            with self.assertRaises(ValueError):
                shots.version_screenshots(self.root, '<img src="' + url + '">')
        unknown = self.root / "dist/shots/private.png"
        unknown.write_bytes(b"unreviewed output")
        self.assertTrue(any("unreviewed or stale" in error for error in self.errors()))
        with self.assertRaises(ValueError):
            shots.copy_screenshots(self.root, self.urls)
        self.assertTrue(unknown.exists(), "build must not delete an unknown output to hide the failure")

    def test_retired_capture_archives_are_not_published_or_accepted_as_urls(self):
        # Keep the originals locally without reopening publication by tree glob.
        retired = [stem + suffix for stem in (
            "20261105-usage", "20261105-launch-card", "20261105-debrief",
            "20261105-project-overview", "32-feed", "44-experiments-current")
            for suffix in (".png", ".webp")]
        for name in retired:
            (self.root / "gallery/shots" / name).write_bytes(b"retained archive:" + name.encode())
        self.publish()
        for name in retired:
            self.assertEqual((self.root / "gallery/shots" / name).read_bytes(),
                             b"retained archive:" + name.encode())
            self.assertNotIn(name, self.urls, "retired capture must not enter publication aliases")
            self.assertFalse((self.root / "dist/shots" / name).exists())
            with self.assertRaises(ValueError):
                shots.version_screenshots(self.root, '<img src="./shots/' + name + '">')
        self.assertTrue((self.root / "dist/shots" / self.png).is_file(),
                        "the active Plan opposite remains published")
        self.assertEqual(self.errors(), [])

    def test_source_and_destination_symlinks_are_refused(self):
        other = self.root / "private-file"
        other.write_bytes(b"private fixture")
        source = self.root / "gallery/shots" / self.png
        source.unlink()
        source.symlink_to(other)
        with self.assertRaises(ValueError):
            shots.screenshot_urls(self.root)
        source.unlink()
        source.write_bytes(b"fixture:" + self.png.encode())
        target = self.alias(self.png)
        target.unlink()
        target.symlink_to(other)
        self.assertTrue(any("differs from reviewed source" in error for error in self.errors()))
        with self.assertRaises(ValueError):
            shots.copy_screenshots(self.root, self.urls)
        self.assertEqual(other.read_bytes(), b"private fixture")

    def test_quoted_unquoted_root_paths_and_attribute_text_preserve_rendered_markup(self):
        html = ("<img aria-label='Example src=\"./shots/" + self.png + "\"' src='./shots/" + self.png + "'/>\n"
                '<a href=/shots/' + self.png + '>Image</a>\n'
                '<source srcset="  ./shots/' + self.webp + ' 980w , https://example.invalid/remote.webp 1960w">')
        built = shots.version_screenshots(self.root, html)
        self.assertIn("aria-label='Example src=\"./shots/" + self.png + "\"'", built)
        self.assertIn("src='" + self.urls[self.png] + "'/>", built)
        self.assertIn("href=" + self.urls[self.png].removeprefix(".") + ">", built)
        self.assertIn(self.urls[self.webp] + ' 980w , https://example.invalid/remote.webp 1960w', built)
        self.assertNotIn("./shots/" + self.png + "'/>\n", built)

    def test_parser_edits_respect_cr_and_unicode_line_separator_offsets(self):
        for separator in ("\r\n", "\r\n\n", "\r\n\r", "\u2028\n", "\r"):
            html = '<p>Unchanged prefix</p>' + separator + '<img src="./shots/' + self.png + '">'
            self.assertEqual(shots.version_screenshots(self.root, html),
                             '<p>Unchanged prefix</p>' + separator + '<img src="' + self.urls[self.png] + '">')


# Uniformity gate (Mission m-914cd4b5): every PUBLISHED gallery/shots/*.png
# must render the same dark theme and must never show a perpetually-
# unresolved connection/loading state. Added after an owner report
# (2026-10-21) that 01-command-center-current.png and 23-plan-current.png
# (from commit 57f66f86) were light and showed "reconnecting...".
#
# This operates on the REAL repository tree (unlike the fixture-based tests
# above, which exercise site_screenshots.py's logic against synthetic
# bytes in a tmp dir) -- it is a content gate on the actual committed
# images, not a publication-pipeline gate.
REPO_ROOT = Path(__file__).resolve().parent.parent
SHOTS_DIR = REPO_ROOT / "gallery/shots"
CAPTURE_METADATA_PATH = REPO_ROOT / "docs/website-screenshot-capture.json"

# Darkness threshold, grounded in a real measurement (2026-10-21, 64x64
# grayscale mean over every then-published gallery/shots/*.png): the ten
# correctly-dark images clustered at 32.7-40.8, and the two broken light
# ones measured 244.5/248.6 -- a 203.7-point gap with no overlap. 100 sits
# comfortably inside that gap: >59 points above the darkest dark observed,
# >144 points below the lightest light observed, so it cannot be tripped by
# ordinary anti-aliasing/compression noise on a real dark render, and it
# cannot be satisfied by a light one. See scripts/png_luminance.py for the
# (dependency-free) pixel reader and docs/website-screenshot-capture.json
# for the per-asset provenance the text half of this gate reads.
DARK_LUMINANCE_MAX = 100.0

# Edge-clip threshold (Mission m-914cd4b5 follow-up, 2026-10-21 coordinator
# visual re-review): a capture whose fixed-size frame cuts through a live
# content row -- rather than ending on ordinary page background -- leaves a
# measurable fraction of non-background pixels in its very last scanline.
# Grounded in a real measurement, same corpus as DARK_LUMINANCE_MAX above:
# the clipped 01-command-center-current.png (a "Fleet" header + button cut
# mid-row at the bottom frame edge) measured 15.3% there, against 0.0-0.2%
# across every other then-published image -- a gap with no overlap. 5.0%
# sits comfortably inside it (>15 points below the clipped image, >4.8
# points above the noisiest clean one), so it cannot be tripped by ordinary
# anti-aliasing on a clean crop and cannot be satisfied by a real cut.
# Confirmed red against the original (unfixed) image before the frame-size
# fix landed; see scripts/png_luminance.py's edge_clip_fraction for the
# (dependency-free) per-row pixel reader.
EDGE_CLIP_FRACTION_MAX = 0.05

# Text half of the gate: no OCR/Vision text-recognition path is committed to
# this repo to read pixels back into words (docs/website-media-status.md
# records that the one used to CAPTURE the 2026-10-19 regression was an ad
# hoc, uncommitted Swift harness using Vision -- "Early direct Swift
# invocations..."; it was never checked in, so there is nothing offline and
# reviewable to call here). Per the task's own fallback, this gates on a
# CAPTURE-TIME METADATA field instead: docs/website-screenshot-capture.json,
# authored from the Snapshot.swift source for each regenerated case (the
# fixture's `stream_connected`/forced-appearance facts) and from direct
# visual inspection for every other currently-published asset (recorded
# 2026-10-21). A metadata claim is not a pixel proof, which is exactly why
# the darkness half above is a REAL per-pixel measurement instead.
FORBIDDEN_TERMS = ("reconnecting", "loading")


class ScreenshotAppearanceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.metadata = json.loads(CAPTURE_METADATA_PATH.read_text())["assets"]
        # Publication follows the explicit allowlist, not all locally retained
        # archive files. Pipeline tests separately reject unreviewed URLs/outputs.
        cls.published = sorted(name for name in shots.SCREENSHOTS if name.endswith(".png"))

    def test_metadata_covers_exactly_the_published_png_set(self):
        # A non-vacuous gate needs an entry for every real file -- a missing
        # entry must fail loudly, never be silently treated as clean.
        self.assertEqual(sorted(self.metadata.keys()), self.published)

    def test_every_published_png_is_dark(self):
        failures = []
        for name in self.published:
            luminance = png_luminance.mean_luminance(SHOTS_DIR / name)
            if luminance > DARK_LUMINANCE_MAX:
                failures.append(f"{name}: mean luminance {luminance:.1f} > {DARK_LUMINANCE_MAX}")
        self.assertEqual(failures, [], "light (non-dark) published screenshot(s):\n" + "\n".join(failures))

    def test_every_published_png_declares_dark_appearance(self):
        failures = [name for name in self.published if self.metadata[name]["appearance"] != "dark"]
        self.assertEqual(failures, [], "screenshot(s) not declared dark in capture metadata: " + ", ".join(failures))

    def test_no_published_png_shows_a_forbidden_connection_state(self):
        failures = []
        for name in self.published:
            entry = self.metadata[name]
            for term in FORBIDDEN_TERMS:
                if entry.get(f"contains_{term}"):
                    failures.append(f"{name}: declares contains_{term}=true")
        self.assertEqual(failures, [], "screenshot(s) with a disclosed forbidden state:\n" + "\n".join(failures))

    def test_no_published_png_is_clipped_mid_content(self):
        failures = []
        for name in self.published:
            # Full-window captures (titlebar differs from the body) sample the
            # background from the row above the last scanline.
            full_window = self.metadata[name].get("source_case", "").startswith("clickwindow-")
            fraction = png_luminance.edge_clip_fraction(SHOTS_DIR / name, background_row=-2 if full_window else 1)
            if fraction > EDGE_CLIP_FRACTION_MAX:
                failures.append(f"{name}: edge clip fraction {fraction * 100:.1f}% > {EDGE_CLIP_FRACTION_MAX * 100:.1f}%")
        self.assertEqual(failures, [], "screenshot(s) with a frame cut through live content:\n" + "\n".join(failures))


if __name__ == "__main__":
    unittest.main()
