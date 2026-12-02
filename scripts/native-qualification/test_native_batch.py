"""Exercise the real Makefile with owned fake native tools; no app/build runs."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest


REPOSITORY = Path(__file__).resolve().parents[2]


class NativeBatchTargetControls(unittest.TestCase):
    def invoke(self, target, full=0, snapshot=0, display="awake", in_vm=False):
        with tempfile.TemporaryDirectory(prefix="native-batch-control-") as raw:
            root = Path(raw)
            (root / "menubar").mkdir()
            (root / "menubar/Sources").mkdir()
            (root / "menubar/Tests").mkdir()
            (root / "menubar/Sources/Fixture").mkdir()
            (root / "menubar/Tests/Fixture").mkdir()
            (root / "menubar/Sources/Fixture/Snapshot.swift").write_text("struct Snapshot {}\n")
            (root / "menubar/Tests/Fixture/SnapshotTests.swift").write_text(
                "import XCTest\n" + "\n".join("final class " + name + ": XCTestCase { func testHealthy() {} }"
                for name in ["SnapshotTests", "LiveSnapshotTests", "RoadmapSnapshotTests", "SnapshotChildLifetimeTests", "SnapshotTestsExtra"]))
            (root / "bin").mkdir()
            (root / "scripts/git-hooks").mkdir(parents=True)
            (root / "Makefile").write_bytes((REPOSITORY / "Makefile").read_bytes())
            log = root / "native.jsonl"
            memo = root / "memo.jsonl"
            recorder = root / "scripts/git-hooks/tested-tree.sh"
            recorder.write_text("#!" + sys.executable + "\nimport json,os,sys\n"
                                "with open(os.environ['NATIVE_CONTROL_MEMO_LOG'],'a') as out: out.write(json.dumps(sys.argv[1:])+'\\n')\n")
            recorder.chmod(0o700)
            # The Makefile's e2e discrimination step calls the capped Go runner; stub it (no Go runs here).
            capped = root / "scripts/git-hooks/go-test-capped.sh"
            capped.write_text("#!/bin/sh\nexit 0\n")
            capped.chmod(0o700)
            swift = ("#!" + sys.executable + "\nimport json,os,sys\n"
                     "args=sys.argv[1:]; filtered='--filter' in args; skipped='--skip' in args\n"
                     "snapshot=(not skipped and (not filtered or 'SnapshotTests' in args[args.index('--filter')+1]))\n"
                     "ordinary=(not filtered or 'SnapshotTests' not in args[args.index('--filter')+1])\n"
                     "with open(os.environ['NATIVE_CONTROL_LOG'],'a') as out: out.write(json.dumps({'argv':args,'snapshot':snapshot,'ordinary':ordinary})+'\\n')\n"
                     "raise SystemExit(int(os.environ['SNAPSHOT_STATUS']) if snapshot else int(os.environ['FULL_STATUS']))\n")
            (root / "menubar/swiftpm.sh").write_text(swift)
            (root / "menubar/swiftpm.sh").chmod(0o700)
            (root / "bin/go").write_text("#!/bin/sh\nexit 0\n")
            (root / "bin/go").chmod(0o700)
            # Unit 4 can be composed without waking a real display: import its
            # actual policy and supply explicit awake native readings at the
            # receiving boundary. This test owns only Makefile orchestration;
            # test_display_awake supplies the asleep/unknown opposites.
            gate = REPOSITORY / "scripts/native-qualification/with-awake-display.py"
            if gate.exists():
                destination = root / "scripts/native-qualification/with-awake-display.py"
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.write_bytes(gate.read_bytes())
            python = ("#!" + sys.executable + "\nimport importlib.util,os,subprocess,sys\n"
                      "if not sys.argv[1:2] or not sys.argv[1].endswith('/with-awake-display.py'): raise SystemExit(0)\n"
                      "spec=importlib.util.spec_from_file_location('owned_gate',sys.argv[1]); mod=importlib.util.module_from_spec(spec); sys.modules[spec.name]=mod; spec.loader.exec_module(mod)\n"
                      "command=sys.argv[3:]; awake=lambda:mod.DisplayState(os.environ['NATIVE_CONTROL_DISPLAY'],'explicit owned fake native display',1,1)\n"
                      "clock=[0.0]; now=lambda:clock[0]; nap=lambda seconds:clock.__setitem__(0,clock[0]+seconds)\n"
                      "def execute(path,argv,search):\n"
                      " if path=='/usr/bin/caffeinate':\n"
                      "  assert argv[1]=='-dimsu'; raise SystemExit(mod.run(command,held=True,read_display=awake,execute=execute,now=now,sleep=nap))\n"
                      " raise SystemExit(subprocess.run(argv).returncode)\n"
                      "raise SystemExit(mod.run(command,read_display=awake,execute=execute))\n")
            (root / "bin/python3").write_text(python)
            (root / "bin/python3").chmod(0o700)
            env = {"PATH": str(root / "bin") + os.pathsep + os.defpath, "HOME": str(root),
                   "NATIVE_CONTROL_LOG": str(log), "FULL_STATUS": str(full), "SNAPSHOT_STATUS": str(snapshot),
                   "NATIVE_CONTROL_MEMO_LOG": str(memo),
                   "NATIVE_CONTROL_DISPLAY": display, "COMMANDEM_SWIFT_TEST_FOCUSED_ROOT": str(root),
                   "COMMANDEM_COMMIT_TESTS": "1"}
            if in_vm:
                env["COMMANDEM_IN_VM"] = "1"
            if target.startswith("focused"):
                # Deliver linked-workbench detection without creating a real
                # repository/commit. All other fake git observations are empty;
                # timing stays best-effort and its EXIT trap remains intact.
                (root / ".git").mkdir()  # Keep the real timing trap inside this owned fixture.
                git = root / "bin/git"
                git.write_text("#!" + sys.executable + "\nimport os,sys\n"
                               "root=os.environ['COMMANDEM_SWIFT_TEST_FOCUSED_ROOT']\n"
                               "if '--git-dir' in sys.argv: print(root+'/.git/worktrees/control')\n"
                               "elif '--git-common-dir' in sys.argv: print(root+'/.git')\n")
                git.chmod(0o700)
                if target == "focused-compile-only":
                    env.pop("COMMANDEM_COMMIT_TESTS")
                if target == "focused-full-override":
                    env["COMMANDEM_FULL_SWIFT_TEST"] = "1"
                changed = ({"focused-snapshot-source": ["menubar/Sources/Fixture/Snapshot.swift"],
                            "focused-snapshot-test": ["menubar/Tests/Fixture/SnapshotTests.swift"]}).get(target, [])
                command = ["/bin/bash", str(REPOSITORY / "scripts/git-hooks/swift-test-focused.sh"), *changed]
            elif target == "rerun":
                script = root / "scripts/swift-rerun-failed.sh"
                script.write_bytes((REPOSITORY / "scripts/swift-rerun-failed.sh").read_bytes())
                failed_log = root / "previous-failure.log"
                failed_log.write_text("Test Case '-[Fixture.RenderStormGuardTests testHealthy]' failed (0.01 seconds).\n")
                command = ["/bin/bash", str(script), str(failed_log)]
            else:
                command = [shutil.which("make"), "-j", "4", target]
            result = subprocess.run(command, cwd=root, env=env,
                                    text=True, capture_output=True, timeout=10)
            rows = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
            result.memo_records = [json.loads(line) for line in memo.read_text().splitlines()] if memo.exists() else []
            return result, rows

    def testOrdinaryFullExcludesActualSnapshotSelector(self):
        result, rows = self.invoke("swift-test-full")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertTrue(rows, "actual fake native receiving command must execute")
        self.assertTrue(all(not row["snapshot"] for row in rows),
                        "SEMANTIC_RED: ordinary full currently selects the renderer; batch split is absent")
        self.assertTrue(any(row["ordinary"] for row in rows))
        self.assertEqual(result.memo_records, [], "Ordinary full alone must never attest complete native qualification")

    def testBatchRunsBothSequentiallyOnceAndEitherFailureFails(self):
        for full, snapshot in [(0, 0), (3, 0), (0, 7), (3, 7)]:
            with self.subTest(full=full, snapshot=snapshot):
                result, rows = self.invoke("swift-test-batch", full, snapshot)
                self.assertEqual([row["ordinary"] for row in rows], [True, False], result.stdout + result.stderr)
                self.assertEqual([row["snapshot"] for row in rows], [False, True], result.stdout + result.stderr)
                self.assertEqual(result.returncode == 0, full == 0 and snapshot == 0)
                self.assertEqual(result.memo_records, [],
                                 "On the host the relaunch cohort does not run, so no complete-suite memo may be written")
                if full == 0:
                    self.assertIn("relaunch cohort NOT RUN on the host", result.stdout + result.stderr)
        for full, snapshot in [(0, 0), (3, 0), (0, 7), (3, 7)]:
            with self.subTest(in_vm=True, full=full, snapshot=snapshot):
                result, rows = self.invoke("swift-test-batch", full, snapshot, in_vm=True)
                self.assertEqual(result.returncode == 0, full == 0 and snapshot == 0)
                self.assertEqual(result.memo_records, [["record", "swift-full"]] if full == 0 and snapshot == 0 else [],
                                 "Only both successful cohorts, with the relaunch cohort run in the VM, may write the complete-suite memo, exactly once")

    def testHostRefusesTheAppLaunchingTargets(self):
        for target in ["menubar-relaunch-test", "soak"]:
            with self.subTest(target=target):
                result, rows = self.invoke(target)
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(rows, [], "nothing may reach the native receiver on the host")
                self.assertIn("-vm", result.stdout + result.stderr, "the refusal must name the VM target")
        # Control that the refusal can be lifted only by the guest marker: with it set, the relaunch gate is reached.
        result, rows = self.invoke("menubar-relaunch-test", in_vm=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def testLegacyAllTestsCallerStillIncludesSnapshotAndPropagatesItsFailure(self):
        result, rows = self.invoke("menubar-test", snapshot=7)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(sum(row["snapshot"] for row in rows), 1)

    def assertExactSnapshotRegex(self, pattern):
        self.assertIsNotNone(re.search(pattern, "Fixture.SnapshotTests/testHealthy"))
        for name in ["LiveSnapshotTests", "RoadmapSnapshotTests", "SnapshotChildLifetimeTests", "SnapshotTestsExtra"]:
            self.assertIsNone(re.search(pattern, "Fixture." + name + "/testHealthy"), "Unrelated similarly named class must remain selected: " + name)

    def testOrdinarySkipAndSnapshotFilterAreExactClassBoundaries(self):
        result, rows = self.invoke("swift-test-batch")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(len(rows), 2)
        self.assertExactSnapshotRegex(rows[0]["argv"][rows[0]["argv"].index("--skip") + 1])
        self.assertExactSnapshotRegex(rows[1]["argv"][rows[1]["argv"].index("--filter") + 1])

    @unittest.skipUnless(sys.platform == "darwin", "The focused hook's existing Xcode availability probe requires macOS")
    def testChangedSnapshotSourceAndTestStillCompileButDeferOnlyExactRenderer(self):
        for target in ["focused-snapshot-source", "focused-snapshot-test"]:
            with self.subTest(target=target):
                result, rows = self.invoke(target)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertTrue(any(row["argv"][:1] == ["build"] for row in rows), "Still compile package and test targets")
                actual = [row for row in rows if row["argv"][:1] == ["test"]]
                self.assertEqual(len(actual), 1)
                args = actual[0]["argv"]
                self.assertIn("--skip", args, "SEMANTIC_RED: changed Snapshot source/test currently runs renderer in focused hook instead of deferring exact class")
                self.assertExactSnapshotRegex(args[args.index("--skip") + 1])
                pattern = args[args.index("--filter") + 1]
                for name in ["SnapshotChildLifetimeTests", "LiveSnapshotTests", "RoadmapSnapshotTests"]:
                    self.assertIsNotNone(re.search(pattern, "Fixture." + name + "/testHealthy"), "Focused relevant helper and similarly named tests stay reachable")

    def testAsleepAndUnknownCohortsRefuseBeforeActualNativeReceiver(self):
        for target in ["swift-test-full", "snapshot-test", "swift-test-batch"]:
            for state in ["asleep", "unknown"]:
                with self.subTest(target=target, state=state):
                    result, rows = self.invoke(target, display=state)
                    self.assertNotEqual(result.returncode, 0, "SEMANTIC_RED: unguarded baseline starts native work on invalid display")
                    self.assertEqual(rows, [], "No actual fake native receiver may execute on invalid display")
                    self.assertEqual(result.memo_records, [])
                    self.assertIn("INSTRUMENT_INVALID: display " + state, result.stdout + result.stderr)

    def testTriageRerunRequiresAwakeAndNeverWritesCompleteSuiteMemo(self):
        for state in ["awake", "asleep", "unknown"]:
            with self.subTest(state=state):
                result, rows = self.invoke("rerun", display=state)
                self.assertEqual(result.memo_records, [])
                if state == "awake":
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    self.assertEqual(len(rows), 1)
                    self.assertEqual(rows[0]["argv"][:1], ["test"])
                    self.assertIn("RenderStormGuardTests", " ".join(rows[0]["argv"]))
                else:
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(rows, [])
                    self.assertIn("INSTRUMENT_INVALID: display " + state, result.stdout + result.stderr)

    @unittest.skipUnless(sys.platform == "darwin", "The focused hook's existing Xcode availability probe requires macOS")
    def testFocusedAwakeHealthyAndAsleepUnknownOppositesUseSameRealHook(self):
        for state in ["awake", "asleep", "unknown"]:
            with self.subTest(state=state):
                result, rows = self.invoke("focused", display=state)
                if "Xcode Swift not available" in result.stdout:
                    self.fail("INSTRUMENT_INVALID: native hook availability control not delivered")
                if state == "awake":
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    self.assertGreaterEqual(len(rows), 2, "Actual fake package build and focused test must both receive argv")
                else:
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(rows, [])
                    self.assertIn("INSTRUMENT_INVALID: display " + state, result.stdout + result.stderr)

    @unittest.skipUnless(sys.platform == "darwin", "The focused hook's existing Xcode availability probe requires macOS")
    def testCompileOnlyAndFullOverrideBothRequireAwakeBeforeAnyNativeReceiver(self):
        for target, mode, expected_tests in [("focused-compile-only", "compile-only", 0),
                                             ("focused-full-override", "full", 2)]:
            for state in ["awake", "asleep", "unknown"]:
                with self.subTest(target=target, state=state):
                    result, rows = self.invoke(target, display=state)
                    self.assertIn("swift-test-focused: mode=" + mode, result.stdout)
                    if state == "awake":
                        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                        self.assertEqual(sum(row["argv"][:1] == ["build"] for row in rows), 1)
                        self.assertEqual(sum(row["argv"][:1] == ["test"] for row in rows), expected_tests)
                        # Host run: the relaunch cohort is not run, so the complete-suite memo is never written here.
                        self.assertEqual(result.memo_records, [])
                    else:
                        self.assertNotEqual(result.returncode, 0)
                        self.assertEqual(rows, [])
                        self.assertEqual(result.memo_records, [])
                        self.assertIn("INSTRUMENT_INVALID: display " + state, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
