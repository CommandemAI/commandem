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
if kind == "xcrun" and args[:2] == ["--toolchain", "XcodeDefault"]:
    toolchain = "XcodeDefault"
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
if kind == "xcrun" and args == ["metal", "--version"]:
    available = (state["automatic_available"] if toolchain == "automatic"
                 else state["explicit_default_available"] if toolchain == "XcodeDefault"
                 else state["custom_available"])
    sys.exit(0 if available else 1)
if kind == "xcrun" and args and args[0] == "swift":
    assert toolchain == "XcodeDefault"
    sys.exit(73)
sys.exit(91)
'''


class ToolchainProbeTests(unittest.TestCase):
    def run_case(self, *, native, direct=False, downloaded=True, custom=False,
                 custom_available=False, sandbox=True, executable=True,
                 command=None):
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
                          custom_available, sandbox, executable)
        finally:
            if temporary is not None:
                temporary.cleanup()

    def exercise(self, root, command, native, direct, downloaded, custom,
                 custom_available, sandbox, executable):
        original = SOURCE.read_text()
        state = {"direct_works": direct, "automatic_available": downloaded,
                 "explicit_default_available": False,
                 "custom_available": custom_available,
                 "sandbox_works": sandbox}
        (root / "state.json").write_text(json.dumps(state))
        fake = FAKE.replace("PYTHON", sys.executable, 1)
        tools = root / "bin"
        tools.mkdir()
        endpoints = {}
        expected_counts = {"xcode-select": 1, "sandbox-exec": 1, "xcrun": 2}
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
        probe = [x for x in calls if x["kind"] == "xcrun" and
                 x["argv"][-2:] == ["metal", "--version"]]
        build = command[0] in ("build", "test")
        sandbox_args = ["--disable-sandbox"] if build and not sandbox else []
        base = ["--toolchain", "XcodeDefault", "swift", *command, *sandbox_args]
        expected = base + (["--build-system", "native"] if native else [])
        actual = final[0]["argv"] if len(final) == 1 else None
        receipt = {"source_sha256": hashlib.sha256(original.encode()).hexdigest(),
                   "instrument_sha256": hashlib.sha256(source.encode()).hexdigest(),
                   "endpoint_reversal_exact": reverse == original,
                   "state": state, "custom_toolchains": custom,
                   "command": command, "actual_final_argv": actual,
                   "expected_final_argv": expected, "calls": calls,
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
        self.assertEqual(len(probe), 1 if build and executable and not direct else 0)
        self.assertFalse((root / ".build/Commandem.app").exists())
        # This is the frozen semantic observer: baseline custom opposites fail here.
        self.assertEqual(actual, expected,
                         "Automatic downloaded Metal probe must ignore only custom TOOLCHAINS")
        if probe:
            self.assertEqual(probe[0]["effective_toolchain"], "automatic",
                             "Metal lookup must preserve automatic downloaded search")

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
