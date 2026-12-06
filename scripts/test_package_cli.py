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
NOTARIZE = ROOT / "scripts/notarize-cli.sh"
ARCHIVE = "commandem-cli-1.0.0-beta.1-b99-macos-universal.zip"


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
        self.helper.write_text("""#!/bin/sh
[ "$*" = 'version --json' ] || exit 2
printf '{"version":"%s"}\n' "${FIXTURE_VERSION:-1.0.0-beta.1}"
""")
        self.helper.chmod(0o755)
        self.server = self.helper.parent / "commandem-server"
        self.server.write_text("""#!/bin/sh
[ "$*" = '-h' ] || exit 2
printf 'commandem-server (%s)\n' "${FIXTURE_SERVER_LABEL:-PREVIEW}" >&2
""")
        self.server.chmod(0o755)
        self.plist = self.app / "Contents/Info.plist"
        self.write_plist(self.rev)
        self.out = self.root / "out"
        self.bin = self.root / "bin"
        self.bin.mkdir()
        for name, body in {
            "codesign": """
case "$1" in
    --verify) test "${FIXTURE_UNSIGNED:-0}" = 0; exit $? ;;
    -d) ;;
    *) exit 2 ;;
esac
case "${!#}" in
    *.app) subject=app ;;
    *) subject=helper ;;
esac
if [ "$subject" = helper ] && [ "$3" = x86_64 ]; then subject=intel; fi
case "${!#}" in
    *commandem-server) ident=ai.commandem.server ;;
    *) ident=ai.commandem.cli ;;
esac
printf '%s\n' "Identifier=${FIXTURE_IDENTIFIER:-$ident}" >&2
if [ "${FIXTURE_BAD_AUTHORITY:-}" != "$subject" ]; then
    printf '%s\n' 'Authority=Developer ID Application: Fixture' >&2
fi
if [ "${FIXTURE_NO_RUNTIME:-}" != "$subject" ]; then
    printf '%s\n' 'CodeDirectory v=20500 flags=0x10000(runtime) hashes=1+2' >&2
fi
if [ "${FIXTURE_NO_TIMESTAMP:-}" != "$subject" ]; then
    printf '%s\n' 'Timestamp=Nov 24, 2026' >&2
fi
team=TESTTEAM12
[ "${FIXTURE_WRONG_TEAM:-}" != "$subject" ] || team=OTHERTEAM1
printf 'TeamIdentifier=%s\n' "$team" >&2
""",
            "lipo": 'if [ "$1" = -archs ]; then echo "x86_64 arm64"; else cp "$1" "$5"; fi',
            "go": 'printf "\tbuild\tvcs.revision=%s\n\tbuild\tvcs.modified=%s\n" "$FIXTURE_REV" "${FIXTURE_DIRTY:-false}"',
        }.items():
            tool = self.bin / name
            tool.write_text("#!/bin/bash\n" + body + "\n")
            tool.chmod(0o755)
        self.env = dict(os.environ, PATH=f"{self.bin}:/usr/bin:/bin",
                        FIXTURE_REV=self.rev, HOME=str(self.root))

    def write_plist(self, revision):
        self.plist.write_bytes(plistlib.dumps({
            "CFBundleShortVersionString": "1.0.0-beta.1",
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
        archive = self.out / ARCHIVE
        with zipfile.ZipFile(archive) as z:
            self.assertEqual(set(z.namelist()), {"commandem", "commandem-server", "LICENSE", "NOTICE"})
            self.assertEqual(z.read("commandem"), before)
            self.assertEqual(z.read("commandem-server"), self.server.read_bytes())
            for name in ("commandem", "commandem-server"):
                self.assertTrue((z.getinfo(name).external_attr >> 16) & 0o111)
        self.assertEqual(self.helper.read_bytes(), before)
        digest = hashlib.sha256(archive.read_bytes()).hexdigest()
        self.assertEqual(Path(f"{archive}.sha256").read_text(), f"{digest}  {archive.name}\n")

    def test_server_must_print_preview_and_carry_its_own_signature(self):
        result = self.package(FIXTURE_SERVER_LABEL="GA")
        self.assertEqual(result.returncode, 1)
        self.assertIn("PREVIEW", result.stderr)
        self.assertFalse(self.out.exists())
        self.server.unlink()
        result = self.package()
        self.assertEqual(result.returncode, 1)
        self.assertIn("commandem-server", result.stderr)
        self.assertFalse(self.out.exists())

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

    def test_rejects_cli_version_that_differs_from_plist(self):
        result = self.package(FIXTURE_VERSION="1.0.0-beta.1+other")
        self.assertEqual(result.returncode, 1)
        self.assertIn("CLI version", result.stderr)
        self.assertFalse(self.out.exists())

    def test_rejects_invalid_release_signatures(self):
        for env, value, diagnostic in [
            ("FIXTURE_BAD_AUTHORITY", "app", "Developer ID Application"),
            ("FIXTURE_BAD_AUTHORITY", "helper", "Developer ID Application"),
            ("FIXTURE_NO_RUNTIME", "intel", "hardened runtime"),
            ("FIXTURE_NO_TIMESTAMP", "intel", "secure timestamp"),
            ("FIXTURE_WRONG_TEAM", "intel", "Team ID"),
            ("FIXTURE_IDENTIFIER", "incorrect", "ai.commandem.cli"),
        ]:
            with self.subTest(env=env, value=value):
                result = self.package(**{env: value})
                self.assertEqual(result.returncode, 1)
                self.assertIn(diagnostic, result.stderr)
                self.assertFalse(self.out.exists())


class NotarizeCLITests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="commandem-notarize-cli-")
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.archive = self.root / ARCHIVE
        self.archive.write_bytes(b"notarization fixture")
        self.sidecar = Path(f"{self.archive}.sha256")
        digest = hashlib.sha256(self.archive.read_bytes()).hexdigest()
        self.sidecar.write_text(f"{digest}  {ARCHIVE}\n")
        self.calls = self.root / "calls"
        xcrun = self.root / "xcrun"
        xcrun.write_text("""#!/bin/sh
printf '%s\n' "$@" >> "$FIXTURE_CALLS"
[ "$1" = notarytool ] && [ "$2" = submit ] || exit 2
if [ "${FIXTURE_MUTATE:-0}" = 1 ]; then printf corrupt >> "$3"; fi
printf '{"status":"%s","id":"fixture"}\n' "${FIXTURE_STATUS:-Accepted}"
""")
        xcrun.chmod(0o755)
        self.env = dict(os.environ, PATH=f"{self.root}:/usr/bin:/bin",
                        HOME=str(self.root), FIXTURE_CALLS=str(self.calls),
                        COMMANDEM_NOTARIZE_APPROVED="",
                        COMMANDEM_NOTARY_PROFILE="")
        self.approved = dict(COMMANDEM_NOTARIZE_APPROVED="1",
                             COMMANDEM_NOTARY_PROFILE="fixture-profile")

    def notarize(self, *args, **env):
        return subprocess.run(
            ["/bin/bash", NOTARIZE, "--zip", self.archive, *args],
            env=self.env | env, capture_output=True, text=True, timeout=20,
        )

    def test_missing_approval_or_profile_never_calls_xcrun(self):
        for env, diagnostic in [
            ({}, "COMMANDEM_NOTARIZE_APPROVED=1"),
            ({"COMMANDEM_NOTARIZE_APPROVED": "1"}, "COMMANDEM_NOTARY_PROFILE"),
        ]:
            with self.subTest(diagnostic=diagnostic):
                result = self.notarize(**env)
                self.assertEqual(result.returncode, 1)
                self.assertIn(diagnostic, result.stderr)
                self.assertFalse(self.calls.exists())

    def test_approved_dry_run_prints_archive_without_running_xcrun(self):
        result = self.notarize("--dry-run", **self.approved)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("notarytool submit", result.stdout)
        self.assertIn(ARCHIVE, result.stdout)
        self.assertFalse(self.calls.exists())

    def test_approved_submission_preserves_archive_and_sidecar(self):
        before = self.archive.read_bytes(), self.sidecar.read_bytes()
        result = self.notarize(**self.approved)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.calls.read_text().splitlines(), [
            "notarytool", "submit", str(self.archive), "--keychain-profile",
            "fixture-profile", "--wait", "--output-format", "json",
        ])
        self.assertEqual((self.archive.read_bytes(), self.sidecar.read_bytes()), before)

    def test_invalid_submission_is_refused(self):
        result = self.notarize(FIXTURE_STATUS="Invalid", **self.approved)
        self.assertEqual(result.returncode, 1)
        self.assertIn("Invalid", result.stderr)

    def test_checksum_is_required_before_and_after_submission(self):
        result = self.notarize(FIXTURE_MUTATE="1", **self.approved)
        self.assertEqual(result.returncode, 1)
        self.assertIn("checksum", result.stderr)
        self.calls.unlink()
        result = self.notarize(**self.approved)
        self.assertEqual(result.returncode, 1)
        self.assertIn("checksum", result.stderr)
        self.assertFalse(self.calls.exists())


if __name__ == "__main__":
    unittest.main()
