"""scripts/package-app.sh in --dry-run against a fake minimal .app.

No signing, no keychain, no Apple contact: --dry-run only prints commands and
the identity comes from a fixture helper. COMMANDEM_PACKAGE_SCRIPT lets a
mutation check point the same assertions at a deliberately broken copy.
"""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = Path(os.environ.get("COMMANDEM_PACKAGE_SCRIPT", ROOT / "scripts/package-app.sh"))

IDENT_OK = 'commandem_codesign_identity() { printf "FIXTUREID\\n"; }\n'
IDENT_NONE = "commandem_codesign_identity() { return 1; }\n"
IDENT_ADHOC = 'commandem_codesign_identity() { printf -- "-\\n"; }\n'
PLIST = """<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleShortVersionString</key><string>9.8.7</string>
</dict></plist>
"""
ENTITLEMENTS = '<?xml version="1.0"?><plist version="1.0"><dict/></plist>\n'


class PackageAppTests(unittest.TestCase):
    def run_script(self, *args, identity=IDENT_OK, env_extra=None):
        with tempfile.TemporaryDirectory(prefix="cm-package-") as folder:
            tmp = Path(folder)
            app = tmp / "Commandem.app"
            (app / "Contents/MacOS").mkdir(parents=True)
            (app / "Contents/Info.plist").write_text(PLIST)
            (app / "Contents/MacOS/Commandem").write_text("x")
            (tmp / "ident.sh").write_text(identity)
            (tmp / "e.entitlements").write_text(ENTITLEMENTS)
            env = {
                "PATH": "/usr/bin:/bin",
                "HOME": str(tmp), "LANG": "C", "LC_ALL": "C",
                "COMMANDEM_PACKAGE_IDENTITY_LIB": str(tmp / "ident.sh"),
            }
            env.update(env_extra or {})
            argv = ["/bin/bash", str(SCRIPT),
                    "--app", str(app), "--out", str(tmp / "out"),
                    "--entitlements", str(tmp / "e.entitlements"), *args]
            p = subprocess.run(argv, env=env, capture_output=True, text=True, timeout=30)
            self.assertFalse((tmp / "out").exists(), "dry run must not create output")
            return p

    def commands(self, p):
        return [l for l in p.stdout.splitlines() if l.startswith("+ ")]

    def test_package_dry_run_sequence_and_flags(self):
        p = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr)
        cmds = self.commands(p)
        signs = [i for i, c in enumerate(cmds) if "codesign --force" in c]
        self.assertEqual(len(signs), 2, cmds)
        nested, bundle = (cmds[i] for i in signs)
        self.assertIn("Contents/Helpers/commandem", nested)
        self.assertNotIn("--entitlements", nested)
        self.assertTrue(nested.rstrip().endswith("Contents/Helpers/commandem"), nested)
        self.assertTrue(bundle.rstrip().endswith("stage/Commandem.app"), bundle)
        for c in (nested, bundle):
            self.assertIn("--options runtime", c)
            self.assertIn("--timestamp ", c + " ")
            self.assertNotIn("--timestamp=none", c)
            self.assertIn("FIXTUREID", c)
        self.assertIn("--entitlements", bundle)
        self.assertNotIn("--deep", bundle)
        # embed happens before either signature; verify after both
        embed = next(i for i, c in enumerate(cmds) if "install -m 0755" in c and "Contents/Helpers/commandem" in c)
        self.assertLess(embed, signs[0])
        verify = next(i for i, c in enumerate(cmds) if "codesign --verify --deep --strict" in c)
        self.assertGreater(verify, signs[1])
        self.assertTrue(any("lipo -create" in c for c in cmds))
        self.assertTrue(any("GOARCH=arm64" in c for c in cmds))
        self.assertTrue(any("GOARCH=amd64" in c for c in cmds))
        self.assertIn("/usr/sbin/spctl -a -vv", p.stdout)
        self.assertIn("Commandem-9.8.7-macos-universal.zip", p.stdout)
        self.assertIn("shasum -a 256", p.stdout)

    def test_package_never_mentions_notarytool(self):
        p = self.run_script("--dry-run", env_extra={"COMMANDEM_NOTARIZE_APPROVED": "1"})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertNotIn("notarytool submit", p.stdout)
        self.assertNotIn("stapler", p.stdout)

    def test_notarize_refuses_without_approval(self):
        p = self.run_script("--notarize", "--dry-run", "--version", "9.8.7",
                            env_extra={"COMMANDEM_NOTARY_PROFILE": "p"})
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_NOTARIZE_APPROVED=1", p.stderr)
        self.assertIn("would upload", p.stdout)
        self.assertNotIn("notarytool submit", p.stdout)

    def test_notarize_dry_run_with_approval_prints_but_does_not_run(self):
        p = self.run_script("--notarize", "--dry-run", "--version", "9.8.7",
                            env_extra={"COMMANDEM_NOTARIZE_APPROVED": "1",
                                       "COMMANDEM_NOTARY_PROFILE": "prof"})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("+ xcrun notarytool submit", p.stdout)
        self.assertIn("--keychain-profile prof", p.stdout)
        self.assertIn("+ xcrun stapler staple", p.stdout)

    def test_notarize_needs_profile(self):
        p = self.run_script("--notarize", "--dry-run", "--version", "9.8.7",
                            env_extra={"COMMANDEM_NOTARIZE_APPROVED": "1"})
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_NOTARY_PROFILE", p.stderr)
        self.assertNotIn("notarytool submit", p.stdout)

    def test_missing_identity_refused(self):
        for ident in (IDENT_NONE, IDENT_ADHOC):
            p = self.run_script("--dry-run", identity=ident)
            self.assertNotEqual(p.returncode, 0)
            self.assertIn("no Developer ID signing identity", p.stderr)
            self.assertNotIn("codesign --force", p.stdout)


if __name__ == "__main__":
    unittest.main()
