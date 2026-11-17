#!/usr/bin/env python3
"""build.sh must not copy a stale unlicensed bundle left in a long-lived .build dir,
and both build.sh and package-app.sh must run the packaged-app licence check."""
import os
import subprocess
import tempfile
import unittest

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
COPY = os.path.join(ROOT, "menubar", "copy-resource-bundles.sh")


class CopyResourceBundles(unittest.TestCase):
    def test_stale_unlicensed_bundles_are_skipped_and_others_copied(self):
        with tempfile.TemporaryDirectory() as tmp:
            src, dest = os.path.join(tmp, "release"), os.path.join(tmp, "Resources")
            names = ["SwiftTerm_SwiftTerm.bundle", "TreeSitterGo_TreeSitterGo.bundle",
                     "CodeEditLanguages_CodeEditLanguages.bundle", "CodeEditSymbols_CodeEditSymbols.bundle"]
            for n in names:
                os.makedirs(os.path.join(src, n, "Resources"))
            os.makedirs(dest)
            r = subprocess.run(["bash", "-c", f'source "{COPY}"; copy_resource_bundles "{src}" "{dest}"'],
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            got = sorted(os.listdir(dest))
            self.assertEqual(got, ["SwiftTerm_SwiftTerm.bundle", "TreeSitterGo_TreeSitterGo.bundle"], got)

    def test_build_and_package_scripts_run_the_app_licence_check(self):
        for rel in ("menubar/build.sh", "scripts/package-app.sh"):
            text = open(os.path.join(ROOT, rel)).read()
            self.assertIn("check_no_codeedit_languages.py", text, rel)
        self.assertIn("copy_resource_bundles", open(os.path.join(ROOT, "menubar/build.sh")).read())


if __name__ == "__main__":
    unittest.main()
