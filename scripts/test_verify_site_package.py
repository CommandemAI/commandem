"""Exercise package contamination controls through the real website builder."""
import os
from pathlib import Path
import shutil
import tempfile
import unittest
from unittest.mock import patch

from verify_site_package import (ROOT, isolated_build, inventory_errors,
                                 output_inventory, verify_package)


class SitePackageTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.environment = patch.dict(os.environ, {
            "COMMANDEM_RECIPE_REGISTRY": "https://registry.invalid/cli",
            "POLARIS_RECIPE_REGISTRY": "https://registry.invalid/legacy",
        })
        cls.environment.start()
        cls.addClassCleanup(cls.environment.stop)
        cls.build = isolated_build(ROOT)
        cls.expected = cls.build.__enter__()
        cls.addClassCleanup(cls.build.__exit__, None, None, None)

    def setUp(self):
        folder = tempfile.TemporaryDirectory(prefix="commandem-site-package-test-")
        self.addCleanup(folder.cleanup)
        self.output = Path(folder.name) / "dist"
        shutil.copytree(self.expected, self.output)

    def verdict(self):
        before = output_inventory(self.output)
        errors = verify_package(ROOT, self.output)
        self.assertEqual(output_inventory(self.output), before,
                         "the verifier must preserve even a contaminated package")
        return errors

    def test_real_clean_build_passes(self):
        self.assertEqual(self.verdict(), [])

    def test_storefront_uses_same_origin_registry_with_cli_overrides(self):
        storefront = (self.output / "storefront.html").read_text()
        self.assertIn("/api/registry", storefront)
        self.assertNotIn("registry.invalid", storefront)

    def test_extra_unreviewed_file_is_rejected_and_preserved(self):
        (self.output / "packaging-control.txt").write_text("not a publication input")
        self.assertEqual(self.verdict(), ["unexpected output: packaging-control.txt"])

    def test_stale_page_is_rejected_and_preserved(self):
        (self.output / "capabilities.html").write_text("previous build")
        self.assertEqual(self.verdict(), ["changed output: capabilities.html"])

    def test_missing_asset_is_rejected(self):
        (self.output / "favicon.svg").unlink()
        self.assertEqual(self.verdict(), ["missing output: favicon.svg"])

    def test_stale_recipe_export_is_rejected(self):
        (self.output / "recipes.json").write_text('{"recipes":[],"count":0}')
        self.assertEqual(self.verdict(), ["changed output: recipes.json"])

    def test_nested_extra_file_is_rejected(self):
        folder = self.output / "unreviewed"
        folder.mkdir()
        (folder / "note.txt").write_text("not an asset")
        self.assertEqual(self.verdict(), ["unexpected output: unreviewed/note.txt"])

    def test_file_and_directory_links_are_refused(self):
        for name, target in (("linked-file", self.output / "index.html"),
                             ("linked-directory", self.output / "shots")):
            with self.subTest(name=name):
                link = self.output / name
                link.symlink_to(target)
                try:
                    with self.assertRaisesRegex(ValueError, "linked"):
                        output_inventory(self.output)
                finally:
                    link.unlink()

    def test_renaming_a_file_is_missing_and_extra(self):
        expected = output_inventory(self.output)
        (self.output / "favicon.svg").rename(self.output / "old-favicon.svg")
        self.assertEqual(inventory_errors(expected, output_inventory(self.output)),
                         ["missing output: favicon.svg", "unexpected output: old-favicon.svg"])


if __name__ == "__main__":
    unittest.main()
