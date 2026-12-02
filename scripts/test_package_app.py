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
<key>CFBundleExecutable</key><string>Commandem</string>
</dict></plist>
"""
FEED = "https://example.invalid/commandem/appcast.xml"
SPARKLE_ENV = {"COMMANDEM_APPCAST_URL": FEED,
               "COMMANDEM_SPARKLE_PUBLIC_KEY": "FIXTUREPUBKEY=",
               "COMMANDEM_BUILD_NUMBER": "4242"}
ENTITLEMENTS = '<?xml version="1.0"?><plist version="1.0"><dict/></plist>\n'


class PackageAppTests(unittest.TestCase):
    def run_script(self, *args, identity=IDENT_OK, env_extra=None, no_sparkle_env=False, script=None, app_archs="arm64", staged_build=None, inferred_build=None, runtime=None, unresolved=False, extra_helper=False, incomplete_signer=False):
        with tempfile.TemporaryDirectory(prefix="cm-package-") as folder:
            tmp = Path(folder)
            app = tmp / "Commandem.app"
            (app / "Contents/MacOS").mkdir(parents=True)
            (app / "Contents/Info.plist").write_text(PLIST)
            magic = bytes.fromhex("cffaedfe")
            (app / "Contents/MacOS/Commandem").write_bytes(magic)
            if extra_helper:
                extra = app / "Contents/Helpers/extra tool"
                extra.parent.mkdir()
                extra.write_bytes(magic)
            (tmp / "lipo.sh").write_text('#!/bin/sh\nprintf "%s\\n" "$FIXTURE_ARCHS"\n')
            fakebin = tmp / "bin"
            fakebin.mkdir()
            (fakebin / "lipo").symlink_to(tmp / "lipo.sh")
            fakeotool = fakebin / "otool"
            fakeotool.write_text("""#!/bin/sh
case "$4" in
  */MacOS/Commandem) printf 'Load command 0\\n cmd LC_MAIN\\n' ;;
  *) printf 'Load command 0\\n cmd LC_ID_DYLIB\\n' ;;
esac
if [ -n "$FIXTURE_DEPENDENCY" ] && [ "${4##*/}" = Commandem ]; then
  printf 'Load command 1\\n cmd LC_RPATH\\n path @executable_path/../Frameworks (offset 12)\\n'
  printf 'Load command 2\\n cmd LC_LOAD_DYLIB\\n name @rpath/%s (offset 24)\\n' "$FIXTURE_DEPENDENCY"
fi
""")
            fakeotool.chmod(0o755)
            (tmp / "lipo.sh").chmod(0o755)
            fw = app / "Contents/Frameworks/Sparkle.framework/Versions/B"
            for rel in ("XPCServices/Installer.xpc", "XPCServices/Downloader.xpc", "Updater.app"):
                executable = fw / rel / "Contents/MacOS" / Path(rel).stem
                executable.parent.mkdir(parents=True)
                executable.write_bytes(magic)
            (fw / "Autoupdate").write_bytes(magic)
            (fw / "Sparkle").write_bytes(magic)
            if runtime and not unresolved:
                (app / "Contents/Frameworks" / runtime).write_bytes(magic)
            (app / "Contents/Frameworks/Sparkle.framework/Versions/Current").symlink_to("B")
            (tmp / "ident.sh").write_text(identity)
            (tmp / "e.entitlements").write_text(ENTITLEMENTS)
            env = {
                "PATH": str(fakebin) + ":/usr/bin:/bin",
                "FIXTURE_ARCHS": app_archs,
                "FIXTURE_DEPENDENCY": runtime or "",
                "HOME": str(tmp), "LANG": "C", "LC_ALL": "C",
                "COMMANDEM_PACKAGE_IDENTITY_LIB": str(tmp / "ident.sh"),
                "COMMANDEM_PACKAGE_LIPO": str(tmp / "lipo.sh"),
                # No release constant by default: the fixture plist's 9.8.7 is
                # the version. test_release_constant_names_the_beta overrides.
                "COMMANDEM_VERSION_ENV": str(tmp / "absent-version.env"),
            }
            if not no_sparkle_env:
                env.update(SPARKLE_ENV)
            env.update(env_extra or {})
            if staged_build is not None:
                staged = tmp / "out/stage/Commandem.app"
                (staged / "Contents/MacOS").mkdir(parents=True)
                staged_plist = PLIST.replace("</dict>", f"<key>CFBundleVersion</key><string>{staged_build}</string></dict>")
                (staged / "Contents/Info.plist").write_text(staged_plist)
                (staged / "Contents/MacOS/Commandem").write_text(app_archs)
            if inferred_build is not None:
                fakegit = fakebin / "git"
                fakegit.write_text('#!/bin/sh\ncase "$*" in\n*rev-parse*) echo false ;;\n*rev-list*) echo ' + str(inferred_build) + ' ;;\n*describe*) echo fixture ;;\n*) exit 97 ;;\nesac\n')
                fakegit.chmod(0o755)
            def output_state():
                return {str(p.relative_to(tmp / "out")): p.read_bytes()
                        for p in (tmp / "out").rglob("*") if p.is_file()}
            if incomplete_signer:
                codesign = fakebin / "codesign"
                codesign.write_text("""#!/bin/sh
case "$1:$*" in
  -dvvv:*extra*) echo 'CodeDirectory v=20400 flags=0x0(none)' >&2 ;;
  -dvvv:*) echo 'CodeDirectory v=20500 flags=0x10000(runtime)' >&2
           echo 'Timestamp=fixture' >&2 ;;
esac
""")
                codesign.chmod(0o755)
                args = ("--binary", str(app / "Contents/MacOS/Commandem"),
                        "--server-binary", str(app / "Contents/MacOS/Commandem"), *args)
            before_output = output_state()
            argv = ["/bin/bash", str(script or SCRIPT),
                    "--app", str(app), "--out", str(tmp / "out"),
                    "--entitlements", str(tmp / "e.entitlements"), *args]
            p = subprocess.run(argv, env=env, capture_output=True, text=True, timeout=30)
            if incomplete_signer:
                p.archived = any((tmp / "out").glob("*.zip"))
            else:
                self.assertEqual(output_state(), before_output, "dry run must not create or change output")
                if staged_build is None:
                    self.assertFalse((tmp / "out").exists(), "dry run must not create output")
            return p

    def export_tree(self, tmp, marker=True, dirty=False):
        def git(*a):
            return subprocess.run(["git", "-C", str(tmp), *a], check=True, capture_output=True, text=True,
                                  env=dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@users.noreply.github.com",
                                           GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@users.noreply.github.com")).stdout.strip()
        git("init", "-q", "-b", "main")
        (tmp / "release").mkdir()
        (tmp / "release/version.env").write_text("x\n")
        if marker:
            (tmp / "release/public-export.marker").write_text("x\n")
        git("add", "-A")
        git("commit", "-q", "-m", "export")
        if dirty:
            (tmp / "release/version.env").write_text("changed\n")
        return git("rev-parse", "HEAD")

    def release_run(self, commit_of_app, **tree_kw):
        """--release against a fixture export tree; the app's stamped commit is commit_of_app('HEAD'|other)."""
        with tempfile.TemporaryDirectory(prefix="cm-tree-") as folder:
            tree = Path(folder)
            head = self.export_tree(tree, **tree_kw)
            stamp = head if commit_of_app == "HEAD" else commit_of_app
            marker = "<key>CommandemGitCommit</key><string>%s</string></dict>" % stamp if stamp else "</dict>"
            import unittest.mock as mock
            with mock.patch(__name__ + ".PLIST", PLIST.replace("</dict>", marker)):
                return self.run_script("--dry-run", "--release", env_extra={"COMMANDEM_RELEASE_TREE": str(tree)}), head

    def test_release_flag_accepts_the_export_head(self):
        p, head = self.release_run("HEAD")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("CommandemGitCommit matches", p.stdout)

    def test_release_flag_refuses_a_private_commit_in_the_app(self):
        p, head = self.release_run("f" * 40)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("not the export's HEAD", p.stderr)
        p, head = self.release_run(None)
        self.assertNotEqual(p.returncode, 0)

    def test_release_flag_refuses_a_tree_that_is_not_the_export(self):
        p, _ = self.release_run("HEAD", marker=False)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("public export tree", p.stderr)

    def test_release_flag_refuses_a_dirty_export_tree(self):
        p, _ = self.release_run("HEAD", dirty=True)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("uncommitted", p.stderr)

    def test_without_release_flag_developer_dry_run_ignores_the_commit_rule(self):
        p = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertNotIn("release tree", p.stdout)

    def commands(self, p):
        return [l for l in p.stdout.splitlines() if l.startswith("+ ")]

    def test_packager_refuses_extra_helper_left_with_developer_signature(self):
        result = self.run_script(extra_helper=True, incomplete_signer=True,
                                 app_archs="arm64 x86_64")
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("Contents/Helpers/extra tool", result.stdout)
        self.assertIn("hardened runtime flag missing", result.stdout)
        self.assertIn("secure timestamp missing", result.stdout)
        self.assertFalse(result.archived)

    def test_packager_signs_unlisted_macho_and_checks_before_zipping(self):
        result = self.run_script("--dry-run", extra_helper=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        commands = self.commands(result)
        sign = next((i for i, line in enumerate(commands)
                     if "codesign --force" in line and "extra" in line), None)
        self.assertIsNotNone(sign, commands)
        check = next(i for i, line in enumerate(commands) if "bundle-signatures.py verify" in line)
        archive = next(i for i, line in enumerate(commands) if "ditto -c -k" in line)
        self.assertLess(sign, check)
        self.assertLess(check, archive)

    def test_package_dry_run_sequence_and_flags(self):
        p = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr)
        cmds = self.commands(p)
        signs = [i for i, c in enumerate(cmds) if "codesign --force" in c]
        nested = next(cmds[i] for i in signs if cmds[i].endswith("Contents/Helpers/commandem"))
        bundle = cmds[signs[-1]]
        self.assertIn("Contents/Helpers/commandem", nested)
        self.assertIn("--identifier ai.commandem.cli", nested)
        self.assertNotIn("--entitlements", nested)
        self.assertTrue(nested.rstrip().endswith("Contents/Helpers/commandem"), nested)
        self.assertTrue(bundle.rstrip().endswith("stage/Commandem.app"), bundle)
        for i in signs:
            c = cmds[i]
            self.assertIn("--options runtime", c)
            self.assertIn("--timestamp ", c + " ")
            self.assertNotIn("--timestamp=none", c)
            self.assertIn("FIXTUREID", c)
            self.assertNotIn("--deep", c)
        self.assertIn("--entitlements", bundle)
        for i in signs[:-1]:
            self.assertNotIn("--entitlements", cmds[i])
        # embed happens before either signature; verify after both
        embed = next(i for i, c in enumerate(cmds) if "install -m 0755" in c and "Contents/Helpers/commandem" in c)
        self.assertLess(embed, signs[0])
        verify = next(i for i, c in enumerate(cmds) if "codesign --verify --deep --strict" in c)
        self.assertGreater(verify, signs[1])
        self.assertGreater(verify, signs[-1])
        self.assertTrue(any("lipo -create" in c for c in cmds))
        server = next(cmds[i] for i in signs if cmds[i].endswith("Contents/Helpers/commandem-server"))
        self.assertIn("--identifier ai.commandem.server", server)
        self.assertNotIn("--entitlements", server)
        server_embed = next(i for i, c in enumerate(cmds) if "install -m 0755" in c and c.rstrip().endswith("Contents/Helpers/commandem-server"))
        self.assertLess(server_embed, signs[0])
        for arch in ("arm64", "amd64"):
            self.assertTrue(any(f"GOARCH={arch}" in c and "./cmd/commandem-server" in c for c in cmds), arch)
        for arch in ("arm64", "amd64"):
            build = next(c for c in cmds if f"GOARCH={arch}" in c)
            self.assertIn("main.version=9.8.7 ", build)
        self.assertIn("/usr/sbin/spctl -a -vv", p.stdout)
        self.assertIn("Commandem-9.8.7-b4242-macos-arm64.zip", p.stdout)
        self.assertIn("shasum -a 256", p.stdout)

    def test_packager_rejects_missing_swift_runtime_before_staging(self):
        runtime = "libswiftCompatibilitySpan.dylib"
        result = self.run_script("--dry-run", runtime=runtime, unresolved=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(f"dependency does not resolve inside the bundle: @rpath/{runtime}", result.stderr)
        self.assertEqual(self.commands(result), [])

    def test_packager_checks_then_signs_the_bundled_swift_runtime(self):
        runtime = "libswiftCompatibilitySpan.dylib"
        result = self.run_script("--dry-run", runtime=runtime)
        self.assertEqual(result.returncode, 0, result.stderr)
        commands = self.commands(result)
        check = next(i for i, command in enumerate(commands) if "verify-bundle-linkage.py" in command)
        inner = next(i for i, command in enumerate(commands) if command.endswith("/" + runtime))
        outer = next(i for i, command in enumerate(commands) if "codesign --force" in command
                     and "--entitlements" in command)
        self.assertLess(check, inner)
        self.assertLess(inner, outer)

    def test_sparkle_helpers_signed_before_framework_before_app(self):
        p = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr)
        cmds = self.commands(p)
        def idx(suffix):
            hits = [i for i, c in enumerate(cmds) if "codesign --force" in c and c.rstrip().endswith(suffix)]
            self.assertEqual(len(hits), 1, (suffix, cmds))
            return hits[0]
        fw = "stage/Commandem.app/Contents/Frameworks/Sparkle.framework"
        helpers = [idx(f"{fw}/Versions/B/{h}") for h in
                   ("XPCServices/Installer.xpc", "XPCServices/Downloader.xpc", "Autoupdate", "Updater.app")]
        framework, bundle = idx(fw), idx("stage/Commandem.app")
        self.assertLess(max(helpers), framework)
        self.assertLess(framework, bundle)
        # plist keys are written before any signature seals the bundle
        first_sign = min(i for i, c in enumerate(cmds) if "codesign --force" in c)
        for key in ("SUFeedURL", "SUPublicEDKey", "CFBundleVersion"):
            w = [i for i, c in enumerate(cmds) if f"plutil -replace {key} " in c]
            self.assertEqual(len(w), 1, key)
            self.assertLess(w[0], first_sign)

    def test_plist_keys_written_in_dry_run(self):
        p = self.run_script("--dry-run")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn(f"plutil -replace SUFeedURL -string {FEED} ", p.stdout)
        self.assertIn("plutil -replace SUPublicEDKey -string FIXTUREPUBKEY= ", p.stdout)
        self.assertIn("plutil -replace CFBundleVersion -string 4242 ", p.stdout)
        self.assertIn("stage/Commandem.app/Contents/Info.plist", p.stdout)

    def test_missing_feed_or_key_refuses_distribution_packaging(self):
        for name in ("COMMANDEM_APPCAST_URL", "COMMANDEM_SPARKLE_PUBLIC_KEY"):
            p = self.run_script("--dry-run", env_extra={name: ""})
            self.assertNotEqual(p.returncode, 0, name)
            self.assertIn(name, p.stderr)
            self.assertNotIn("codesign --force", p.stdout)
        p = self.run_script("--dry-run", no_sparkle_env=True)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_APPCAST_URL", p.stderr)

    def test_feed_must_be_https_and_build_number_numeric(self):
        p = self.run_script("--dry-run", env_extra={"COMMANDEM_APPCAST_URL": "http://example.invalid/a.xml"})
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("https", p.stderr)
        for bad in ("abc", "0", "007"):
            p = self.run_script("--dry-run", "--build-number", bad)
            self.assertNotEqual(p.returncode, 0, bad)
            self.assertIn("build number", p.stderr)

    def test_artifact_name_follows_the_app_executable_architectures(self):
        for archs, label in (("arm64", "arm64"), ("arm64 x86_64", "universal"), ("x86_64 arm64", "universal")):
            p = self.run_script("--dry-run", app_archs=archs)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertIn(f"Commandem-9.8.7-b4242-macos-{label}.zip", p.stdout)
            other = "universal" if label == "arm64" else "arm64"
            self.assertNotIn(f"-macos-{other}.zip", p.stdout)
            self.assertIn(f"app executable architectures: {archs}", p.stdout)

    def test_app_executable_without_arm64_is_refused(self):
        for archs in ("x86_64", ""):
            p = self.run_script("--dry-run", app_archs=archs)
            self.assertNotEqual(p.returncode, 0, archs)
            self.assertIn("arm64", p.stderr)

    def test_shallow_clone_cannot_supply_a_build_number(self):
        def git(cwd, *a):
            subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", *a],
                           cwd=cwd, check=True, capture_output=True,
                           env={"PATH": "/usr/bin:/bin", "HOME": str(cwd), "GIT_CONFIG_GLOBAL": "/dev/null"})
        with tempfile.TemporaryDirectory(prefix="cm-shallow-") as folder:
            origin = Path(folder) / "origin"
            origin.mkdir()
            git(origin, "init", "-q")
            for n in ("a", "b", "c"):
                (origin / n).write_text(n)
                git(origin, "add", n)
                git(origin, "commit", "-q", "-m", n)
            for name, extra, ok in (("shallow", ["--depth", "1"], False), ("full", [], True)):
                clone = Path(folder) / name
                git(Path(folder), "clone", "-q", *extra, f"file://{origin}", str(clone))
                (clone / "scripts").mkdir()
                (clone / "scripts/package-app.sh").write_text(SCRIPT.read_text())
                (clone / "scripts/release-version.sh").write_text((ROOT / "scripts/release-version.sh").read_text())
                (clone / "scripts/release-version.sh").chmod(0o755)
                (clone / "scripts/check_no_codeedit_languages.py").write_text(
                    (ROOT / "scripts/check_no_codeedit_languages.py").read_text())
                (clone / "scripts/verify-bundle-linkage.py").write_text(
                    (ROOT / "scripts/verify-bundle-linkage.py").read_text())
                (clone / "scripts/bundle-signatures.py").write_text(
                    (ROOT / "scripts/bundle-signatures.py").read_text())
                p = self.run_script("--dry-run", script=clone / "scripts/package-app.sh",
                                    env_extra={"COMMANDEM_BUILD_NUMBER": ""})
                if ok:
                    self.assertEqual(p.returncode, 0, p.stderr)
                    self.assertIn("build 3;", p.stdout)
                else:
                    self.assertNotEqual(p.returncode, 0)
                    self.assertIn("shallow", p.stderr)
                    self.assertNotIn("codesign --force", p.stdout)

    def test_release_constant_names_the_beta(self):
        with tempfile.TemporaryDirectory(prefix="cm-verenv-") as folder:
            envfile = Path(folder) / "version.env"
            envfile.write_text("MARKETING_VERSION=1.0.0-beta.1\n")
            p = self.run_script("--dry-run", "--build-number", "7000",
                                env_extra={"COMMANDEM_VERSION_ENV": str(envfile)})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("version 1.0.0-beta.1 build 7000;", p.stdout)
        self.assertIn("Commandem-1.0.0-beta.1-b7000-macos-arm64.zip", p.stdout)
        self.assertIn("plutil -replace CFBundleShortVersionString -string 1.0.0-beta.1", p.stdout)

    def test_default_package_number_ignores_a_prior_staged_release(self):
        p = self.run_script("--dry-run", staged_build=4241, inferred_build=4243,
                            env_extra={"COMMANDEM_BUILD_NUMBER": ""})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("version 9.8.7 build 4243;", p.stdout)
        self.assertIn("Commandem-9.8.7-b4243-macos-arm64.zip", p.stdout)
        self.assertNotIn("Commandem-9.8.7-b4241-macos-arm64.zip", p.stdout)

    def test_explicit_package_number_wins_over_both_staged_and_inferred(self):
        p = self.run_script("--dry-run", "--build-number", "5252",
                            staged_build=4241, inferred_build=4243,
                            env_extra={"COMMANDEM_BUILD_NUMBER": ""})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("version 9.8.7 build 5252;", p.stdout)
        self.assertIn("Commandem-9.8.7-b5252-macos-arm64.zip", p.stdout)

    def test_notarize_uses_the_existing_staged_number_without_reinferring(self):
        p = self.run_script("--notarize", "--dry-run", "--version", "9.8.7",
                            staged_build=4241, inferred_build=4243,
                            env_extra={"COMMANDEM_BUILD_NUMBER": "",
                                       "COMMANDEM_NOTARIZE_APPROVED": "1",
                                       "COMMANDEM_NOTARY_PROFILE": "fixture"})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("Commandem-9.8.7-b4241-macos-arm64.zip", p.stdout)
        self.assertNotIn("Commandem-9.8.7-b4243-macos-arm64.zip", p.stdout)
        self.assertIn("+ xcrun notarytool submit", p.stdout)

    def test_missing_embedded_sparkle_framework_refused(self):
        with tempfile.TemporaryDirectory(prefix="cm-package-nofw-") as folder:
            tmp = Path(folder)
            app = tmp / "Commandem.app"
            (app / "Contents").mkdir(parents=True)
            (app / "Contents/Info.plist").write_text(PLIST)
            (tmp / "ident.sh").write_text(IDENT_OK)
            (tmp / "e.entitlements").write_text(ENTITLEMENTS)
            env = {"PATH": "/usr/bin:/bin", "HOME": str(tmp), "LANG": "C", "LC_ALL": "C",
                   "COMMANDEM_PACKAGE_IDENTITY_LIB": str(tmp / "ident.sh"), **SPARKLE_ENV}
            p = subprocess.run(["/bin/bash", str(SCRIPT), "--dry-run", "--app", str(app),
                                "--out", str(tmp / "out"), "--entitlements", str(tmp / "e.entitlements")],
                               env=env, capture_output=True, text=True, timeout=30)
            self.assertNotEqual(p.returncode, 0)
            self.assertIn("Sparkle.framework", p.stderr)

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

    def test_allow_adhoc_warns_loudly_and_drops_the_timestamp(self):
        p = self.run_script("--dry-run", "--allow-adhoc", identity=IDENT_NONE)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("AD-HOC", p.stderr)
        signs = [c for c in self.commands(p) if "codesign --force" in c]
        self.assertTrue(signs)
        for c in signs:
            self.assertIn("--options runtime", c)
            self.assertIn("--timestamp=none", c)
            self.assertIn("--sign -", c)


APPCAST = Path(os.environ.get("COMMANDEM_APPCAST_SCRIPT", ROOT / "scripts/make-appcast.sh"))


class MakeAppcastTests(unittest.TestCase):
    def run_appcast(self, *args, env_extra=None):
        with tempfile.TemporaryDirectory(prefix="cm-appcast-") as folder:
            env = {"PATH": "/usr/bin:/bin", "HOME": folder, "LANG": "C", "LC_ALL": "C"}
            env.update(env_extra or {})
            return subprocess.run(["/bin/bash", str(APPCAST), "--dry-run", "--archives", folder + "/a",
                                   "--tool", "/fixture/bin/generate_appcast", *args],
                                  env=env, capture_output=True, text=True, timeout=30)

    def run_generated_feed(self, items, archives):
        with tempfile.TemporaryDirectory(prefix="cm-appcast-items-") as folder:
            root = Path(folder)
            for name in archives:
                (root / name).write_bytes(b"owned fake archive")
            feed = root / "fixture.xml"
            feed.write_text('<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel>' + items + '</channel></rss>')
            tool = root / "fake-appcast"
            tool.write_text('#!/bin/sh\ncp "$FAKE_FEED" "$4"\n')
            tool.chmod(0o700)
            return subprocess.run(["/bin/bash", str(APPCAST), "--archives", str(root),
                                   "--tool", str(tool), "--download-url-prefix", "https://example.invalid/"],
                                  env={"PATH": "/usr/bin:/bin", "HOME": str(root), "FAKE_FEED": str(feed)},
                                  capture_output=True, text=True, timeout=30)

    def test_arm64_requirement_is_required_on_each_enclosure_item(self):
        names = ["Commandem-1-macos-arm64.zip", "Commandem-2-macos-arm64.zip"]
        items = '<item><sparkle:hardwareRequirements>arm64</sparkle:hardwareRequirements><enclosure url="https://example.invalid/' + names[0] + '"/></item>'
        items += '<item><enclosure url="https://example.invalid/' + names[1] + '"/></item>'
        result = self.run_generated_feed(items, names)
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn(names[1], result.stderr)

    def test_arm64_requirement_missing_is_failure(self):
        name = "Commandem-1-macos-arm64.zip"
        result = self.run_generated_feed('<item><enclosure url="https://example.invalid/' + name + '"/></item>', [name])
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn(name, result.stderr)

    def test_arm64_requirement_valid_and_universal_opposite(self):
        arm = "Commandem-1-macos-arm64.zip"
        universal = "Commandem-2-macos-universal.zip"
        items = '<item><sparkle:hardwareRequirements>arm64</sparkle:hardwareRequirements><enclosure url="https://example.invalid/' + arm + '"/></item>'
        items += '<item><enclosure url="https://example.invalid/' + universal + '"/></item>'
        result = self.run_generated_feed(items, [arm, universal])
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_standalone_cli_archive_is_refused_before_sparkle(self):
        app = "Commandem-1.2.0-macos-universal.zip"
        cli = "commandem-cli-1.2.0-b1-macos-universal.zip"
        result = self.run_generated_feed("<item/>", [app, cli])
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn(cli, result.stderr)
        self.assertNotIn("generate_appcast", result.stdout)

    def test_signs_with_the_commandem_key_account_not_the_shared_default(self):
        # The owner's keychain also holds Pathem's key under Sparkle's default
        # account; signing Commandem updates with it would tie the two apps'
        # update trust together. The command must name the Commandem account.
        p = self.run_appcast(env_extra={"COMMANDEM_APPCAST_URL": FEED})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("--account commandem", p.stdout)
        q = self.run_appcast(env_extra={"COMMANDEM_APPCAST_URL": FEED, "COMMANDEM_SPARKLE_ACCOUNT": "other"})
        self.assertIn("--account other", q.stdout)

    def test_key_file_is_refused_for_a_real_https_feed(self):
        # --ed-key-file exists only for the update-path negative control on a
        # loopback feed. A real release must sign from the Keychain, so a key
        # file with an https prefix is refused before anything runs.
        p = self.run_appcast("--ed-key-file", "/tmp/throwaway-key", env_extra={"COMMANDEM_APPCAST_URL": FEED})
        self.assertNotEqual(p.returncode, 0, p.stdout)
        self.assertIn("loopback", p.stderr)
        self.assertNotIn("--ed-key-file", p.stdout)
        q = self.run_appcast("--ed-key-file", "/tmp/throwaway-key", "--download-url-prefix", "http://127.0.0.1:8765/")
        self.assertEqual(q.returncode, 0, q.stderr)
        self.assertIn("--ed-key-file", q.stdout)

    def test_dry_run_prints_command_without_private_key_arguments(self):
        p = self.run_appcast(env_extra={"COMMANDEM_APPCAST_URL": FEED})
        self.assertEqual(p.returncode, 0, p.stderr)
        cmd = [l for l in p.stdout.splitlines() if l.startswith("+ ")]
        self.assertEqual(len(cmd), 1, p.stdout)
        self.assertIn("/fixture/bin/generate_appcast", cmd[0])
        self.assertIn("--download-url-prefix https://example.invalid/commandem/", cmd[0])
        self.assertIn("appcast.xml", cmd[0])
        for forbidden in ("--ed-key-file", "-s", "--ed-key", "--ed-private-key", "-f"):
            self.assertNotIn(forbidden, cmd[0].split())
        self.assertIn("never read or printed", p.stdout)

    # --- release item assertions (runbook gap 9) ---

    TAG_PREFIX = "https://github.com/CommandemAI/commandem/releases/download/v1.0.0-beta.1/"
    ZIPNAME = "Commandem-1.0.0-beta.1-b8100-macos-arm64.zip"
    NOTES = "Commandem 1.0.0 beta 1. Chat is now the main screen."
    CHANGELOG = ("# Changelog\n\n## [1.0.0-beta.1] - 2026-11-27\n\nbody\n\n### Release notes for the update prompt\n\n"
                 + NOTES + "\n\n## [1.1.0] - 2026-10-01\n\n### Release notes for the update prompt\n\nold\n")

    def release_feed(self, size, url=None, version="1.0.0-beta.1", build="8100", sig="SIG==", notes=True, length=None):
        url = url or (self.TAG_PREFIX + self.ZIPNAME)
        desc = "<description><![CDATA[%s]]></description>" % self.NOTES if notes else ""
        sigattr = ' sparkle:edSignature="%s"' % sig if sig else ""
        return ('<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel><item>'
                '<sparkle:version>%s</sparkle:version><sparkle:shortVersionString>%s</sparkle:shortVersionString>'
                '<sparkle:hardwareRequirements>arm64</sparkle:hardwareRequirements>%s'
                '<enclosure url="%s" length="%s"%s type="application/octet-stream"/></item></channel></rss>'
                % (build, version, desc, url, size if length is None else length, sigattr))

    def run_release(self, prefix=None, changelog=CHANGELOG, env_feed_url=None, **feed_kw):
        with tempfile.TemporaryDirectory(prefix="cm-appcast-rel-") as folder:
            root = Path(folder)
            (root / self.ZIPNAME).write_bytes(b"owned fake archive")
            (root / "fixture.xml").write_text(self.release_feed(len(b"owned fake archive"), **feed_kw))
            (root / "CHANGELOG.md").write_text(changelog)
            tool = root / "fake-appcast"
            tool.write_text('#!/bin/sh\ncp "$FAKE_FEED" "$4"\n')
            tool.chmod(0o700)
            args = ["/bin/bash", str(APPCAST), "--archives", str(root), "--tool", str(tool)]
            if prefix:
                args += ["--download-url-prefix", prefix]
            env = {"PATH": "/usr/bin:/bin", "HOME": str(root), "FAKE_FEED": str(root / "fixture.xml"),
                   "COMMANDEM_CHANGELOG": str(root / "CHANGELOG.md")}
            if env_feed_url:
                env["COMMANDEM_APPCAST_URL"] = env_feed_url
            p = subprocess.run(args, env=env, capture_output=True, text=True, timeout=30)
            p.notes_file = (root / (self.ZIPNAME[:-4] + ".md")).read_text() if (root / (self.ZIPNAME[:-4] + ".md")).exists() else None
            return p

    def test_release_item_that_matches_the_zip_passes_and_notes_are_written(self):
        p = self.run_release(prefix=self.TAG_PREFIX)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn(self.NOTES, p.notes_file)

    def test_release_item_mismatches_are_each_refused(self):
        for label, kw, needle in (
            ("version", dict(version="1.1.0"), "item version"),
            ("build", dict(build="7000"), "build number"),
            ("url", dict(url="https://github.com/CommandemAI/commandem/releases/latest/download/" + self.ZIPNAME), "enclosure URL"),
            ("length", dict(length=1), "length"),
            ("signature", dict(sig=""), "edSignature"),
            ("notes", dict(notes=False), "release notes"),
        ):
            with self.subTest(label):
                p = self.run_release(prefix=self.TAG_PREFIX, **kw)
                self.assertNotEqual(p.returncode, 0, p.stdout)
                self.assertIn(needle, p.stderr)

    def test_missing_changelog_notes_for_the_version_are_refused(self):
        p = self.run_release(prefix=self.TAG_PREFIX, changelog="# Changelog\n\n## [9.9.9] - x\n")
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("Release notes for the update prompt", p.stderr)

    def test_default_prefix_is_the_exact_tag_url_not_latest(self):
        p = self.run_appcast(env_extra={"COMMANDEM_APPCAST_URL": "https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml"})
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("--download-url-prefix " + self.TAG_PREFIX, p.stdout)
        self.assertNotIn("releases/latest", p.stdout.split("+")[-1])
        self.assertIn("--embed-release-notes", p.stdout)

    def test_latest_prefix_is_refused(self):
        p = self.run_appcast("--download-url-prefix", "https://github.com/CommandemAI/commandem/releases/latest/download/")
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("per-tag", p.stderr)

    def test_refuses_without_a_prefix_source(self):
        p = self.run_appcast()
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("COMMANDEM_APPCAST_URL", p.stderr)

    def test_refuses_non_https_prefix(self):
        p = self.run_appcast("--download-url-prefix", "http://example.invalid/")
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("https", p.stderr)


if __name__ == "__main__":
    unittest.main()
