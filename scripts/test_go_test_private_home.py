"""Real Go-test entry against fake Go and an owned decoy home only.

No compiler, provider or owner support path is reached. The unwrapped control
must overwrite its decoy policy, proving the privacy receiver can detect it.
"""
from functools import partial
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]
ENTRY = ROOT / "scripts/git-hooks/go-test-capped.sh"
FAKE_GO = r'''import json, os, pathlib, sys
home = pathlib.Path(os.environ['HOME']).resolve()
owned = pathlib.Path(os.environ['CM_PRIVATE_TEST_DECOY']).resolve()
args = sys.argv[1:]
keys = ('GOCACHE', 'GOMODCACHE', 'GOPATH')
defaults = dict(zip(keys, ('cache-from-go-env', 'modules-from-go-env', 'workspace-from-go-env')))
effective = {key: os.environ.get(key) or str(home / defaults[key]) for key in keys}
old_mask = os.umask(0)
os.umask(old_mask)
row = {'argv': args, 'home': str(home), 'umask': format(old_mask, '03o'),
       'environment': {key: os.environ.get(key) for key in
           (*keys, 'COMMANDEM_HOME', 'COMMANDEM_SUPPORT_DIR', 'POLARIS_HOME',
            'POLARIS_SUPPORT_DIR', 'COMMANDEM_NO_WEEK_BG', 'CLAUDE_CONFIG_DIR')},
       'home_mode': format(home.stat().st_mode & 0o777, '03o')}
if args[:1] == ['env']:
    names = [name for name in args[1:] if name != '-json'] or list(keys)
    if any(name not in effective for name in names):
        raise SystemExit('INSTRUMENT_INVALID: unsupported owned go env query')
    row['kind'] = 'env'
    with open(os.environ['CM_PRIVATE_TEST_CALLS'], 'a') as out:
        out.write(json.dumps(row) + '\n')
    if '-json' in args:
        print(json.dumps({key: effective[key] for key in names}))
    else:
        print('\n'.join(effective[key] for key in names))
    raise SystemExit(0)
if args[:1] != ['test']:
    raise SystemExit('INSTRUMENT_INVALID: fake Go never compiles or runs another verb')
support = pathlib.Path(os.environ.get('COMMANDEM_HOME') or os.environ.get('POLARIS_HOME')
                       or str(home / 'Library/Application Support/commandem')).resolve()
# Fail BEFORE any raw write if a broken wrapper redirects outside this owned
# decoy. Even the deliberately unsafe control can never reach the real owner.
if not (home == owned or owned in home.parents) or not (support == owned or owned in support.parents):
    raise SystemExit('INSTRUMENT_INVALID: raw-write destination escaped owned decoy')
support.mkdir(parents=True, exist_ok=True)
policy = support / 'policy.toml'
policy.write_text('owned fake Go raw write\n')
row.update(kind='test', raw_write=str(policy), raw_write_completed=policy.read_text() == 'owned fake Go raw write\n')
with open(os.environ['CM_PRIVATE_TEST_CALLS'], 'a') as out:
    out.write(json.dumps(row) + '\n')
print('OWNED_FAKE_GO_TEST_DELIVERED')
code = int(os.environ.get('CM_PRIVATE_TEST_EXIT', '0'))
if code:
    print('OWNED_FAKE_GO_FAILURE exit=' + str(code), file=sys.stderr)
raise SystemExit(code)
'''


def existing_owned_cleanup():
    path = ROOT / "scripts/native-qualification/snapshot-child.py"
    spec = importlib.util.spec_from_file_location("private_home_fixture_lifetime", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    # Give this owned decoy extra time to settle under cold nightly load.
    # Native snapshot qualification keeps the watchdog's existing deadline.
    return partial(module.close_owned_group, absence_timeout=10)


@unittest.skipUnless(os.name == "posix" and Path("/bin/bash").is_file(),
                     "the tracked hook requires Bash and POSIX process groups")
class GoTestPrivateHomeTests(unittest.TestCase):
    def run_case(self, *, wrapped=True, explicit_caches=False, exit_code=0, tail=(),
                 expect_test=True, fail_cleanup=False):
        source = ENTRY.read_bytes()
        with tempfile.TemporaryDirectory(prefix="cm-private-go-test-") as folder:
            decoy = Path(folder).resolve() / "decoy-owner"
            decoy.mkdir(mode=0o700)
            for name in ("bin", "tmp", "work", "explicit-cache", "explicit-modules", "explicit-workspace"):
                (decoy / name).mkdir(mode=0o700)
            support = decoy / "Library/Application Support/commandem"
            support.mkdir(parents=True, mode=0o700)
            policy = support / "policy.toml"
            before = b"owned decoy policy before test\n"
            policy.write_bytes(before)
            policy.chmod(0o600)
            receiver = decoy / "fake_go.py"
            receiver.write_text(FAKE_GO)
            receiver.chmod(0o600)
            fake = decoy / "bin/go"
            fake.write_text('#!/bin/sh\nexec "$CM_PRIVATE_TEST_PYTHON" "$CM_PRIVATE_TEST_RECEIVER" "$@"\n')
            fake.chmod(0o700)
            log = decoy / "go-calls.jsonl"
            env = {
                "PATH": str(decoy / "bin") + ":" + str(Path(sys.executable).parent) + ":/usr/bin:/bin:/usr/sbin:/sbin",
                "HOME": str(decoy), "CFFIXED_USER_HOME": str(decoy),
                "COMMANDEM_HOME": str(support), "COMMANDEM_SUPPORT_DIR": str(support),
                "POLARIS_HOME": str(support), "POLARIS_SUPPORT_DIR": str(support),
                "TMPDIR": str(decoy / "tmp") + "/", "LANG": "C", "LC_ALL": "C",
                "CM_PRIVATE_TEST_DECOY": str(decoy), "CM_PRIVATE_TEST_CALLS": str(log),
                "CM_PRIVATE_TEST_PYTHON": sys.executable, "CM_PRIVATE_TEST_RECEIVER": str(receiver),
                "CM_PRIVATE_TEST_EXIT": str(exit_code),
                # An agent session's own Claude profile (Commandem sets this
                # for every chat it launches).
                "CLAUDE_CONFIG_DIR": str(decoy / "claude-profile"),
            }
            rm_calls = decoy / "rm-calls"
            if fail_cleanup:
                # Refuse deletion only; never shell a real rm or follow a
                # destination. The parent owns/removes this whole decoy later.
                failing_rm = decoy / "bin/rm"
                failing_rm.write_text(
                    '#!/bin/sh\nprintf \'%s\\n\' "$@" > "$CM_PRIVATE_TEST_RM_CALLS"\n'
                    'printf \'OWNED_FAKE_RM_REFUSAL exit=42\\n\' >&2\nexit 42\n')
                failing_rm.chmod(0o700)
                env["CM_PRIVATE_TEST_RM_CALLS"] = str(rm_calls)
            if explicit_caches:
                env.update(GOCACHE=str(decoy / "explicit-cache"),
                           GOMODCACHE=str(decoy / "explicit-modules"), GOPATH=str(decoy / "explicit-workspace"))
            expected_caches = {key: env.get(key) or str(decoy / suffix) for key, suffix in
                zip(("GOCACHE", "GOMODCACHE", "GOPATH"),
                    ("cache-from-go-env", "modules-from-go-env", "workspace-from-go-env"))}
            argv = ["/bin/bash", str(ENTRY), *tail] if wrapped else [str(fake), "test", "./owned-fixture"]
            guardian = child = None
            natural = False
            out = err = b""
            try:
                guardian = subprocess.Popen(["/bin/cat"], stdin=subprocess.PIPE,
                    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, preexec_fn=os.setpgrp)
                def join_fixture_group():
                    os.setpgid(0, guardian.pid)
                    os.umask(0o077)
                child = subprocess.Popen(argv, cwd=decoy / "work", env=env,
                    stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                    preexec_fn=join_fixture_group)
                out, err = child.communicate(timeout=10)
                natural = True
            finally:
                cleanup = existing_owned_cleanup()(guardian, child, "child_exit" if natural else "caller_cancelled", 1)
            self.assertTrue(natural, "Fixture did not produce a natural result")
            if cleanup["cleanup_status"] != "closed":
                load = os.getloadavg()
                self.fail(f"Owned decoy cleanup unresolved after a 10s census budget, load={load}: {cleanup}")
            self.assertTrue(cleanup["renderer_reaped"] and cleanup["guardian_reaped"]
                            and cleanup["owned_group_absent"], cleanup)
            self.assertEqual(ENTRY.read_bytes(), source, "The real tracked wrapper was modified")
            self.assertNotIn(b"INSTRUMENT_INVALID", out + err)
            calls = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
            tests = [row for row in calls if row["kind"] == "test"]
            self.assertEqual(len(tests), 1 if expect_test else 0, calls)
            if expect_test:
                self.assertIn(b"OWNED_FAKE_GO_TEST_DELIVERED", out, "The actual fake Go test branch must run")
                self.assertTrue(tests[0]["raw_write_completed"])
            else:
                self.assertNotIn(b"OWNED_FAKE_GO_TEST_DELIVERED", out)
            return {"test": tests[0] if tests else None, "calls": calls, "exit": child.returncode, "stderr": err,
                    "tmp_after": sorted(x.name for x in (decoy / "tmp").iterdir()),
                    "decoy": str(decoy), "support": str(support), "policy_before": before,
                    "policy_after": policy.read_bytes(), "expected_caches": expected_caches,
                    "rm_calls": rm_calls.read_text().splitlines() if rm_calls.exists() else []}

    def test_decoy_cleanup_waits_for_delayed_group_absence(self):
        now = [0.0]
        scans = []

        class ReapedChild:
            stdin = None

            def __init__(self, pid):
                self.pid = pid

            def wait(self, *, timeout):
                return 0

        def census(group):
            self.assertEqual(group, 91001)
            scans.append(now[0])
            return now[0] >= 2.25

        result = existing_owned_cleanup()(ReapedChild(91001), ReapedChild(91002), "child_exit", 1,
            send_signal=lambda _group, _signal: None, census=census,
            now=lambda: now[0], sleep=lambda seconds: now.__setitem__(0, now[0] + seconds))

        self.assertEqual(result["cleanup_status"], "closed", f"last census at {scans[-1]:.2f}s: {result}")
        self.assertTrue(result["owned_group_absent"])
        self.assertGreaterEqual(scans[-1], 2.25, "The delayed census control must be reached")

    def test_decoy_cleanup_stays_unknown_when_group_never_disappears(self):
        now = [0.0]

        class ReapedChild:
            pid = 91001
            stdin = None

            def wait(self, *, timeout):
                return 0

        result = existing_owned_cleanup()(ReapedChild(), None, "child_exit", 1,
            send_signal=lambda _group, _signal: None, census=lambda _group: False,
            now=lambda: now[0], sleep=lambda seconds: now.__setitem__(0, now[0] + seconds))

        self.assertEqual(result["cleanup_status"], "unknown_child_wait_or_group_presence")
        self.assertFalse(result["owned_group_absent"])
        self.assertLessEqual(now[0], 10.1, "A present group must not wait indefinitely")

    def test_default_census_uses_killpg_zero_without_spawning_ps(self):
        from unittest import mock

        class ReapedChild:
            pid = 91001
            stdin = None

            def wait(self, *, timeout):
                return 0

        def forbid_ps(*_args, **_kwargs):
            raise AssertionError("default group census must use os.killpg(group, 0), not /bin/ps")

        now = [0.0]
        with mock.patch("subprocess.run", side_effect=forbid_ps):
            with mock.patch("os.killpg", side_effect=ProcessLookupError()) as probe:
                closed = existing_owned_cleanup()(ReapedChild(), None, "child_exit", 1,
                    send_signal=lambda _group, _signal: None,
                    now=lambda: now[0], sleep=lambda seconds: now.__setitem__(0, now[0] + seconds))
                probe.assert_called_with(91001, 0)
            self.assertEqual(closed["cleanup_status"], "closed", closed)
            self.assertTrue(closed["owned_group_absent"])

            now[0] = 0.0
            with mock.patch("os.killpg", side_effect=PermissionError()) as probe:
                present = existing_owned_cleanup()(ReapedChild(), None, "child_exit", 1,
                    send_signal=lambda _group, _signal: None,
                    now=lambda: now[0], sleep=lambda seconds: now.__setitem__(0, now[0] + seconds))
                probe.assert_called_with(91001, 0)
            self.assertEqual(present["cleanup_status"], "unknown_child_wait_or_group_presence", present)
            self.assertFalse(present["owned_group_absent"])

    def test_default_census_fails_red_when_real_group_member_survives(self):
        survivor = subprocess.Popen(["/bin/cat"], stdin=subprocess.PIPE,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, preexec_fn=os.setpgrp)
        try:
            class FakeReaped:
                stdin = None

                def __init__(self, pid):
                    self.pid = pid

                def wait(self, *, timeout):
                    return 0

            result = existing_owned_cleanup()(FakeReaped(survivor.pid), None, "child_exit", 1,
                send_signal=lambda _group, _signal: None, absence_timeout=0.15)
            self.assertEqual(result["cleanup_status"], "unknown_child_wait_or_group_presence", result)
            self.assertFalse(result["owned_group_absent"])
        finally:
            survivor.kill()
            survivor.wait(timeout=5)
            if survivor.stdin is not None:
                survivor.stdin.close()

    def test_unwrapped_control_detects_the_decoy_raw_policy_write(self):
        result = self.run_case(wrapped=False)
        self.assertEqual(result["exit"], 0)
        self.assertEqual(result["test"]["home"], result["decoy"])
        self.assertEqual(result["test"]["umask"], "077")
        self.assertNotEqual(result["policy_after"], result["policy_before"],
                            "Known unsafe control must actually trip the decoy-write receiver")

    def test_wrapper_keeps_raw_writes_out_of_the_decoy_home_and_support(self):
        result = self.run_case()
        row = result["test"]
        self.assertEqual(result["exit"], 0)
        self.assertNotEqual(row["home"], result["decoy"], "The whole Go test needs a throwaway HOME")
        self.assertIsNotNone(row["environment"]["COMMANDEM_HOME"])
        self.assertNotEqual(row["environment"]["COMMANDEM_HOME"], result["support"])
        self.assertEqual(row["home_mode"], "700")
        self.assertEqual(result["policy_after"], result["policy_before"],
                         "A raw write bypassing store guards must never overwrite the decoy owner policy")

    def test_caller_claude_profile_does_not_reach_go_tests(self):
        # Trigger 2026-11-21: a push from inside a Commandem chat inherited the
        # chat's CLAUDE_CONFIG_DIR, so 17 cmd/commandem tests resolved the
        # owner's live profile as (owner request) and failed the pre-push gate.
        control = self.run_case(wrapped=False)
        self.assertIsNotNone(control["test"]["environment"]["CLAUDE_CONFIG_DIR"],
                             "Control must show the caller's profile reaching an unwrapped run")
        result = self.run_case()
        self.assertIsNone(result["test"]["environment"]["CLAUDE_CONFIG_DIR"],
                          "The wrapper must not hand the caller's Claude profile to Go tests")

    def test_default_go_cache_paths_are_pinned_before_home_changes(self):
        result = self.run_case()
        self.assertEqual({key: result["test"]["environment"][key] for key in result["expected_caches"]},
                         result["expected_caches"])
        queries = [row for row in result["calls"] if row["kind"] == "env"]
        self.assertTrue(queries, "Unset cache roots must come from the selected Go executable")
        self.assertTrue(all(row["home"] == result["decoy"] for row in queries),
                        "Resolve Go defaults while the startup HOME is still bound")

    def test_explicit_cache_paths_and_actual_failure_seventeen_are_preserved(self):
        result = self.run_case(explicit_caches=True, exit_code=17)
        self.assertEqual(result["exit"], 17, result["stderr"])
        self.assertIn(b"OWNED_FAKE_GO_FAILURE exit=17", result["stderr"])
        self.assertEqual({key: result["test"]["environment"][key] for key in result["expected_caches"]},
                         result["expected_caches"])

    def test_child_umask_is_022_and_no_week_flag_is_injected(self):
        result = self.run_case()
        self.assertEqual(result["test"]["umask"], "022", "Caller umask077 must not distort Go fixtures")
        self.assertIsNone(result["test"]["environment"]["COMMANDEM_NO_WEEK_BG"],
                          "Global opt-out masks the background-spawn controls")

    def test_default_hook_argv_keeps_package_cap_timeout_and_scope(self):
        result = self.run_case()
        self.assertEqual(result["test"]["argv"], ["test", "-p", "4", "-timeout", "30m", "./..."])

    def test_explicit_test_tail_is_not_silently_widened_to_full_suite(self):
        tail = ["-count=1", "-run", "^TestOwnedOnly$", "./owned-package"]
        result = self.run_case(tail=tail)
        self.assertEqual(result["test"]["argv"], ["test", "-p", "4", *tail])

    def test_separate_package_cap_is_refused_before_any_go_call(self):
        result = self.run_case(tail=["-p", "64", "./owned-package"], expect_test=False)
        self.assertEqual(result["exit"], 2)
        self.assertIn(b"COMMANDEM_GO_JOBS", result["stderr"])
        self.assertEqual(result["calls"], [], "A rejected cap must not start even Go env discovery")
        self.assertEqual(result["policy_after"], result["policy_before"])

    def test_equals_package_cap_is_refused_before_any_go_call(self):
        result = self.run_case(tail=["./owned-package", "-p=64"], expect_test=False)
        self.assertEqual(result["exit"], 2)
        self.assertIn(b"COMMANDEM_GO_JOBS", result["stderr"])
        self.assertEqual(result["calls"], [])

    def test_double_hyphen_package_cap_is_refused_before_any_go_call(self):
        result = self.run_case(tail=["--p", "64", "./owned-package"], expect_test=False)
        self.assertEqual(result["exit"], 2)
        self.assertIn(b"COMMANDEM_GO_JOBS", result["stderr"])
        self.assertEqual(result["calls"], [], "Go accepts --p as a build cap, not a test-only argument")

    def test_double_hyphen_equals_package_cap_is_refused_before_any_go_call(self):
        result = self.run_case(tail=["./owned-package", "--p=64"], expect_test=False)
        self.assertEqual(result["exit"], 2)
        self.assertIn(b"COMMANDEM_GO_JOBS", result["stderr"])
        self.assertEqual(result["calls"], [])

    def test_package_cap_tokens_after_argument_boundary_remain_literal(self):
        for boundary in ("-args", "--args", "--"):
            with self.subTest(boundary=boundary):
                tail = ["./owned-package", boundary, "-p", "64", "-p=32"]
                result = self.run_case(tail=tail)
                self.assertEqual(result["exit"], 0)
                self.assertEqual(result["test"]["argv"], ["test", "-p", "4", *tail])

    def test_private_root_is_gone_and_caches_stay_outside_it_on_pass_and_failure(self):
        # 2026-11-30 disk audit: private homes holding go/pkg/mod and
        # Library/Caches/go-build (about 700 MB each) piled up in $TMPDIR. The
        # wrapper must pin the shared caches before HOME moves and leave no
        # directory behind, even when the Go run fails.
        for code in (0, 17):
            result = self.run_case(exit_code=code)
            self.assertEqual(result["tmp_after"], [], "private test root left behind (exit %d)" % code)
            home = str(Path(result["test"]["environment"]["COMMANDEM_HOME"]).parent)  # private root
            for key in ("GOCACHE", "GOMODCACHE", "GOPATH"):
                value = result["test"]["environment"][key]
                self.assertFalse(value.startswith(home), "%s points inside the private HOME: %s" % (key, value))

    def test_cleanup_refusal_fails_an_otherwise_successful_go_run(self):
        result = self.run_case(fail_cleanup=True)
        self.assertEqual(result["exit"], 1)
        self.assertIn(b"go-test-capped: private test directory cleanup failed", result["stderr"])
        self.assertEqual(result["rm_calls"][:2], ["-rf", "--"])
        self.assertEqual(len(result["rm_calls"]), 3)
        self.assertTrue(result["rm_calls"][2].startswith(str(Path(result["decoy"]) / "tmp")))

    def test_cleanup_refusal_does_not_replace_the_actual_go_failure(self):
        result = self.run_case(fail_cleanup=True, exit_code=17)
        self.assertEqual(result["exit"], 17)
        self.assertIn(b"OWNED_FAKE_GO_FAILURE exit=17", result["stderr"])
        self.assertTrue(result["rm_calls"], "The owned cleanup refusal must actually be delivered")


class FileLineResult(unittest.TextTestResult):
    def _exc_info_to_string(self, err, test):
        # Python3.14's source-line formatter failed while reporting our real
        # umask RED. Preserve frames and the actual exception without asking
        # linecache to load source; unittest still owns failure counts/status.
        kind, value, frame = err
        lines = ["Traceback (file and line):\n"]
        while frame is not None:
            code = frame.tb_frame.f_code
            lines.append(f'  File "{code.co_filename}", line {frame.tb_lineno}, in {code.co_name}\n')
            frame = frame.tb_next
        lines.append(f"{kind.__name__}: {value}\n")
        return "".join(lines)


class FileLineRunner(unittest.TextTestRunner):
    resultclass = FileLineResult


if __name__ == "__main__":
    unittest.main(testRunner=FileLineRunner)
