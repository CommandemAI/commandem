"""Byte identity, bounded publication and offline screenshot regression controls."""
from pathlib import Path
import tempfile
import unittest
import site_screenshots as shots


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


if __name__ == "__main__":
    unittest.main()
