"""make android-release: refuses without the owner's upload key, never prints
a secret, and rejects an unsigned or debug-signed bundle. Uses a synthetic
Android directory, a fake gradlew and a fake jarsigner; no real key is read."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / "scripts/android-release.sh"
SECRET = "fixture-secret-value"
ENV_NAMES = (
    "COMMANDEM_ANDROID_KEYSTORE",
    "COMMANDEM_ANDROID_KEYSTORE_PASSWORD",
    "COMMANDEM_ANDROID_KEY_ALIAS",
    "COMMANDEM_ANDROID_KEY_PASSWORD",
)


class AndroidReleaseConfigTests(unittest.TestCase):
    def test_play_release_enables_code_and_resource_shrinking(self):
        build = (ROOT / "android/app/build.gradle.kts").read_text()
        release = build.split("buildTypes {", 1)[1].split("compileOptions {", 1)[0]
        self.assertRegex(release, r"\bisMinifyEnabled\s*=\s*true\b")
        self.assertRegex(release, r"\bisShrinkResources\s*=\s*true\b")
        self.assertIn('getDefaultProguardFile("proguard-android-optimize.txt")', release)


class AndroidReleaseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="commandem-android-release-")
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.android = self.root / "android"
        (self.android / "app").mkdir(parents=True)
        (self.android / "app/build.gradle.kts").write_text(
            'android { defaultConfig { applicationId = "ai.commandem" } }\n'
        )
        self.argv_log = self.root / "gradle-argv.txt"
        gradlew = self.android / "gradlew"
        gradlew.write_text(
            "#!/bin/sh\n"
            f'printf "%s\\n" "$*" > "{self.argv_log}"\n'
            "mkdir -p app/build/outputs/bundle/release\n"
            ": > app/build/outputs/bundle/release/app-release.aab\n"
        )
        gradlew.chmod(0o755)
        self.java = self.root / "java"
        (self.java / "bin").mkdir(parents=True)
        jarsigner = self.java / "bin/jarsigner"
        jarsigner.write_text('#!/bin/sh\nprintf "%s\\n" "$FIXTURE_JARSIGNER"\n')
        jarsigner.chmod(0o755)
        # Stands in for the keystore path only; it is not a key.
        self.keystore = self.root / "placeholder-upload.jks"
        self.keystore.write_text("not a keystore\n")

    def run_script(self, *args, env=None, jarsigner="jar verified.\nCN=Example Upload"):
        base = {k: v for k, v in os.environ.items() if k not in ENV_NAMES}
        base.update(
            COMMANDEM_ANDROID_DIR=str(self.android),
            JAVA_HOME=str(self.java),
            FIXTURE_JARSIGNER=jarsigner,
        )
        base.update(env or {})
        return subprocess.run(
            ["bash", str(SCRIPT), *args], env=base, text=True, capture_output=True
        )

    def full_env(self):
        return {
            "COMMANDEM_ANDROID_KEYSTORE": str(self.keystore),
            "COMMANDEM_ANDROID_KEYSTORE_PASSWORD": SECRET,
            "COMMANDEM_ANDROID_KEY_ALIAS": "upload",
            "COMMANDEM_ANDROID_KEY_PASSWORD": SECRET,
        }

    def test_refuses_with_no_signing_configuration(self):
        result = self.run_script()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("commandem: android-release: no upload key is configured", result.stderr)
        for name in ENV_NAMES:
            self.assertIn(name, result.stderr)
        self.assertIn("keystore.properties", result.stderr)
        self.assertEqual(result.stdout, "")
        self.assertFalse(self.argv_log.exists(), "gradle ran without a key")

    def test_names_each_missing_value(self):
        env = self.full_env()
        del env["COMMANDEM_ANDROID_KEY_PASSWORD"]
        result = self.run_script(env=env)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("missing COMMANDEM_ANDROID_KEY_PASSWORD", result.stderr)
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        self.assertFalse(self.argv_log.exists())

    def test_refuses_a_keystore_path_that_does_not_exist(self):
        env = self.full_env()
        env["COMMANDEM_ANDROID_KEYSTORE"] = str(self.root / "absent.jks")
        result = self.run_script(env=env)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("keystore file not found", result.stderr)
        self.assertFalse(self.argv_log.exists())

    def test_properties_file_is_accepted_and_incomplete_one_is_named(self):
        props = self.android / "keystore.properties"
        props.write_text(
            f"storeFile={self.keystore}\nstorePassword={SECRET}\nkeyAlias=upload\n"
        )
        result = self.run_script("--check")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("missing keyPassword", result.stderr)
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        props.write_text(props.read_text() + f"keyPassword={SECRET}\n")
        result = self.run_script("--check")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        self.assertFalse(self.argv_log.exists(), "--check must not build")

    def test_builds_and_verifies_without_secrets_on_the_command_line(self):
        result = self.run_script(env=self.full_env())
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("bundleRelease", self.argv_log.read_text())
        self.assertNotIn(SECRET, self.argv_log.read_text())
        self.assertNotIn(SECRET, result.stdout + result.stderr)
        self.assertIn("app-release.aab", result.stdout)

    def test_rejects_an_unsigned_bundle(self):
        result = self.run_script(env=self.full_env(), jarsigner="jar is unsigned.")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("bundle is not signed", result.stderr)

    def test_rejects_a_debug_signed_bundle(self):
        result = self.run_script(
            env=self.full_env(), jarsigner="jar verified.\nCN=Android Debug, O=Android, C=US"
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("signed with the Android debug key", result.stderr)

    def test_refuses_a_different_application_id(self):
        (self.android / "app/build.gradle.kts").write_text(
            'android { defaultConfig { applicationId = "aiXcommandem" } }\n'
        )
        result = self.run_script(env=self.full_env())
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("ai.commandem", result.stderr)
        self.assertFalse(self.argv_log.exists())


if __name__ == "__main__":
    unittest.main()
