#!/usr/bin/env python3
"""Barrier-driven VM build-order checks; all native and VM tools are fakes.

The first real live-snapshots-vm script owns the gate and pauses in fake Swift.
The contender must reach the guard's wait barrier without reaching Swift, then
reach Swift after the first script exits and releases its gate. No timed sleep
is used to infer ordering. Run through the root coordinator's build slot.
"""
import os
from pathlib import Path
import select
import shutil
import signal
import subprocess
import tempfile
import time
import unittest


REPO = Path(__file__).resolve().parents[1]
TARGETS = ("live-snapshots-vm", "swift-test-batch-vm", "soak-vm")


class VMGateBuildOrderTests(unittest.TestCase):
    def fixture(self, root):
        scripts = root / "scripts"
        scripts.mkdir()
        (root / "menubar").mkdir()
        (root / "bin").mkdir()
        (root / "locks").mkdir()
        shutil.copy2(REPO / "Makefile", root / "Makefile")
        for name in (*TARGETS, "vm-gate-guard"):
            shutil.copy2(REPO / "scripts" / (name + ".sh"), scripts)
        self.write(scripts / "vm-load-gate.sh", "vm_load_gate() { return 0; }\n")
        self.write(scripts / "vm-orphan-cleanup.sh", "vm_cleanup_orphans() { :; }\n")
        self.write(scripts / "go-toolchain.sh", "#!/bin/bash\nprintf '/tmp/fake-go\\n'\n")
        # Prevent inspection of real host processes. Contention is proved by the
        # lock owned by the live first script, not by a synthetic pgrep result.
        self.write(root / "bin" / "commandem", "#!/bin/bash\n[ \"$1 $2\" = 'slot run' ] || exit 97\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n")
        self.write(root / "bin" / "pgrep", "#!/bin/bash\nexit 1\n")
        self.write(root / "bin" / "tart", '#!/bin/bash\n[ "$1" = list ] || { echo UNEXPECTED_VM; exit 99; }\necho "local fixture stopped"\n')
        self.write(root / "barrier.sh", "sleep() { echo VM_WAITING; read -r release; }\n")
        self.write(root / "menubar" / "swiftpm.sh", '''#!/bin/bash
[ "$GIT_CONFIG_COUNT:$GIT_CONFIG_KEY_0:$GIT_CONFIG_VALUE_0" = '1:safe.bareRepository:all' ] || exit 98
printf 'SWIFT_BUILD %s\\n' "$*"
read -r release
# Stop before any stage/boot/activation; this is a build-order test only.
exit 73
''')
        env = os.environ.copy()
        for name in ("COMMANDEM_SLOT_CONTROL", "COMMANDEM_SLOT_HELD", "BASH_ENV",
                     "COMMANDEM_QA_VM", "COMMANDEM_VM_NAME"):
            env.pop(name, None)
        env.update(HOME=str(root), COMMANDEM_HOME=str(root),
                   COMMANDEM_SUPPORT_DIR=str(root), VM_GATE_LOCK_DIR=str(root / "locks"),
                   COMMANDEM_TEST_VM="fixture", COMMANDEM_VM_GATE_WAIT="60",
                   PATH=str(root / "bin") + os.pathsep + env["PATH"],
                   BASH_ENV=str(root / "barrier.sh"))
        return env

    @staticmethod
    def write(path, text):
        path.write_text(text)
        path.chmod(0o755)

    def start(self, root, env, argv):
        proc = subprocess.Popen(argv, cwd=root, env=env, stdin=subprocess.PIPE,
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                start_new_session=True)
        self.addCleanup(self.stop, proc)
        return proc

    @staticmethod
    def stop(proc):
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        proc.wait(timeout=5)
        proc.stdin.close()
        proc.stdout.close()

    def event(self, proc):
        deadline = time.monotonic() + 10
        line = bytearray()
        seen = []
        while time.monotonic() < deadline:
            remaining = deadline - time.monotonic()
            if not select.select([proc.stdout], [], [], max(0, remaining))[0]:
                break
            char = os.read(proc.stdout.fileno(), 1)
            if not char:
                self.fail(f"process exited before barrier: {seen!r} {line!r}")
            if char != b"\n":
                line.extend(char)
                continue
            text = line.decode(errors="replace")
            line.clear()
            seen.append(text)
            if text in ("VM_WAITING", "VM_RESUMING", "VM_LOAD_WAITING", "SLOT_YIELDED") or text.startswith("SWIFT_BUILD") or text == "UNEXPECTED_VM":
                return text
        self.fail(f"barrier timed out: {seen!r} {line!r}")

    @staticmethod
    def release(proc):
        proc.stdin.write(b"release\n")
        proc.stdin.flush()

    def check_order(self, root, env, target, via_make, guest="fixture"):
        holder_script = "scripts/holder.sh" if (root / "scripts/holder.sh").exists() else "scripts/live-snapshots-vm.sh"
        holder = self.start(root, env, ["bash", holder_script])
        self.assertEqual(self.event(holder), "SWIFT_BUILD build -c debug")
        lock = root / "locks" / f"commandem-vm-gate-{guest}.lock"
        self.assertEqual((lock / "pid").read_text().strip(), str(holder.pid))
        argv = ["make", "--no-print-directory", target] if via_make else ["bash", f"scripts/{target}.sh"]
        waiter = self.start(root, env, argv)
        self.assertEqual(self.event(waiter), "VM_WAITING", "Swift started before the active VM gate released")
        self.assertIsNone(holder.poll(), "active live-snapshots-vm exited before contention")
        self.release(holder)
        self.assertEqual(holder.wait(timeout=5), 73)
        self.assertFalse(lock.exists(), "first script failed to release its gate")
        self.release(waiter)
        args = "build --build-tests -c debug" if target == "swift-test-batch-vm" else "build -c debug"
        self.assertEqual(self.event(waiter), "SWIFT_BUILD " + args)
        self.release(waiter)
        self.assertEqual(waiter.wait(timeout=5), 2 if via_make else 73)
        self.assertFalse(lock.exists(), "second script failed to release its gate")

    def test_waits_before_swift_and_proceeds_after_gate_release(self):
        for target in TARGETS:
            for via_make in (False, True):
                with self.subTest(target=target, via_make=via_make):
                    with tempfile.TemporaryDirectory(prefix="vm-gate-build-") as directory:
                        root = Path(directory)
                        self.check_order(root, self.fixture(root), target, via_make)

    def test_two_qa_guests_allow_overlapping_builds(self):
        with tempfile.TemporaryDirectory(prefix="vm-pool-") as directory:
            root = Path(directory)
            env = self.fixture(root)
            del env["COMMANDEM_TEST_VM"]
            self.write(root / "bin" / "tart", """#!/bin/bash
[ "$1" = list ] || exit 99
echo 'local commandem-tahoe27-qa stopped'
echo 'local commandem-tahoe27-qa-2 stopped'
""")
            self.write(root / "menubar" / "swiftpm.sh", """#!/bin/bash
. ../scripts/vm-gate-guard.sh
vm_gate_inherited || exit 98
echo "SWIFT_BUILD $COMMANDEM_VM_LEASE_NAME"
read -r release
exit 73
""")
            first = self.start(root, env, ["bash", "scripts/live-snapshots-vm.sh"])
            self.assertEqual(self.event(first), "SWIFT_BUILD commandem-tahoe27-qa")
            second = self.start(root, env, ["bash", "scripts/swift-test-batch-vm.sh"])
            self.assertEqual(self.event(second), "SWIFT_BUILD commandem-tahoe27-qa-2")
            self.assertIsNone(first.poll())
            for proc in (first, second):
                self.release(proc)
                self.assertEqual(proc.wait(timeout=5), 73)
            self.assertFalse(list((root / "locks").glob("*.lock")))

    def test_one_installed_qa_guest_serializes(self):
        with tempfile.TemporaryDirectory(prefix="vm-pool-one-") as directory:
            root = Path(directory)
            env = self.fixture(root)
            del env["COMMANDEM_TEST_VM"]
            guest = "commandem-tahoe27-qa"
            self.write(root / "bin" / "tart", f"#!/bin/bash\necho 'local {guest} stopped'\n")
            self.check_order(root, env, "swift-test-batch-vm", False, guest)

    def test_qa_pin_serializes_even_when_another_guest_is_available(self):
        with tempfile.TemporaryDirectory(prefix="vm-pool-pin-") as directory:
            root = Path(directory)
            env = self.fixture(root)
            env.update(COMMANDEM_QA_VM="fixture", COMMANDEM_TEST_VM="ignored")
            self.write(root / "bin" / "tart", """#!/bin/bash
echo 'local fixture stopped'
echo 'local commandem-tahoe27-qa-2 stopped'
""")
            self.check_order(root, env, "swift-test-batch-vm", False)

    def test_fresh_install_uses_the_selected_guest_and_output(self):
        with tempfile.TemporaryDirectory(prefix="vm-pool-fresh-") as directory:
            root = Path(directory)
            env = self.fixture(root)
            del env["COMMANDEM_TEST_VM"]
            shutil.copy2(REPO / "scripts/fresh-install-vm.sh", root / "scripts")
            self.write(root / "bin" / "tart", """#!/bin/bash
[ "$1" = list ] || exit 99
echo 'local commandem-tahoe27-qa stopped'
echo 'local commandem-tahoe27-qa-2 stopped'
""")
            self.write(root / "scripts" / "vm-run.sh", """#!/bin/bash
. "$(dirname "$0")/vm-gate-guard.sh"
vm_gate_inherited || exit 98
[ "$COMMANDEM_VM_LEASE_NAME" = commandem-tahoe27-qa-2 ] || exit 97
while [ "$#" -gt 1 ] && [ "$1" != --fetch ]; do shift; done
[ "$1" = --fetch ] || exit 96
printf 'PASS %s\n' "$COMMANDEM_VM_LEASE_NAME" > "${2#fresh-out:}/result.txt"
""")
            app = root / "fixture.dmg"
            app.touch()
            primary_lock = root / "locks" / "commandem-vm-gate-commandem-tahoe27-qa.lock"
            primary_lock.mkdir()
            (primary_lock / "pid").write_text(f"{os.getpid()}\n")
            result = subprocess.run(
                ["bash", "scripts/fresh-install-vm.sh", str(app)], cwd=root,
                env=env, capture_output=True, text=True, timeout=10
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertTrue(primary_lock.exists())
            self.assertFalse((root / "locks" / "commandem-vm-gate-commandem-tahoe27-qa-2.lock").exists())
            output = root / "menubar/.fresh-install-vm/commandem-tahoe27-qa-2/result.txt"
            self.assertEqual(output.read_text(), "PASS commandem-tahoe27-qa-2\n")

    def plant_build_before_guard(self, root, target):
        path = root / "scripts" / (target + ".sh")
        text = path.read_text()
        builds = [line for line in text.splitlines(True) if "commandem slot run --label vm-swift-build" in line]
        self.assertEqual(len(builds), 1, "control requires exactly one build")
        build = builds[0]
        text = text.replace(build, "")
        guard = next(line for line in text.splitlines(True) if line.startswith("vm_gate_acquire"))
        path.write_text(text.replace(guard, build + guard))

    def test_snapshot_build_before_guard_control(self):
        # Explicit red mode returns a failing assertion for the coordinator's
        # red/green receipt; normal mode proves the instrument rejects the bug.
        for via_make in (False, True):
            with self.subTest(via_make=via_make):
                with tempfile.TemporaryDirectory(prefix="vm-gate-control-") as directory:
                    root = Path(directory)
                    env = self.fixture(root)
                    # Start the real holder before planting the contender defect.
                    # check_order starts its holder from a preserved script copy.
                    shutil.copy2(root / "scripts/live-snapshots-vm.sh", root / "scripts/holder.sh")
                    self.plant_build_before_guard(root, "live-snapshots-vm")
                    if os.environ.get("VM_GATE_BUILD_ORDER_RED") == "1":
                        self.check_order(root, env, "live-snapshots-vm", via_make)
                    else:
                        with self.assertRaisesRegex(AssertionError, "Swift started before"):
                            self.check_order(root, env, "live-snapshots-vm", via_make)

    def test_yields_slot_before_load_gate_wait(self):
        for target in TARGETS:
            with self.subTest(target=target):
                with tempfile.TemporaryDirectory(prefix="vm-load-wait-") as directory:
                    root = Path(directory)
                    env = self.fixture(root)
                    # A deterministic load wait must also be outside build capacity.
                    self.write(root / "scripts/vm-load-gate.sh",
                               "vm_load_gate() { echo VM_LOAD_WAITING; read -r release; return 75; }\n")
                    with (root / "scripts/vm-gate-guard.sh").open("a") as stream:
                        stream.write('\nvm_gate_slot() { [ "$1" != yield ] || echo SLOT_YIELDED; }\n')
                    waiter = self.start(root, env, ["bash", f"scripts/{target}.sh"])
                    self.assertEqual(self.event(waiter), "SLOT_YIELDED",
                                     "load wait started while still holding build capacity")
                    self.assertEqual(self.event(waiter), "VM_LOAD_WAITING")
                    self.release(waiter)
                    self.assertEqual(waiter.wait(timeout=5), 75)
                    self.assertFalse((root / "locks/commandem-vm-gate-fixture.lock").exists())

    def test_cancel_during_resume_releases_owned_gate(self):
        for target in TARGETS:
            with self.subTest(target=target):
                with tempfile.TemporaryDirectory(prefix="vm-gate-cancel-") as directory:
                    root = Path(directory)
                    env = self.fixture(root)
                    # Model a slot runner withholding its resume acknowledgment.
                    # The real guard has acquired the VM lock when this barrier fires.
                    guard = root / "scripts/vm-gate-guard.sh"
                    with guard.open("a") as stream:
                        stream.write('\nvm_gate_slot() { if [ "$1" = resume ]; then echo VM_RESUMING; read -r release; fi; }\n')
                    waiter = self.start(root, env, ["bash", f"scripts/{target}.sh"])
                    self.assertEqual(self.event(waiter), "VM_RESUMING")
                    lock = root / "locks/commandem-vm-gate-fixture.lock"
                    self.assertEqual((lock / "pid").read_text().strip(), str(waiter.pid))
                    waiter.send_signal(signal.SIGTERM)
                    self.assertNotEqual(waiter.wait(timeout=5), 0)
                    self.assertFalse(lock.exists(), "canceled resume retained its VM gate")


if __name__ == "__main__":
    unittest.main()
