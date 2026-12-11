"""scripts/make-dmg.sh against a stub .app and stub Apple tools.

Builds a real DMG with hdiutil from a fake minimal app. `xcrun` is a stub on
PATH that records every call and fails the test when notarytool or stapler is
reached. Nothing is signed with a real identity, notarized or uploaded.
COMMANDEM_DMG_SCRIPT points the same assertions at a deliberately broken copy.
"""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = Path(os.environ.get("COMMANDEM_DMG_SCRIPT", ROOT / "scripts/make-dmg.sh"))
IDENT_OK = 'commandem_codesign_identity() { printf "FIXTUREID\\n"; }\n'
PLIST = """<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleShortVersionString</key><string>9.8.7</string>
<key>CFBundleVersion</key><string>4242</string>
</dict></plist>
"""


class MakeDmgTests(unittest.TestCase):
    def run_script(self, *args, env_extra=None, with_zip=True):
        with tempfile.TemporaryDirectory(prefix="cm-dmg-") as folder:
            tmp = Path(folder)
            app = tmp / "Commandem.app"
            (app / "Contents/MacOS").mkdir(parents=True)
            (app / "Contents/Info.plist").write_text(PLIST)
            (app / "Contents/MacOS/Commandem").write_bytes(b"stub")
            out = tmp / "out"
            out.mkdir()
            if with_zip:
                z = out / "Commandem-9.8.7-b4242-macos-arm64.zip"
                z.write_bytes(b"zip")
                (out / (z.name + ".sha256")).write_text("deadbeef  %s\n" % z.name)
            fake = tmp / "bin"
            fake.mkdir()
            calls = tmp / "calls.log"
            (fake / "xcrun").write_text('#!/bin/sh\necho "xcrun $*" >> "%s"\nexit 97\n' % calls)
            (fake / "lipo").write_text('#!/bin/sh\necho arm64\n')
            for n in ("xcrun", "lipo"):
                (fake / n).chmod(0o755)
            ident = tmp / "ident.sh"
            ident.write_text(IDENT_OK)
            env = {k: v for k, v in os.environ.items()
                   if not k.startswith("COMMANDEM_")}
            env.update({"PATH": "%s:%s" % (fake, env["PATH"]),
                        "COMMANDEM_PACKAGE_IDENTITY_LIB": str(ident),
                        "COMMANDEM_PACKAGE_LIPO": str(fake / "lipo")})
            env.update(env_extra or {})
            p = subprocess.run(["bash", str(SCRIPT), "--version", "9.8.7", "--app", str(app), "--out", str(out), *args],
                               env=env, capture_output=True, text=True, timeout=300)
            dmgs = sorted(out.glob("*.dmg"))
            listing = None
            if dmgs:
                mnt = tmp / "mnt"
                mnt.mkdir()
                subprocess.run(["hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", str(mnt), str(dmgs[0])],
                               check=True, capture_output=True)
                try:
                    listing = {
                        "app": (mnt / "Commandem.app/Contents/Info.plist").exists(),
                        "link": os.readlink(mnt / "Applications") if (mnt / "Applications").is_symlink() else None,
                    }
                finally:
                    subprocess.run(["hdiutil", "detach", "-force", str(mnt)], capture_output=True)
            return p, dmgs, listing, calls, out

    def test_dry_run_builds_dmg_with_app_and_applications_link(self):
        p, dmgs, listing, calls, out = self.run_script("--dry-run", "--notarize")
        self.assertEqual(p.returncode, 0, p.stderr + p.stdout)
        self.assertEqual([d.name for d in dmgs], ["Commandem-9.8.7-b4242-macos-arm64.dmg"])
        self.assertTrue(listing["app"])
        self.assertEqual(listing["link"], "/Applications")

    def test_dry_run_never_invokes_notarytool(self):
        p, dmgs, listing, calls, out = self.run_script("--dry-run", "--notarize",
                                                       env_extra={"COMMANDEM_NOTARY_PROFILE": "prof-x"})
        self.assertEqual(p.returncode, 0, p.stderr + p.stdout)
        self.assertFalse(calls.exists(), calls.read_text() if calls.exists() else "")
        self.assertIn("notarytool submit", p.stdout)
        self.assertIn("prof-x", p.stdout)
        self.assertNotIn("FIXTUREID", p.stdout)   # a dry run never looks up the signing identity
        self.assertIn("not looked up", p.stdout)
        self.assertIn(".dmg", p.stdout)

    def test_real_submit_refused_without_approval(self):
        p, dmgs, listing, calls, out = self.run_script("--notarize",
                                                       env_extra={"COMMANDEM_NOTARY_PROFILE": "prof-x"})
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_NOTARIZE_APPROVED", p.stderr)
        self.assertFalse(calls.exists())
        self.assertEqual(dmgs, [])

    def test_real_submit_refused_without_profile(self):
        p, dmgs, listing, calls, out = self.run_script("--notarize",
                                                       env_extra={"COMMANDEM_NOTARIZE_APPROVED": "1",
                                                                  "COMMANDEM_NOTARY_PROFILE": ""})
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_NOTARY_PROFILE", p.stderr)
        self.assertFalse(calls.exists())
        self.assertEqual(dmgs, [])

    def test_release_flow_lists_both_artifacts(self):
        p, dmgs, listing, calls, out = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr + p.stdout)
        self.assertIn("release artifacts", p.stdout)
        self.assertIn("Commandem-9.8.7-b4242-macos-arm64.zip", p.stdout)
        self.assertIn("Commandem-9.8.7-b4242-macos-arm64.dmg", p.stdout)
        self.assertRegex(p.stdout, r"[0-9a-f]{64}  Commandem-9\.8\.7-b4242-macos-arm64\.dmg")
        self.assertIn("deadbeef  Commandem-9.8.7-b4242-macos-arm64.zip", p.stdout)


if __name__ == "__main__":
    unittest.main()
