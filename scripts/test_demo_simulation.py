"""Owned harmless process controls. Never locates or launches an installed provider."""
import hashlib
import importlib.util
import os
from pathlib import Path
import selectors
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("demo_simulation", Path(__file__).with_name("demo_simulation.py"))
sim = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sim)


class AdmissionTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="harbor-sim-admission-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        os.chmod(self.root, 0o700)
        for directory in ("application", "simulators", "home"):
            (self.root / directory).mkdir(mode=0o700)
        self.stub = ('#!' + sys.executable + '\nimport os,sys\n'
                     'print("OWNED_SIMULATOR_READY", os.getpid(), flush=True)\n'
                     'sys.stdin.buffer.read(1)\n').encode()
        self.binding = {"schema_version": 1, "app": self.write("application/probe-app",
            ('#!' + sys.executable + '\nimport os\nfrom pathlib import Path\n'
             'root=Path(__file__).resolve().parents[1]\n'
             'p=os.environ.get("COMMANDEM_CLAUDE_BIN", "")\n'
             'if not p or not Path(p).is_file(): p=str(root/"simulators/claude")\n'
             'os.execve(p,[p],dict(os.environ))\n').encode()), "simulators": {}}
        self.overrides = {}
        for name in sim.PROVIDERS:
            self.binding["simulators"][name] = self.write("simulators/" + name, self.stub)
            self.overrides["COMMANDEM_" + name.upper() + "_BIN"] = str(self.root / "simulators" / name)
        self.write("simulators/wrong", self.stub + b"# unexpected executable\n")

    def write(self, name, data):
        path = self.root / name
        path.write_bytes(data)
        path.chmod(0o700)
        return {"path": name, "sha256": hashlib.sha256(data).hexdigest()}

    def census(self):
        rows = subprocess.check_output(["/bin/ps", "-axo", "pid,ppid,command"], text=True, timeout=5)
        return [row for row in rows.splitlines() if str(self.root / "simulators") + "/" in row]

    def ready(self, process):
        with selectors.DefaultSelector() as watch:
            watch.register(process.stdout, selectors.EVENT_READ)
            self.assertTrue(watch.select(3), "owned simulator did not reach ready")
            self.assertTrue(process.stdout.readline().startswith(b"OWNED_SIMULATOR_READY"))

    def close(self, process):
        if process.poll() is None:
            process.terminate()
        try:
            process.communicate(timeout=3)
        except subprocess.TimeoutExpired:
            process.kill()
            process.communicate(timeout=3)

    def refuse(self):
        self.assertEqual(self.census(), [])
        process = None
        rejected = False
        with mock.patch.object(sim.subprocess, "Popen", wraps=subprocess.Popen) as spawn:
            try:
                process = sim.start(self.root, self.binding, self.overrides)
            except (ValueError, OSError):
                rejected = True
            try:
                if process is not None:
                    self.ready(process)
                rows = self.census()
                print("ADMISSION_CENSUS rejected=%s provider_processes=%d" % (rejected, len(rows)), flush=True)
                self.assertTrue(rejected, "MISSING prelaunch refusal; actual owned-provider census=" + str(len(rows)))
                launches = [call for call in spawn.call_args_list if call.args[0][0] != "/bin/ps"]
                self.assertEqual(len(launches), 0, "refusal must precede even app launch")
                self.assertEqual(rows, [])
            finally:
                if process is not None:
                    self.close(process)
        self.assertEqual(self.census(), [])

    def test_missing_override_refuses_before_any_process(self):
        self.overrides["COMMANDEM_CLAUDE_BIN"] = str(self.root / "simulators/missing")
        self.refuse()

    def test_different_binary_refuses_before_any_process(self):
        self.overrides["COMMANDEM_CLAUDE_BIN"] = str(self.root / "simulators/wrong")
        self.refuse()

    def test_missing_or_wrong_override_for_each_provider_refuses(self):
        for provider in sim.PROVIDERS:
            key = "COMMANDEM_" + provider.upper() + "_BIN"
            original = self.overrides[key]
            for name in ("missing", "wrong"):
                with self.subTest(provider=provider, treatment=name):
                    self.overrides[key] = str(self.root / "simulators" / name)
                    self.refuse()
            self.overrides[key] = original

    def test_changed_executable_and_nonexecutable_refuse(self):
        path = self.root / "simulators/gemini"
        path.write_bytes(self.stub + b"# changed after binding\n")
        self.refuse()
        path.write_bytes(self.stub)
        path.chmod(0o600)
        self.refuse()

    def test_symlinked_executable_refuses(self):
        path = self.root / "simulators/codex"
        path.unlink()
        path.symlink_to(self.root / "simulators/claude")
        self.refuse()

    def test_missing_and_foreign_environment_keys_refuse(self):
        self.overrides.pop("COMMANDEM_GEMINI_BIN")
        self.refuse()
        self.overrides["COMMANDEM_GEMINI_BIN"] = str(self.root / "simulators/gemini")
        self.overrides["PYTHONPATH"] = "/untrusted-fixture-value"
        self.refuse()

    def test_exact_binding_reaches_owned_simulator(self):
        process = sim.start(self.root, self.binding, self.overrides)
        try:
            self.ready(process)
            self.assertEqual(len(self.census()), 1, "healthy control must really start its owned simulator")
        finally:
            self.close(process)
        self.assertEqual(self.census(), [])


if __name__ == "__main__":
    unittest.main()
