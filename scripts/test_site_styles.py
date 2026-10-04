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


if __name__ == "__main__":
    unittest.main()
