"""scripts/verify-package.sh against real, tiny, ad-hoc signed fixture apps.

No Apple contact and no keychain: fixtures are signed ad-hoc ("-") with
codesign, and the script is run with --allow-adhoc. Each negative case breaks
exactly one property and must fail for that reason; the good case must pass,
so the check can be seen both red and green. COMMANDEM_VERIFY_SCRIPT points the
same assertions at a mutant copy.
"""
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = Path(os.environ.get("COMMANDEM_VERIFY_SCRIPT", ROOT / "scripts/verify-package.sh"))
ENT = """<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>%s</dict></plist>
"""
GOOD_ENT = "<key>com.apple.security.device.audio-input</key><true/>"


def sh(*argv, **kw):
    return subprocess.run(argv, capture_output=True, text=True, **kw)


class VerifyPackageTests(unittest.TestCase):
    def build(self, tmp, helper=True, runtime=True, entitlements=GOOD_ENT,
              feed=True, build_number="4242", exec_helper=True):
        app = tmp / "Commandem.app"
        (app / "Contents/MacOS").mkdir(parents=True)
        shutil.copy("/usr/bin/true", app / "Contents/MacOS/Commandem")
        plist = {"CFBundleIdentifier": "com.example.fixture",
                 "CFBundleExecutable": "Commandem",
                 "CFBundleShortVersionString": "9.8.7",
                 "CFBundleVersion": build_number}
        if feed:
            plist["SUFeedURL"] = "https://example.invalid/appcast.xml"
            plist["SUPublicEDKey"] = "FIXTUREKEY="
        with open(app / "Contents/Info.plist", "wb") as f:
            plistlib.dump(plist, f)
        opts = ["--options", "runtime"] if runtime else []
        if helper:
            (app / "Contents/Helpers").mkdir()
            shutil.copy("/usr/bin/true", app / "Contents/Helpers/commandem")
            os.chmod(app / "Contents/Helpers/commandem", 0o755 if exec_helper else 0o644)
            sh("codesign", "--force", *opts, "--timestamp=none", "--sign", "-",
               str(app / "Contents/Helpers/commandem"))
        ent = tmp / "e.entitlements"
        ent.write_text(ENT % entitlements)
        r = sh("codesign", "--force", *opts, "--timestamp=none", "--entitlements",
               str(ent), "--sign", "-", str(app))
        self.assertEqual(r.returncode, 0, r.stderr)
        (tmp / "lipo.sh").write_text('#!/bin/sh\necho "arm64 x86_64"\n')
        (tmp / "lipo.sh").chmod(0o755)
        return app

    def verify(self, **kw):
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            app = self.build(tmp, **kw)
            env = {"PATH": "/usr/bin:/bin:/usr/sbin", "HOME": str(tmp), "LANG": "C",
                   "COMMANDEM_VERIFY_LIPO": str(tmp / "lipo.sh"),
                   "COMMANDEM_VERIFY_SKIP_LICENSE": "1"}
            return subprocess.run(["/bin/bash", str(SCRIPT), "--allow-adhoc", "--app", str(app)],
                                  env=env, capture_output=True, text=True, timeout=60)

    def test_good_package_passes(self):
        p = self.verify()
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        self.assertIn("AD-HOC", p.stdout)  # loud, never silent

    def test_missing_embedded_cli_fails(self):
        p = self.verify(helper=False)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("Contents/Helpers/commandem", p.stdout + p.stderr)

    def test_non_executable_cli_fails(self):
        p = self.verify(exec_helper=False)
        self.assertNotEqual(p.returncode, 0)

    def test_no_hardened_runtime_fails(self):
        p = self.verify(runtime=False)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("hardened runtime", p.stdout + p.stderr)

    def test_debug_entitlement_fails(self):
        p = self.verify(entitlements=GOOD_ENT + "<key>com.apple.security.get-task-allow</key><true/>")
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("get-task-allow", p.stdout + p.stderr)

    def test_library_validation_exception_fails(self):
        p = self.verify(entitlements=GOOD_ENT + "<key>com.apple.security.cs.disable-library-validation</key><true/>")
        self.assertNotEqual(p.returncode, 0)

    def test_missing_update_feed_fails(self):
        p = self.verify(feed=False)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("SUFeedURL", p.stdout + p.stderr)

    def test_non_numeric_build_number_fails(self):
        p = self.verify(build_number="1.2-dev")
        self.assertNotEqual(p.returncode, 0)

    def test_adhoc_refused_without_flag(self):
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            app = self.build(tmp)
            env = {"PATH": "/usr/bin:/bin:/usr/sbin", "HOME": str(tmp), "LANG": "C",
                   "COMMANDEM_VERIFY_LIPO": str(tmp / "lipo.sh"),
                   "COMMANDEM_VERIFY_SKIP_LICENSE": "1"}
            p = subprocess.run(["/bin/bash", str(SCRIPT), "--app", str(app)],
                               env=env, capture_output=True, text=True, timeout=60)
            self.assertNotEqual(p.returncode, 0)


if __name__ == "__main__":
    unittest.main()
