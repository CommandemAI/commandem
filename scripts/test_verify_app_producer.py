"""Hermetic checks of the actual make recipe, without building or installing."""
import json
import cli_receipt_test_fixture
import os
from pathlib import Path
import plistlib
import shutil
import struct
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class VerifyAppProducerTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="cmverify")
        self.addCleanup(self.temporary.cleanup)
        self.folder = Path(self.temporary.name).resolve()
        self.repo = self.folder / "repo"
        self.repo.mkdir()
        self.home = self.folder / "home"
        self.home.mkdir()
        self.bin = self.folder / "bin"
        self.bin.mkdir()
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(HOME=str(self.home), GIT_CONFIG_GLOBAL=os.devnull,
                        GIT_CONFIG_NOSYSTEM="1", PATH=str(self.bin) + ":" + os.environ["PATH"])
        self.git("init", "-q")
        self.git("config", "user.name", "Fixture")
        self.git("config", "user.email", "fixture@users.noreply.github.com")
        (self.repo / "seed").write_text("synthetic\n")
        self.git("add", "seed")
        self.git("commit", "-qm", "fixture")
        self.commit = self.git("rev-parse", "HEAD").strip()
        self.state = self.repo / ".git/commandem-hook"
        self.state.mkdir()
        self.producer = self.state / "build-tree"
        self.git("worktree", "add", "--detach", "-q", str(self.producer), self.commit)
        self.bundle = self.producer / "menubar/.build/Commandem.app"
        self.installed = self.folder / "installed/Commandem.app"
        self.primary = self.repo / "menubar/.build/Commandem.app"
        for bundle in (self.bundle, self.installed, self.primary):
            self.app(bundle)
        self.marker = self.state / "last-installed-swift-sha"
        self.marker.write_text(self.commit + "\n")
        scripts = self.repo / "scripts"
        scripts.mkdir()
        for name in ("verify-architectures.py", "verify-app-producer.py"):
            if (ROOT / "scripts" / name).exists():
                shutil.copyfile(ROOT / "scripts" / name, scripts / name)
        # Only the installed path is redirected. The production targets,
        # architecture scanner, CLI check and shell control flow are unchanged.
        makefile = (ROOT / "Makefile").read_text()
        self.assertIn("/Applications/Commandem.app", makefile)
        (self.repo / "Makefile").write_text(makefile.replace(
            "/Applications/Commandem.app", str(self.installed)))
        version = self.git("describe", "--tags", "--dirty", "--always").strip()
        self.cli = self.bin / "commandem"
        self.cli.write_text("#!/bin/sh\necho 'commandem " + version + "'\n")
        self.cli.chmod(0o700)
        codesign = self.bin / "codesign"
        codesign.write_text("""#!/usr/bin/env python3
import os, sys
mode = os.environ.get('VERIFY_FIXTURE_SIGNATURE', 'healthy')
args = sys.argv[1:]
if '--verify' in args:
    if mode == 'marker-change':
        with open(os.environ['VERIFY_FIXTURE_MARKER'], 'w') as marker:
            marker.write('0' * 40 + '\\n')
    raise SystemExit(1 if mode == 'invalid' else 0)
if '-dvv' in args:
    print('Signature=adhoc' if mode == 'adhoc' else 'Authority=Fixture signing identity', file=sys.stderr)
    raise SystemExit(1 if mode == 'details-failed' else 0)
if '-r-' in args:
    identity = 'other' if mode == 'different-requirement' and 'build-tree' in args[-1] else 'fixture'
    print('designated => identifier "' + identity + '" and anchor test')
    raise SystemExit(0)
raise SystemExit(1)
""")
        codesign.chmod(0o700)
        cli_receipt_test_fixture.prepare(self)

    def git(self, *args):
        result = subprocess.run(["git", "-C", str(self.repo), *args], env=self.env,
                                capture_output=True, text=True, timeout=15)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def app(self, bundle):
        contents = bundle / "Contents"
        executable = contents / "MacOS/Commandem"
        executable.parent.mkdir(parents=True)
        # A synthetic arm64 Mach-O header readable by lipo; never executable.
        executable.write_bytes(struct.pack("<8I", 0xFEEDFACF, 0x0100000C,
                                           0, 2, 0, 0, 0, 0))
        (contents / "Info.plist").write_bytes(plistlib.dumps({"CommandemGitCommit": self.commit}))

    def make(self):
        result = subprocess.run(["/usr/bin/make", "verify-install", "GOBINDIR=" + str(self.bin)],
                                cwd=self.repo, env=self.env, capture_output=True,
                                text=True, timeout=30)
        evidence = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
        if evidence:
            directory = Path(evidence) / self._testMethodName
            directory.mkdir(mode=0o700)
            for name, value in (("stdout.log", result.stdout), ("stderr.log", result.stderr)):
                with (directory / name).open("x") as stream:
                    stream.write(value)
            with (directory / "RESULT.json").open("x") as stream:
                json.dump({"argv": result.args, "exit": result.returncode,
                           "fixture_only": True, "real_build_install_or_provider": False}, stream)
        return result

    def assertRefused(self, result, message):
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn(message, result.stdout + result.stderr)

    def test_correct_producer_ignores_stale_primary_package(self):
        (self.primary / "Contents/MacOS/Commandem").write_bytes(b"stale primary package")
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("architecture PASS:", result.stdout)
        self.assertIn("cli: compiler-selected Go/embed inputs are compatible", result.stdout)

    def test_matching_primary_and_actual_producer_is_healthy(self):
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_installed_executable_mismatch_refuses(self):
        (self.installed / "Contents/MacOS/Commandem").write_bytes(
            (self.installed / "Contents/MacOS/Commandem").read_bytes() + b"different")
        self.assertRefused(self.make(), "installed app differs")

    def test_missing_producer_marker_refuses_even_with_matching_primary(self):
        self.marker.unlink()
        self.assertRefused(self.make(), "producer")

    def test_invalid_marker_refuses(self):
        self.marker.write_text("not-a-commit\n")
        self.assertRefused(self.make(), "producer")

    def test_missing_producer_bundle_refuses(self):
        shutil.rmtree(self.bundle)
        self.assertRefused(self.make(), "producer")

    def test_unbound_producer_head_refuses(self):
        self.marker.write_text("0" * 40 + "\n")
        self.assertRefused(self.make(), "producer")

    def test_producer_info_mismatch_refuses(self):
        (self.bundle / "Contents/Info.plist").write_bytes(
            plistlib.dumps({"CommandemGitCommit": "0" * 40}))
        self.assertRefused(self.make(), "producer")

    def test_installed_info_mismatch_refuses(self):
        (self.installed / "Contents/Info.plist").write_bytes(
            plistlib.dumps({"CommandemGitCommit": "0" * 40}))
        self.assertRefused(self.make(), "installed")

    def test_symlink_producer_marker_refuses(self):
        self.marker.unlink()
        destination = self.folder / "marker"
        destination.write_text(self.commit + "\n")
        self.marker.symlink_to(destination)
        self.assertRefused(self.make(), "producer")

    def test_different_repository_producer_refuses(self):
        foreign = self.folder / "foreign"
        subprocess.run(["git", "init", "-q", str(foreign)], env=self.env,
                       check=True, capture_output=True, timeout=15)
        (self.producer / ".git").write_text("gitdir: " + str(foreign / ".git") + "\n")
        self.assertRefused(self.make(), "repository")

    def test_modified_tracked_producer_inputs_refuse(self):
        (self.producer / "seed").write_text("changed tracked input\n")
        self.assertRefused(self.make(), "modified tracked inputs")

    def test_redirected_producer_bundle_refuses(self):
        parked = self.folder / "parked.app"
        self.bundle.rename(parked)
        self.bundle.symlink_to(parked)
        self.assertRefused(self.make(), "redirected")

    def test_producer_change_during_verification_refuses(self):
        self.env["VERIFY_FIXTURE_SIGNATURE"] = "marker-change"
        self.env["VERIFY_FIXTURE_MARKER"] = str(self.marker)
        self.assertRefused(self.make(), "changed during verification")

    def test_invalid_installed_signature_refuses(self):
        self.env["VERIFY_FIXTURE_SIGNATURE"] = "invalid"
        self.assertRefused(self.make(), "codesign")

    def test_adhoc_signature_refuses(self):
        self.env["VERIFY_FIXTURE_SIGNATURE"] = "adhoc"
        self.assertRefused(self.make(), "ad-hoc")

    def test_signing_details_failure_refuses(self):
        self.env["VERIFY_FIXTURE_SIGNATURE"] = "details-failed"
        self.assertRefused(self.make(), "signing")

    def test_signing_requirement_mismatch_refuses(self):
        self.env["VERIFY_FIXTURE_SIGNATURE"] = "different-requirement"
        self.assertRefused(self.make(), "signing requirement")

    def test_cli_version_mismatch_still_refuses(self):
        self.cli.write_text("#!/bin/sh\necho 'commandem incorrect'\n")
        self.assertRefused(self.make(), "installed CLI does not match")

    def test_nested_intel_binary_still_refuses(self):
        nested = self.installed / "Contents/Resources/helper"
        nested.parent.mkdir()
        nested.write_bytes(struct.pack("<8I", 0xFEEDFACF, 0x01000007, 3, 2, 0, 0, 0, 0))
        self.assertRefused(self.make(), "Rosetta dependency")


if __name__ == "__main__":
    unittest.main()
