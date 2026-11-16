"""Real build.sh argument/refusal controls; no Swift, signing or installation."""
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest


ROOT = Path(__file__).resolve().parents[1]
SENTINEL = 73
GUARD = '''#!/bin/bash
set -euo pipefail
printf '%s\\0' "$@" > "$CM_TEST_ARM/guard.argv0"
exec "$@"
'''
SIGNING = '''# Harmless fixture: sourcing does not inspect a keychain.
commandem_codesign_identity() {
  printf called > "$CM_TEST_ARM/SIGNING_CALLED"
  return 99
}
'''
SWIFT = '''import json, os, pathlib, sys
p = pathlib.Path(os.environ['CM_TEST_ARM'])
with (p / 'swift.jsonl').open('a') as f:
    f.write(json.dumps({'pid': os.getpid(), 'argv': sys.argv[1:]}) + '\\n')
sys.exit(73)
'''
GIT = '''import json, os, pathlib, sys
p = pathlib.Path(os.environ['CM_TEST_ARM'])
with (p / 'git.jsonl').open('a') as f:
    f.write(json.dumps(sys.argv[1:]) + '\\n')
if sys.argv[1:] == ['rev-parse', '--path-format=absolute', '--git-dir']:
    print('/fixture/worktree.git')
elif sys.argv[1:] == ['rev-parse', '--path-format=absolute', '--git-common-dir']:
    print('/fixture/common.git')
else:
    sys.exit(91)
'''


@unittest.skipUnless(os.name == "posix" and Path("/bin/bash").is_file(),
                     "the macOS build script requires Bash and POSIX process groups")
class MenubarBuildJobsTests(unittest.TestCase):
    def run_case(self, value=None, config="release", kind="default"):
        with tempfile.TemporaryDirectory(prefix="cm-build-jobs-") as folder:
            arm = Path(folder)
            context = arm / "context"
            for name in ("context", "home", "tmp", "support", "bin"):
                (arm / name).mkdir()
            source = (ROOT / "menubar/build.sh").read_bytes()
            (context / "build.sh").write_bytes(source)
            (context / "swift_helper.py").write_text(SWIFT)
            (context / "git_helper.py").write_text(GIT)
            (context / "signing-identity.sh").write_text(SIGNING)
            (context / "swiftpm-build-guard.sh").write_text(GUARD)
            (context / "swiftpm.sh").write_text(
                '#!/bin/bash\nexec "$CM_TEST_PYTHON" "$CM_TEST_CONTEXT/swift_helper.py" "$@"\n')
            (arm / "bin/git").write_text(
                '#!/bin/bash\nexec "$CM_TEST_PYTHON" "$CM_TEST_CONTEXT/git_helper.py" "$@"\n')
            for path in (context / "swiftpm-build-guard.sh", context / "swiftpm.sh", arm / "bin/git"):
                path.chmod(0o700)
            marker = arm / "INJECTION_MARKER"
            if kind == "literal":
                # Environment mapping only: never interpolate this into shell code.
                value = "$(/usr/bin/touch " + str(marker) + ")"
                kind = "invalid"
            env = {
                "PATH": str(arm / "bin") + ":/usr/bin:/bin",
                "HOME": str(arm / "home"), "USERPROFILE": str(arm / "home"),
                "CFFIXED_USER_HOME": str(arm / "home"),
                "TMPDIR": str(arm / "tmp") + "/", "COMMANDEM_HOME": str(arm / "support"),
                "COMMANDEM_SUPPORT_DIR": str(arm / "support"),
                "CM_TEST_ARM": str(arm), "CM_TEST_CONTEXT": str(context),
                "CM_TEST_PYTHON": sys.executable, "LANG": "C", "LC_ALL": "C",
            }
            if value is not None:
                env["COMMANDEM_SWIFT_JOBS"] = value
            argv = ["/bin/bash", str(context / "build.sh"), config]
            if kind == "worktree":
                argv.append("install")
            start = time.monotonic()
            child = subprocess.Popen(argv, cwd=context, env=env, stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, start_new_session=True, umask=0o022)
            try:
                out, err = child.communicate(timeout=5)
            except subprocess.TimeoutExpired:
                # Only this test's owned process group; a timeout is never a semantic pass.
                os.killpg(child.pid, signal.SIGKILL)
                child.communicate(timeout=5)
                self.fail("fixture timed out before a natural result")
            try:
                os.killpg(child.pid, 0)
            except ProcessLookupError:
                absent = True
            else:
                absent = False
                os.killpg(child.pid, signal.SIGKILL)
            self.assertTrue(absent, "owned fixture descendants survived the direct child")
            self.assertLess(time.monotonic() - start, 5)
            self.assertEqual((context / "build.sh").read_bytes(), source)
            self.assertEqual((ROOT / "menubar/build.sh").read_bytes(), source)
            self.assertFalse(marker.exists(), "literal environment input was evaluated")
            self.assertFalse((arm / "SIGNING_CALLED").exists())
            self.assertFalse((context / ".build").exists())
            self.assertNotIn(b"Wrapping", out)
            swift_file = arm / "swift.jsonl"
            swift = [json.loads(line) for line in swift_file.read_text().splitlines()] if swift_file.exists() else []
            guard_file = arm / "guard.argv0"
            guard = [part.decode() for part in guard_file.read_bytes().split(b"\0")[:-1]] if guard_file.exists() else []
            git_file = arm / "git.jsonl"
            git = [json.loads(line) for line in git_file.read_text().splitlines()] if git_file.exists() else []
            if kind in ("default", "jobs"):
                expected = ["build", "-c", config, "--jobs", value if kind == "jobs" else "4"]
                self.assertEqual(child.returncode, SENTINEL, err)
                self.assertEqual(len(swift), 1)
                self.assertEqual(swift[0]["argv"], expected)
                self.assertEqual(guard, ["./swiftpm.sh", *expected])
                self.assertEqual(git, [])
            else:
                self.assertEqual(child.returncode, 1, err)
                self.assertEqual(swift, [])
                self.assertEqual(guard, [])
                if kind == "invalid":
                    self.assertIn(b"must be a positive decimal integer", err)
                    self.assertNotIn(value.encode(), out + err)
                    self.assertEqual(git, [])
                else:
                    self.assertIn(b"refusing to install from a linked worktree", err)
                    self.assertEqual(git, [
                        ["rev-parse", "--path-format=absolute", "--git-dir"],
                        ["rev-parse", "--path-format=absolute", "--git-common-dir"],
                    ])

    def test_unset_defaults_to_four_release_jobs(self):
        self.run_case()

    def test_two_jobs_forwarded_as_fixed_argument_pair(self):
        self.run_case("2", kind="jobs")

    def test_zero_refused_before_swift(self):
        self.run_case("0", kind="invalid")

    def test_negative_refused_before_swift(self):
        self.run_case("-1", kind="invalid")

    def test_nonnumeric_refused_before_swift(self):
        self.run_case("not-a-number", kind="invalid")

    def test_empty_defaults_to_four_release_jobs(self):
        self.run_case("")

    def test_unset_defaults_to_four_debug_jobs(self):
        self.run_case(config="debug")

    def test_two_jobs_preserves_debug_configuration(self):
        self.run_case("2", config="debug", kind="jobs")

    def test_larger_quiet_machine_override_is_forwarded(self):
        self.run_case("8", kind="jobs")

    def test_leading_zero_value_is_one_literal_argument(self):
        self.run_case("0002", kind="jobs")

    def test_all_zero_refused(self):
        self.run_case("000", kind="invalid")

    def test_leading_whitespace_refused(self):
        self.run_case(" 2", kind="invalid")

    def test_spaces_only_refused(self):
        self.run_case("   ", kind="invalid")

    def test_newline_refused(self):
        self.run_case("\n2", kind="invalid")

    def test_fractional_value_refused(self):
        self.run_case("2.0", kind="invalid")

    def test_command_substitution_input_is_not_evaluated(self):
        self.run_case(kind="literal")

    def test_linked_worktree_install_guard_still_refuses(self):
        self.run_case("2", kind="worktree")


if __name__ == "__main__":
    unittest.main()
