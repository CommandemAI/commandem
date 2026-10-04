"""Cache identity controls require no hosting credentials or remote requests."""
from pathlib import Path
import tempfile
import unittest
import site_styles as styles


class StyleTests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)
        self.root = Path(self.folder.name)
        for folder in ("gallery", "dist"):
            (self.root / folder).mkdir()
            for name in styles.STYLES:
                (self.root / folder / name).write_text("body { color: #14171b }")
            for name in styles.CONTROLS:
                (self.root / folder / name).write_text("// shared fixture")
        self.html = '<link rel="stylesheet" href="./site.css"><a href="./docs.html">Docs</a>'
        self.page = self.root / "dist/index.html"
        self.page.write_text(styles.version_stylesheets(self.root, self.html))

    def test_identity_is_deterministic_and_only_rewrites_allowed_styles(self):
        built = styles.version_stylesheets(self.root, self.html)
        self.assertEqual(built, styles.version_stylesheets(self.root, self.html))
        self.assertIn('href="./docs.html"', built)
        self.assertIn(styles.style_urls(self.root)["site.css"], built)
        self.assertEqual(styles.stylesheet_errors(self.root, ["index.html"]), [])
        remote = '<link rel="stylesheet" href="https://example.invalid/private.css">'
        self.assertEqual(styles.version_stylesheets(self.root, remote), remote)

    def test_changed_bytes_change_identity_and_reject_stale_build(self):
        before = styles.style_urls(self.root)
        (self.root / "gallery/site.css").write_text("body { color: #52606d }")
        after = styles.style_urls(self.root)
        self.assertNotEqual(before["site.css"], after["site.css"])
        self.assertEqual(before["content.css"], after["content.css"])
        self.assertEqual(len(styles.stylesheet_errors(self.root, ["index.html"])), 2)

    def test_unversioned_wrong_and_remote_styles_refused(self):
        for url in ("./site.css", "./site.css?v=old", "https://example.invalid/site.css"):
            self.page.write_text('<link rel="stylesheet" href="' + url + '">')
            self.assertEqual(len(styles.stylesheet_errors(self.root, ["index.html"])), 1)

    def test_missing_link_or_built_styles_refused(self):
        self.page.write_text('<link rel="preload" href="./site.css">')
        self.assertEqual(len(styles.stylesheet_errors(self.root, ["index.html"])), 1)
        self.page.write_text(styles.version_stylesheets(self.root, self.html))
        (self.root / "dist/site.css").unlink()
        self.assertEqual(len(styles.stylesheet_errors(self.root, ["index.html"])), 1)

    def test_only_reviewed_scripts_are_versioned_and_missing_load_remains_missing(self):
        html = '<script src="./site.js"></script><script src="./content.js"></script>'
        built = styles.version_scripts(self.root, html)
        self.assertIn('src="' + styles.script_url(self.root) + '"', built)
        self.assertIn('src="' + styles.script_url(self.root, "content.js") + '"', built)
        unknown = '<script src="./private.js"></script>'
        self.assertEqual(styles.version_scripts(self.root, unknown), unknown)
        self.assertEqual(styles.version_scripts(self.root, built), built)
        self.assertEqual(styles.version_scripts(self.root, "no script"), "no script")
        self.page.write_text(built)
        self.assertEqual(styles.script_errors(self.root, ["index.html"]), [])

    def test_heading_script_changes_reject_stale_script_and_cache_url(self):
        self.page.write_text(styles.version_scripts(self.root, '<script src="./content.js"></script>'))
        old = styles.script_url(self.root, "content.js")
        (self.root / "gallery/content.js").write_text("// revised heading fixture")
        self.assertNotEqual(old, styles.script_url(self.root, "content.js"))
        self.assertEqual(len(styles.script_errors(self.root, ["index.html"])), 2)
        with self.assertRaises(ValueError):
            styles.script_url(self.root, "private.js")

    def test_control_byte_changes_reject_old_url_and_old_built_bytes(self):
        self.page.write_text(styles.version_scripts(self.root, '<script src="./site.js"></script>'))
        old = styles.script_url(self.root)
        (self.root / "gallery/site.js").write_text("// revised shared fixture")
        self.assertNotEqual(old, styles.script_url(self.root))
        self.assertEqual(len(styles.script_errors(self.root, ["index.html"])), 2)
        for url in ("./site.js", "./site.js?v=old", "./site.js#stale", "https://example.invalid/site.js"):
            self.page.write_text('<script src="' + url + '"></script>')
            self.assertIn("index.html: stale or unreviewed shared script URL",
                          styles.script_errors(self.root, ["index.html"]))


if __name__ == "__main__":
    unittest.main()
