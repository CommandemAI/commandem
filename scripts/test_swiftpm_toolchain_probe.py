#!/usr/bin/env python3
"""Check SwiftPM routing using private endpoint fakes; never invoke Xcode.

Run with Python's standard library. --source selects a wrapper copy and
--evidence-root retains raw fixture receipts; neither is a production bypass.
"""
import argparse
import difflib
import hashlib
import json
import os
from pathlib import Path
import shlex
import signal
import subprocess
import sys
import tempfile
import time
import unittest

SOURCE = Path(__file__).resolve().parents[1] / "menubar" / "swiftpm.sh"
EVIDENCE = None
FAKE = r'''#!PYTHON
import json, os, pathlib, sys
root = pathlib.Path(os.environ["CM_PROBE_ROOT"])
state = json.loads((root / "state.json").read_text())
kind = pathlib.Path(sys.argv[0]).name
args = sys.argv[1:]
toolchain = os.environ.get("TOOLCHAINS") or "automatic"
# Generic --toolchain stripping (was XcodeDefault-only): the kill-cache
# retry's fallback diagnostic probes an arbitrary installed identifier, not
# just XcodeDefault/the ambient TOOLCHAINS value.
if kind == "xcrun" and args[:1] == ["--toolchain"] and len(args) >= 2:
    toolchain = args[1]
    args = args[2:]
record = {"kind": kind, "pid": os.getpid(), "ppid": os.getppid(),
          "argv": sys.argv[1:], "effective_toolchain": toolchain,
          "developer_dir": os.environ.get("DEVELOPER_DIR"),
          "inherited_toolchains": os.environ.get("TOOLCHAINS")}
with (root / "calls.jsonl").open("a") as output:
    output.write(json.dumps(record) + "\n")
if kind == "xcode-select":
    assert args == ["-p"]
    print(os.environ["DEVELOPER_DIR"])
    sys.exit(0)
if kind == "sandbox-exec":
    sys.exit(0 if state["sandbox_works"] else 1)
if kind == "metal":
    assert args == ["--version"]
    sys.exit(0 if state["direct_works"] else 1)
if kind == "xcrun" and args == ["--kill-cache"]:
    # Best-effort; the real script ignores this call's own exit status and
    # only ever acts on the re-probe that follows it.
    sys.exit(0)
if kind == "xcrun" and args == ["metal", "--version"]:
    if toolchain == "automatic":
        # A SECOND automatic probe (after an xcrun --kill-cache) models a
        # stale-cache recovery: it can answer differently from the FIRST.
        # Call count is persisted across separate fake-process invocations.
        counter_path = root / "automatic_probe_calls.count"
        n = (int(counter_path.read_text()) if counter_path.exists() else 0) + 1
        counter_path.write_text(str(n))
        available = (state["automatic_available"] if n == 1
                     else state["after_kill_cache_available"])
    elif toolchain == "XcodeDefault":
        available = state["explicit_default_available"]
    elif state.get("installed_toolchain_id") and toolchain == state["installed_toolchain_id"]:
        available = state["identifier_works"]
    else:
        available = state["custom_available"]
    sys.exit(0 if available else 1)
if kind == "xcodebuild" and args == ["-showComponent", "MetalToolchain"]:
    installed = state.get("installed_toolchain_id")
    if installed:
        print("Status: installed")
        print("Toolchain Identifier: " + installed)
        sys.exit(0)
    sys.exit(1)
if kind == "xcrun" and args and args[0] == "swift":
    assert toolchain == "XcodeDefault"
    sys.exit(73)
sys.exit(91)
'''


class ToolchainProbeTests(unittest.TestCase):
    def run_case(self, *, native, direct=False, downloaded=True, custom=False,
                 custom_available=False, sandbox=True, executable=True,
                 command=None, after_kill_cache=None, installed_toolchain_id=None,
                 identifier_works=False, default_jobs=None, jobs_env=None):
        command = command or ["build", "-c", "release", "--jobs", "2"]
        temporary = None
        if EVIDENCE is None:
            temporary = tempfile.TemporaryDirectory(prefix="cm-swiftpm-probe-")
            root = Path(temporary.name)
        else:
            root = EVIDENCE / self._testMethodName
            root.mkdir(parents=True, exist_ok=False)
        try:
            self.exercise(root, command, native, direct, downloaded, custom,
                          custom_available, sandbox, executable,
                          after_kill_cache, installed_toolchain_id, identifier_works,
                          default_jobs, jobs_env)
        finally:
            if temporary is not None:
                temporary.cleanup()

    def exercise(self, root, command, native, direct, downloaded, custom,
                 custom_available, sandbox, executable, after_kill_cache,
                 installed_toolchain_id, identifier_works, default_jobs, jobs_env):
        original = SOURCE.read_text()
        # after_kill_cache=None means "a retry changes nothing" (the common
        # case in the pre-existing, pre-kill-cache test fixtures below): the
        # SECOND automatic probe answers the same as the first.
        after_kill_cache_available = downloaded if after_kill_cache is None else after_kill_cache
        state = {"direct_works": direct, "automatic_available": downloaded,
                 "after_kill_cache_available": after_kill_cache_available,
                 "explicit_default_available": False,
                 "custom_available": custom_available,
                 "installed_toolchain_id": installed_toolchain_id,
                 "identifier_works": identifier_works,
                 "sandbox_works": sandbox}
        (root / "state.json").write_text(json.dumps(state))
        fake = FAKE.replace("PYTHON", sys.executable, 1)
        tools = root / "bin"
        tools.mkdir()
        endpoints = {}
        expected_counts = {"xcode-select": 1, "sandbox-exec": 1, "xcrun": 5,
                           "xcodebuild": 1}
        for kind in expected_counts:
            path = tools / kind
            path.write_text(fake)
            path.chmod(0o700)
            endpoints[kind] = path
            self.assertEqual(original.count("/usr/bin/" + kind),
                             expected_counts[kind], "INVALID source endpoints")
        developer = root / "selected-developer"
        metal = developer / "Toolchains/XcodeDefault.xctoolchain/usr/bin/metal"
        metal.parent.mkdir(parents=True)
        metal.write_text(fake)
        metal.chmod(0o700 if executable else 0o600)
        source = original
        for kind, path in endpoints.items():
            source = source.replace("/usr/bin/" + kind, shlex.quote(str(path)))
        reverse = source
        for kind, path in endpoints.items():
            reverse = reverse.replace(shlex.quote(str(path)), "/usr/bin/" + kind)
        self.assertEqual(reverse, original, "INVALID endpoint-only substitution")
        wrapper = root / "swiftpm.sh"
        wrapper.write_text(source)
        (root / "endpoints.diff").write_text("".join(difflib.unified_diff(
            original.splitlines(True), source.splitlines(True),
            fromfile="source", tofile="endpoint-instrument")))
        home = root / "home"
        home.mkdir()
        env = {"PATH": "/usr/bin:/bin", "HOME": str(home),
               "CFFIXED_USER_HOME": str(home), "LANG": "C", "LC_ALL": "C",
               "CM_PROBE_ROOT": str(root), "DEVELOPER_DIR": str(developer)}
        if jobs_env is not None:
            env["COMMANDEM_SWIFT_JOBS"] = jobs_env
        if custom:
            env["TOOLCHAINS"] = "fixture.custom"
        started = time.monotonic()
        child = subprocess.Popen(["/bin/bash", str(wrapper), *command], cwd=root,
                                 env=env, stdout=subprocess.PIPE,
                                 stderr=subprocess.PIPE, start_new_session=True,
                                 umask=0o022)
        timed_out = False
        signals = []
        try:
            stdout, stderr = child.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            timed_out = True
            for name, sig in [("TERM", signal.SIGTERM), ("KILL", signal.SIGKILL)]:
                try:
                    os.killpg(child.pid, sig)
                    signals.append(name)
                except ProcessLookupError:
                    pass
                try:
                    stdout, stderr = child.communicate(timeout=2)
                    break
                except subprocess.TimeoutExpired:
                    continue
            else:
                raise RuntimeError("INVALID owned fixture could not be joined")
        seconds = time.monotonic() - started
        try:
            os.killpg(child.pid, 0)
            absent = False
        except ProcessLookupError:
            absent = True
        (root / "stdout").write_bytes(stdout)
        (root / "stderr").write_bytes(stderr)
        calls_path = root / "calls.jsonl"
        calls = ([json.loads(line) for line in calls_path.read_text().splitlines()]
                 if calls_path.exists() else [])
        final = [x for x in calls if x["kind"] == "xcrun" and
                 x["argv"][:3] == ["--toolchain", "XcodeDefault", "swift"]]
        automatic_probe = [x for x in calls if x["kind"] == "xcrun" and
                           x["argv"][-2:] == ["metal", "--version"] and
                           x["effective_toolchain"] == "automatic"]
        identifier_probe = [x for x in calls if x["kind"] == "xcrun" and
                            x["argv"][-2:] == ["metal", "--version"] and
                            installed_toolchain_id and
                            x["effective_toolchain"] == installed_toolchain_id]
        kill_cache_calls = [x for x in calls if x["kind"] == "xcrun" and
                            x["argv"] == ["--kill-cache"]]
        xcodebuild_calls = [x for x in calls if x["kind"] == "xcodebuild"]
        build = command[0] in ("build", "test")
        sandbox_args = ["--disable-sandbox"] if build and not sandbox else []
        expected_command = command
        if default_jobs is not None:
            expected_command = [command[0], "--jobs", default_jobs, *command[1:]]
        base = ["--toolchain", "XcodeDefault", "swift", *expected_command, *sandbox_args]
        expected = base + (["--build-system", "native"] if native else [])
        actual = final[0]["argv"] if len(final) == 1 else None

        # Derived model of the route (mirrors swiftpm.sh's own if/elif/else):
        # a probe phase runs only when build/test needs the fallback at all
        # (executable + the direct Metal binary itself still failing); a
        # kill-cache retry fires only when the FIRST automatic probe failed;
        # the diagnostic (xcodebuild + an optional identifier probe) fires
        # only when the retry ALSO failed. Asserting `native == route_native`
        # below catches an authoring mistake in a test's own expectation,
        # not just a script regression.
        metal_broken = not direct
        probe_phase = build and executable and metal_broken
        first_probe_ok = downloaded
        retry_needed = probe_phase and not first_probe_ok
        second_probe_ok = after_kill_cache_available
        diagnostic_needed = retry_needed and not second_probe_ok
        route_native = probe_phase and (first_probe_ok or (retry_needed and second_probe_ok))
        identifier_attempted = diagnostic_needed and bool(installed_toolchain_id)
        expected_automatic_probe_calls = (1 if probe_phase else 0) + (1 if retry_needed else 0)
        expected_kill_cache_calls = 1 if retry_needed else 0
        expected_xcodebuild_calls = 1 if diagnostic_needed else 0
        expected_identifier_probe_calls = 1 if identifier_attempted else 0

        receipt = {"source_sha256": hashlib.sha256(original.encode()).hexdigest(),
                   "instrument_sha256": hashlib.sha256(source.encode()).hexdigest(),
                   "endpoint_reversal_exact": reverse == original,
                   "state": state, "custom_toolchains": custom,
                   "command": command, "actual_final_argv": actual,
                   "expected_final_argv": expected, "calls": calls,
                   "kill_cache_calls": len(kill_cache_calls),
                   "xcodebuild_calls": len(xcodebuild_calls),
                   "automatic_probe_calls": len(automatic_probe),
                   "identifier_probe_calls": len(identifier_probe),
                   "child_pid": child.pid, "child_waited": True,
                   "exit_code": child.returncode, "seconds": seconds,
                   "timed_out": timed_out, "signals": signals,
                   "owned_group_absent": absent,
                   "no_app_bundle": not (root / ".build/Commandem.app").exists()}
        (root / "receipt.json").write_text(json.dumps(receipt, indent=2) + "\n")
        self.assertFalse(timed_out, "INVALID fixture timeout")
        self.assertEqual(signals, [], "INVALID fixture signals")
        self.assertTrue(absent, "INVALID unresolved fixture process")
        self.assertEqual(child.returncode, 73, "INVALID fake Swift sentinel")
        self.assertEqual(len(final), 1, "INVALID final Swift delivery")
        self.assertTrue(actual in (base, base + ["--build-system", "native"]),
                        "INVALID unrelated argument mutation")
        self.assertTrue(all(x["developer_dir"] == str(developer) for x in calls),
                        "INVALID selected-developer delivery")
        self.assertEqual(final[0]["inherited_toolchains"],
                         "fixture.custom" if custom else None,
                         "INVALID probe scope changed final Swift environment")
        self.assertEqual(sum(x["kind"] == "xcode-select" for x in calls), 1)
        self.assertEqual(sum(x["kind"] == "sandbox-exec" for x in calls),
                         1 if build else 0)
        self.assertEqual(sum(x["kind"] == "metal" for x in calls),
                         1 if build and executable else 0)
        self.assertEqual(native, route_native,
                         "test expectation disagrees with the derived routing model")
        self.assertEqual(len(automatic_probe), expected_automatic_probe_calls)
        self.assertEqual(len(kill_cache_calls), expected_kill_cache_calls)
        self.assertEqual(len(xcodebuild_calls), expected_xcodebuild_calls)
        self.assertEqual(len(identifier_probe), expected_identifier_probe_calls)
        self.assertFalse((root / ".build/Commandem.app").exists())
        # This is the frozen semantic observer: baseline custom opposites fail here.
        self.assertEqual(actual, expected,
                         "Automatic downloaded Metal probe must ignore only custom TOOLCHAINS")
        if automatic_probe:
            self.assertEqual(automatic_probe[0]["effective_toolchain"], "automatic",
                             "Metal lookup must preserve automatic downloaded search")
        # "Print one line saying which route was taken" -- every reachable
        # branch of the if/elif/else must disclose itself on stdout, not
        # just change behavior silently.
        if retry_needed and second_probe_ok:
            self.assertIn(b"recovered via xcrun --kill-cache", stdout)
        elif identifier_attempted and identifier_works:
            self.assertIn(installed_toolchain_id.encode(), stdout)
            self.assertIn(b"deliberately NOT taken", stdout)
        elif diagnostic_needed:
            self.assertIn(b"no alternate Metal toolchain route was available", stdout)

    def test_build_defaults_to_two_jobs(self):
        self.run_case(native=False, direct=True, command=["build", "-c", "release"],
                      default_jobs="2")

    def test_test_respects_default_override(self):
        self.run_case(native=False, direct=True, command=["test", "--help"],
                      default_jobs="3", jobs_env="3")

    def test_explicit_jobs_win(self):
        for args in (["--jobs", "4"], ["--jobs=4"], ["-j", "4"], ["-j4"]):
            self.run_case(native=False, direct=True, command=["build", *args],
                          jobs_env="3")

    def test_default_downloaded_fallback(self):
        self.run_case(native=True)

    def test_custom_missing_automatic_available(self):
        self.run_case(native=True, custom=True, custom_available=False)

    def test_custom_available_automatic_missing(self):
        self.run_case(native=False, downloaded=False, custom=True,
                      custom_available=True)

    def test_working_direct_metal(self):
        self.run_case(native=False, direct=True)

    def test_downloaded_default_unavailable(self):
        self.run_case(native=False, downloaded=False)

    def test_nonbuild_keeps_original_arguments(self):
        self.run_case(native=False, command=["package", "describe"])

    def test_confined_sandbox_keeps_both_flags(self):
        self.run_case(native=True, sandbox=False)

    def test_nonexecutable_direct_metal_preserves_guard(self):
        self.run_case(native=False, executable=False)

    # ---- Change B: xcrun --kill-cache retry (2026-10-20 audit) ----

    def test_kill_cache_recovers_native_engine(self):
        # First automatic probe fails (stale xcrun lookup cache); the SAME
        # probe after `xcrun --kill-cache` succeeds, exactly the sequence
        # observed by hand on the audited host.
        self.run_case(native=True, downloaded=False, after_kill_cache=True)

    def test_kill_cache_fails_then_identifier_available_but_deferred(self):
        # Retry doesn't help either, but a real Metal toolchain IS
        # selectable by its own identifier. The route must still NOT change
        # (unverified -- no real build to confirm SwiftPM honors a
        # step-scoped TOOLCHAINS); this only discloses what it found.
        self.run_case(native=False, downloaded=False, after_kill_cache=False,
                      installed_toolchain_id="com.apple.dt.toolchain.Metal.14E300",
                      identifier_works=True)

    def test_kill_cache_fails_and_no_identifier_found(self):
        # Retry doesn't help, and xcodebuild reports no installed Metal
        # toolchain identifier either -- the known XcodeDefault-stub
        # failure mode, now with one diagnostic attempt on record.
        self.run_case(native=False, downloaded=False, after_kill_cache=False)

    def test_kill_cache_fails_identifier_found_but_itself_unusable(self):
        # An identifier was found but probing IT also fails: the diagnostic
        # must still attempt it (so the finding is on record) and still not
        # change the route.
        self.run_case(native=False, downloaded=False, after_kill_cache=False,
                      installed_toolchain_id="com.apple.dt.toolchain.Metal.14E300",
                      identifier_works=False)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, default=SOURCE)
    parser.add_argument("--evidence-root", type=Path)
    parser.add_argument("--case", action="append", help="Run a named finite control")
    args = parser.parse_args()
    SOURCE = args.source.resolve()
    EVIDENCE = args.evidence_root.resolve() if args.evidence_root else None
    if EVIDENCE is not None:
        EVIDENCE.mkdir(parents=True, exist_ok=False)
    if args.case:
        names = unittest.defaultTestLoader.getTestCaseNames(ToolchainProbeTests)
        if any(name not in names for name in args.case):
            parser.error("--case must name an existing finite control")
        suite = unittest.TestSuite(ToolchainProbeTests(name) for name in args.case)
    else:
        suite = unittest.defaultTestLoader.loadTestsFromTestCase(ToolchainProbeTests)
    result = unittest.TextTestRunner(verbosity=2).run(suite)
    sys.exit(0 if result.wasSuccessful() else 1)
