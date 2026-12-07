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
FEED = "https://example.invalid/releases/latest/download/appcast.xml"
KEY = "FIXTUREKEY="


def sh(*argv, **kw):
    return subprocess.run(argv, capture_output=True, text=True, **kw)


class VerifyPackageTests(unittest.TestCase):
    def build(self, tmp, helper=True, runtime=True, entitlements=GOOD_ENT,
              feed=True, build_number="4242", exec_helper=True,
              feed_url=FEED, key=KEY, extra_helper=False,
              server=True, server_label="PREVIEW", server_chatty=False,
              app_archs="arm64 x86_64"):
        app = tmp / "Commandem.app"
        (app / "Contents/MacOS").mkdir(parents=True)
        shutil.copy("/usr/bin/true", app / "Contents/MacOS/Commandem")
        plist = {"CFBundleIdentifier": "com.example.fixture",
                 "CFBundleExecutable": "Commandem",
                 "CFBundleShortVersionString": "9.8.7",
                 "CFBundleVersion": build_number}
        if feed:
            plist["SUFeedURL"] = feed_url
            plist["SUPublicEDKey"] = key
        with open(app / "Contents/Info.plist", "wb") as f:
            plistlib.dump(plist, f)
        opts = ["--options", "runtime"] if runtime else []
        if helper:
            (app / "Contents/Helpers").mkdir()
            shutil.copy("/usr/bin/true", app / "Contents/Helpers/commandem")
            os.chmod(app / "Contents/Helpers/commandem", 0o755 if exec_helper else 0o644)
            sh("codesign", "--force", *opts, "--timestamp=none", "--sign", "-",
               str(app / "Contents/Helpers/commandem"))
        if server:
            (app / "Contents/Helpers").mkdir(exist_ok=True)
            srv = app / "Contents/Helpers/commandem-server"
            body = "#!/bin/sh\necho 'commandem-server (%s)' >&2\n" % server_label
            if server_chatty:
                # Like the real server: a long help text after the label, so a reader
                # that stops at the first match closes the pipe while it still writes.
                body += "i=0\nwhile [ $i -lt 4000 ]; do echo 'help line, more help text, more help text' >&2; i=$((i+1)); done\n"
            srv.write_text(body)
            os.chmod(srv, 0o755)
            sh("codesign", "--force", *opts, "--timestamp=none", "--sign", "-", str(srv))
        if extra_helper:
            extra = app / "Contents/Helpers/extra tool"
            shutil.copy("/usr/bin/true", extra)
            r = sh("codesign", "--force", "--timestamp=none", "--sign", "-", str(extra))
            self.assertEqual(r.returncode, 0, r.stderr)
        ent = tmp / "e.entitlements"
        ent.write_text(ENT % entitlements)
        r = sh("codesign", "--force", *opts, "--timestamp=none", "--entitlements",
               str(ent), "--sign", "-", str(app))
        self.assertEqual(r.returncode, 0, r.stderr)
        (tmp / "lipo.sh").write_text('#!/bin/sh\ncase "$2" in */Contents/MacOS/Commandem) echo "%s" ;; *) echo "arm64 x86_64" ;; esac\n' % app_archs)
        (tmp / "lipo.sh").chmod(0o755)
        return app

    def env(self, tmp, stapler_rc=0, spctl_ok=True, feed=FEED, key=KEY):
        """Stub every macOS tool that would touch Apple: no real notarization."""
        (tmp / "stapler.sh").write_text("#!/bin/sh\n[ \"$1\" = validate ] || exit 9\n"
                                        + ("echo 'The validate action worked!'\n" if stapler_rc == 0 else
                                           "echo 'does not have a ticket stapled to it.' >&2\n")
                                        + "exit %d\n" % stapler_rc)
        (tmp / "spctl.sh").write_text("#!/bin/sh\n" + (
            "echo \"$4: accepted\"; echo 'source=Notarized Developer ID'; exit 0\n" if spctl_ok else
            "echo \"$4: rejected\"; echo 'source=no usable signature'; exit 3\n"))
        (tmp / "key.txt").write_text(key + "\n")
        for n in ("stapler.sh", "spctl.sh"):
            (tmp / n).chmod(0o755)
        return {"PATH": "/usr/bin:/bin:/usr/sbin", "HOME": str(tmp), "LANG": "C",
                "COMMANDEM_VERIFY_LIPO": str(tmp / "lipo.sh"),
                "COMMANDEM_VERIFY_SKIP_LICENSE": "1",
                "COMMANDEM_VERIFY_STAPLER": str(tmp / "stapler.sh"),
                "COMMANDEM_VERIFY_SPCTL": str(tmp / "spctl.sh"),
                "COMMANDEM_VERIFY_KEYFILE": str(tmp / "key.txt"),
                "COMMANDEM_APPCAST_URL": feed}

    def verify(self, build_kw=None, env_kw=None, args=("--pre-notarization",)):
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            app = self.build(tmp, **(build_kw or {}))
            return subprocess.run(["/bin/bash", str(SCRIPT), "--allow-adhoc", *args, "--app", str(app)],
                                  env=self.env(tmp, **(env_kw or {})), capture_output=True, text=True, timeout=60)

    def verify_zip(self, build_kw=None, env_kw=None, args=(), sha=True, corrupt_sha=False):
        """Release mode: zip the fixture app and check the zip, as release day does."""
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            (tmp / "stage").mkdir()
            app = self.build(tmp / "stage", **(build_kw or {}))
            shutil.copy(tmp / "stage/lipo.sh", tmp / "lipo.sh")
            zp = tmp / "Commandem-9.8.7-macos-arm64.zip"
            r = sh("ditto", "-c", "-k", "--keepParent", str(app), str(zp))
            self.assertEqual(r.returncode, 0, r.stderr)
            if sha:
                digest = sh("shasum", "-a", "256", str(zp)).stdout.split()[0]
                (tmp / (zp.name + ".sha256")).write_text(("0" * 64 if corrupt_sha else digest) + "  " + zp.name + "\n")
            return subprocess.run(["/bin/bash", str(SCRIPT), "--allow-adhoc", "--zip", str(zp), *args],
                                  env=self.env(tmp, **(env_kw or {})), capture_output=True, text=True, timeout=60)

    def test_release_zip_rejects_extra_helper_without_runtime(self):
        result = self.verify_zip(build_kw={"extra_helper": True})
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("Contents/Helpers/extra tool", result.stdout)
        self.assertIn("hardened runtime", result.stdout)

    def test_good_package_passes(self):
        p = self.verify()
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        self.assertIn("AD-HOC", p.stdout)  # loud, never silent

    def test_thin_main_app_fails_with_universal_helpers(self):
        for verify, args in ((self.verify, ("--pre-notarization", "--require-universal")),
                             (self.verify_zip, ())):
            with self.subTest(mode=verify.__name__):
                result = verify(build_kw={"app_archs": "arm64"}, args=args)
                self.assertNotEqual(result.returncode, 0, result.stdout)
                self.assertIn("app executable must contain arm64 and x86_64", result.stdout)

    def test_thin_tester_app_passes_staged_check(self):
        result = self.verify(build_kw={"app_archs": "arm64"})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_missing_embedded_cli_fails(self):
        p = self.verify(build_kw=dict(helper=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("Contents/Helpers/commandem", p.stdout + p.stderr)

    def test_missing_embedded_server_fails(self):
        p = self.verify(build_kw=dict(server=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("Contents/Helpers/commandem-server", p.stdout + p.stderr)

    def test_long_help_that_says_preview_first_passes(self):
        # Regression: `-h | grep -q PREVIEW` under pipefail failed when the server kept
        # writing after the match (SIGPIPE), so a correct package read as a failure.
        p = self.verify(build_kw=dict(server_chatty=True))
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        self.assertIn("embedded server -h says PREVIEW", p.stdout)

    def test_server_that_does_not_say_preview_fails(self):
        p = self.verify(build_kw=dict(server_label="GA"))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("PREVIEW", p.stdout + p.stderr)

    def test_non_executable_cli_fails(self):
        p = self.verify(build_kw=dict(exec_helper=False))
        self.assertNotEqual(p.returncode, 0)

    def test_no_hardened_runtime_fails(self):
        p = self.verify(build_kw=dict(runtime=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("hardened runtime", p.stdout + p.stderr)

    def test_debug_entitlement_fails(self):
        p = self.verify(build_kw=dict(entitlements=GOOD_ENT + "<key>com.apple.security.get-task-allow</key><true/>"))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("get-task-allow", p.stdout + p.stderr)

    def test_library_validation_exception_fails(self):
        p = self.verify(build_kw=dict(entitlements=GOOD_ENT + "<key>com.apple.security.cs.disable-library-validation</key><true/>"))
        self.assertNotEqual(p.returncode, 0)

    def test_missing_update_feed_fails(self):
        p = self.verify(build_kw=dict(feed=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("SUFeedURL", p.stdout + p.stderr)

    def test_non_numeric_build_number_fails(self):
        p = self.verify(build_kw=dict(build_number="1.2-dev"))
        self.assertNotEqual(p.returncode, 0)

    def test_adhoc_refused_without_flag(self):
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            app = self.build(tmp)
            env = self.env(tmp)
            p = subprocess.run(["/bin/bash", str(SCRIPT), "--pre-notarization", "--app", str(app)],
                               env=env, capture_output=True, text=True, timeout=60)
            self.assertNotEqual(p.returncode, 0)

    # --- release mode (gap 5): cannot pass an app that is not notarized ---

    def test_release_mode_passes_when_notarized_and_stapled(self):
        p = self.verify_zip()
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        self.assertIn("stapler validate: ticket stapled", p.stdout)
        self.assertIn("Notarized Developer ID", p.stdout)

    def test_release_mode_fails_when_not_stapled(self):
        p = self.verify_zip(env_kw=dict(stapler_rc=65))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("stapler validate failed", p.stdout)

    def test_release_mode_fails_when_spctl_rejects(self):
        p = self.verify_zip(env_kw=dict(spctl_ok=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("spctl does not accept", p.stdout)

    def test_pre_notarization_mode_reports_but_does_not_fail(self):
        p = self.verify(env_kw=dict(stapler_rc=65, spctl_ok=False))
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        self.assertIn("INFO  stapler validate", p.stdout)

    def test_release_mode_requires_the_zip(self):
        with tempfile.TemporaryDirectory(prefix="cm-verify-") as folder:
            tmp = Path(folder)
            app = self.build(tmp)
            p = subprocess.run(["/bin/bash", str(SCRIPT), "--allow-adhoc", "--app", str(app)],
                               env=self.env(tmp), capture_output=True, text=True, timeout=60)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("--zip", p.stdout)

    def test_release_mode_checks_the_zip_not_the_stage(self):
        # the app inside the zip lacks the hardened runtime; a good stage app elsewhere must not mask it
        p = self.verify_zip(build_kw=dict(runtime=False))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("hardened runtime", p.stdout)

    def test_zip_must_match_its_sha256(self):
        p = self.verify_zip(corrupt_sha=True)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("SHA-256 differs", p.stdout)
        p = self.verify_zip(sha=False)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn(".sha256", p.stdout)

    def test_feed_must_be_the_configured_release_feed(self):
        # the Nov 18 package carried an invalid placeholder feed and passed the old https-only check
        p = self.verify_zip(build_kw=dict(feed_url="https://downloads.invalid/appcast.xml"))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("not the configured release feed", p.stdout)
        p = self.verify(build_kw=dict(feed_url="https://downloads.invalid/appcast.xml"))
        self.assertNotEqual(p.returncode, 0)

    def test_public_key_must_match_the_committed_key(self):
        p = self.verify_zip(build_kw=dict(key="SOMEOTHERKEY="))
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("does not match the committed Sparkle public key", p.stdout)

    def test_committed_key_file_is_the_one_used_by_default(self):
        key = (ROOT / "release/sparkle-public-ed-key").read_text().strip()
        self.assertTrue(key.endswith("="))
        text = SCRIPT.read_text()
        self.assertIn("release/sparkle-public-ed-key", text)


if __name__ == "__main__":
    unittest.main()
