import unittest
from pathlib import Path
from xml.etree import ElementTree

ROOT = Path(__file__).resolve().parents[1]
NAMESPACE = {"appx": "http://schemas.microsoft.com/appx/manifest/foundation/windows10"}


class WindowsVersionTests(unittest.TestCase):
    def test_checked_in_manifest_matches_release(self):
        version_file = (ROOT / "release/version.env").read_text()
        marketing = next(line.split("=", 1)[1] for line in version_file.splitlines()
                         if line.startswith("MARKETING_VERSION="))
        from windows_version import msix_version
        root = ElementTree.parse(ROOT / "windows/Commandem.WinUI/Package.appxmanifest")
        self.assertEqual(root.find("appx:Identity", NAMESPACE).attrib["Version"], msix_version(marketing))

    def test_betas_final_and_next_patch_sort_in_release_order(self):
        from windows_version import msix_version

        actual = [msix_version(text) for text in ("1.2.0-beta.1", "1.2.0-beta.2", "1.2.0", "1.2.1-beta.1")]
        self.assertEqual(actual, ["1.2.1.0", "1.2.2.0", "1.2.99.0", "1.2.101.0"])
        numeric = [tuple(map(int, version.split("."))) for version in actual]
        self.assertEqual(numeric, sorted(set(numeric)))

    def test_first_beta_is_store_safe(self):
        from windows_version import msix_version

        self.assertEqual(msix_version("1.0.0-beta.1"), "1.0.1.0")
        self.assertEqual(msix_version("1.0.0-beta.7"), "1.0.7.0")
        self.assertEqual(msix_version("1.0.0"), "1.0.99.0")
        self.assertTrue(msix_version("1.0.0-beta.1").endswith(".0"))

    def test_invalid_or_out_of_range_versions_are_refused(self):
        from windows_version import msix_version

        for version in ("1.2.0-beta.0", "1.2.0-beta.99", "1.2.0-rc.1", "1.2.65535", "65536.2.0", "0.2.0"):
            with self.subTest(version=version), self.assertRaises(ValueError):
                msix_version(version)


if __name__ == "__main__":
    unittest.main()
