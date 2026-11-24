"""Standalone CLI packaging against a synthetic staged app."""
import hashlib
import os
from pathlib import Path
import plistlib
import subprocess
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts/package-cli.sh"


class PackageCLITests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="commandem-package-cli-")
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.rev = subprocess.check_output(
            ["git", "-C", ROOT, "rev-parse", "HEAD"], text=True
        ).strip()
        self.app = self.root / "Commandem.app"
        self.helper = self.app / "Contents/Helpers/commandem"
        self.helper.parent.mkdir(parents=True)
        self.helper.write_bytes(b"signed CLI fixture")
        self.helper.chmod(0o755)
        self.plist = self.app / "Contents/Info.plist"
        self.write_plist(self.rev)
        self.out = self.root / "out"
        self.bin = self.root / "bin"
        self.bin.mkdir()
        for name, body in {
            "codesign": 'test "${FIXTURE_UNSIGNED:-0}" = 0',
            "lipo": 'if [ "$1" = -archs ]; then echo "x86_64 arm64"; else cp "$1" "$5"; fi',
            "go": 'printf "\tbuild\tvcs.revision=%s\n\tbuild\tvcs.modified=%s\n" "$FIXTURE_REV" "${FIXTURE_DIRTY:-false}"',
        }.items():
            tool = self.bin / name
            tool.write_text("#!/bin/sh\n" + body + "\n")
            tool.chmod(0o755)
        self.env = dict(os.environ, PATH=f"{self.bin}:/usr/bin:/bin",
                        FIXTURE_REV=self.rev, HOME=str(self.root))

    def write_plist(self, revision):
        self.plist.write_bytes(plistlib.dumps({
            "CFBundleShortVersionString": "1.2.0-beta.1",
            "CFBundleVersion": "99",
            "CommandemGitCommit": revision,
        }))

    def package(self, **env):
        return subprocess.run(
            ["/bin/bash", SCRIPT, "--app", self.app, "--out", self.out, "--commit", self.rev],
            env=self.env | env, capture_output=True, text=True, timeout=20,
        )

    def test_archive_reuses_exact_helper_and_has_verifiable_checksum(self):
        before = self.helper.read_bytes()
        result = self.package()
        self.assertEqual(result.returncode, 0, result.stderr)
        archive = self.out / "Commandem-CLI-1.2.0-beta.1-b99-macos-universal.zip"
        with zipfile.ZipFile(archive) as z:
            self.assertEqual(set(z.namelist()), {"commandem", "LICENSE"})
            self.assertEqual(z.read("commandem"), before)
            self.assertTrue((z.getinfo("commandem").external_attr >> 16) & 0o111)
        self.assertEqual(self.helper.read_bytes(), before)
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        self.assertEqual(Path(f"{archive}.sha256").read_text(), f"{digest}  {archive.name}\n")

    def test_rejects_plist_or_cli_from_different_commit(self):
        self.write_plist("0" * 40)
        result = self.package()
        self.assertEqual(result.returncode, 1)
        self.assertIn("app commit", result.stderr)
        self.write_plist(self.rev)
        result = self.package(FIXTURE_REV="0" * 40)
        self.assertEqual(result.returncode, 1)
        self.assertIn("CLI commit", result.stderr)
        self.assertFalse(self.out.exists())

    def test_rejects_unsigned_app_or_dirty_cli(self):
        result = self.package(FIXTURE_UNSIGNED="1")
        self.assertEqual(result.returncode, 1)
        self.assertIn("app signature", result.stderr)
        result = self.package(FIXTURE_DIRTY="true")
        self.assertEqual(result.returncode, 1)
        self.assertIn("clean source", result.stderr)
        self.assertFalse(self.out.exists())


if __name__ == "__main__":
    unittest.main()
