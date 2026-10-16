"""Standalone controls: python3 -m unittest scripts.test_check_contract_clients.

These tests use real temporary Git indexes and an injected local generator
boundary. Real pinned-generator/schema-mutation qualification is separate.
"""

import io
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest

if __package__:
    from . import check_contract_clients as checker
else:
    import check_contract_clients as checker


class ContractClientCheckTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="contract-client-test-")
        self.addCleanup(self.directory.cleanup)
        self.base = Path(self.directory.name)
        self.repo = self.base / "repository with spaces"
        self.repo.mkdir()
        self.git("init", "--quiet")
        self.baselines = {
            "contract/gen/typescript/status.ts": b"// canonical header\nexport interface Status { ts: string; }\n",
            "contract/gen/kotlin/status.kt": b"package app.commandem.android.contract.status\ndata class Status(val ts: String?)\n",
        }
        for name, data in self.baselines.items():
            self.write(self.repo / name, data)
        self.write(self.repo / "contract/schema/status.v1.json", b'{"type":"object"}\n')
        self.write(self.repo / ".gitignore", b"contract/gen/\n")
        self.git("add", "--", ".gitignore", "contract/schema/status.v1.json")
        self.git("add", "--force", "--", *self.baselines)
        self.calls = []
        self.environment_evidence = None
        self.caller = {
            "PATH": os.environ.get("PATH", os.defpath), "HOME": str(self.base / "owner home"),
            "NPM_CONFIG_CACHE": str(self.base / "caller cache"),
            "GOROOT": "/synthetic/sdk", "GOMODCACHE": "/synthetic/module-cache", "GOCACHE": "/synthetic/build-cache",
            "NPM_TOKEN": "PRIVATE_TEST_VALUE", "NODE_OPTIONS": "PRIVATE_TEST_VALUE",
            "npm_config_registry": "PRIVATE_TEST_VALUE", "MAKEFLAGS": "PRIVATE_TEST_VALUE",
            "GOPROXY": "PRIVATE_TEST_VALUE", "GOTOOLCHAIN": "PRIVATE_TEST_VALUE",
        }

    @staticmethod
    def write(path, data):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)

    def git(self, *args):
        result = subprocess.run(["git", *args], cwd=self.repo, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, timeout=10, check=False)
        self.assertEqual(result.returncode, 0, "temporary index setup failed")
        return result

    def runner(self, argv, *, cwd, env, timeout):
        self.calls.append((list(argv), cwd, dict(env), timeout))
        if argv[0] == "git":
            return checker.run_process(argv, cwd=cwd, env=env, timeout=timeout)
        self.assertEqual(argv[0], "make")
        output = Path(next(arg.split("=", 1)[1] for arg in argv if arg.startswith("CONTRACT_GEN_DIR=")))
        configs = [Path(env[name]) for name in ("npm_config_userconfig", "npm_config_globalconfig")]
        self.environment_evidence = {
            "configs_distinct": configs[0] != configs[1],
            "configs_empty_private": all(path.read_bytes() == b"" and stat.S_IMODE(path.stat().st_mode) == 0o600 for path in configs),
            "home_private": stat.S_IMODE(Path(env["HOME"]).stat().st_mode) == 0o700,
            "output_private": stat.S_IMODE(output.stat().st_mode) == 0o700,
        }
        for name, data in self.baselines.items():
            relative = Path(name).relative_to("contract/gen")
            self.write(output / relative, data)
        # A real generator can produce more payloads than this indexed subset.
        self.write(output / "typescript/ignored_extra.ts", b"extra output\n")
        return subprocess.CompletedProcess(argv, 0, b"generated", b"")

    def run_check(self, runner=None):
        return checker.run_check(self.repo, runner=runner or self.runner, environ=self.caller)

    def test_healthy_indexed_subset_ignores_untracked_baselines_and_extra_output(self):
        self.write(self.repo / "contract/gen/typescript/ignored_extra.ts", b"different ignored local content\n")
        self.write(self.repo / "contract/gen/DesignTokens.kt", b"different generator\n")
        result = self.run_check()
        self.assertEqual(result.checked, 2)
        self.assertEqual(result.failures, ())
        self.assertEqual([call[0][0] for call in self.calls], ["git", "make"])
        self.assertTrue(all(self.environment_evidence.values()))

    def test_changed_field_whitespace_header_and_final_newline_each_fail_exact_comparison(self):
        path = self.repo / "contract/gen/typescript/status.ts"
        original = self.baselines["contract/gen/typescript/status.ts"]
        changes = [original.replace(b"ts: string", b"ts: number"), original.replace(b" {", b"  {"),
                   original.replace(b"canonical header", b"changed header"), original.rstrip(b"\n")]
        for changed in changes:
            with self.subTest(changed=changes.index(changed)):
                path.write_bytes(changed)
                result = self.run_check()
                self.assertEqual(len(result.failures), 1)
                self.assertEqual(result.failures[0].path, "contract/gen/typescript/status.ts")
                self.assertIn("exact bytes differ", result.failures[0].reason)
                self.assertEqual(path.read_bytes(), changed, "The checker must never repair its baseline.")
        path.write_bytes(original)

    def test_missing_indexed_baseline_fails_before_generator(self):
        (self.repo / "contract/gen/kotlin/status.kt").unlink()
        result = self.run_check()
        self.assertEqual(len(result.failures), 1)
        self.assertIn("indexed baseline", result.failures[0].reason)
        self.assertEqual([call[0][0] for call in self.calls], ["git"])

    def test_missing_schema_fails_before_generator(self):
        (self.repo / "contract/schema/status.v1.json").unlink()
        result = self.run_check()
        self.assertTrue(result.failures)
        self.assertTrue(all("matching schema" in failure.reason for failure in result.failures))
        self.assertEqual([call[0][0] for call in self.calls], ["git"])

    def test_missing_generated_file_cannot_pass(self):
        def missing_output(argv, **kwargs):
            result = self.runner(argv, **kwargs)
            if argv[0] == "make":
                output = Path(next(arg.split("=", 1)[1] for arg in argv if arg.startswith("CONTRACT_GEN_DIR=")))
                (output / "kotlin/status.kt").unlink()
            return result
        result = self.run_check(missing_output)
        self.assertEqual(len(result.failures), 1)
        self.assertEqual(result.failures[0].path, "contract/gen/kotlin/status.kt")
        self.assertIn("regenerated output", result.failures[0].reason)

    def test_empty_index_inventory_is_incomplete_instead_of_pass(self):
        self.git("rm", "--cached", "--quiet", "--", *self.baselines)
        with self.assertRaisesRegex(checker.CheckError, "cannot pass empty"):
            self.run_check()
        self.assertEqual([call[0][0] for call in self.calls], ["git"])

    def test_generator_nonzero_cannot_accept_even_complete_matching_output_or_echo_diagnostics(self):
        def failed_generator(argv, **kwargs):
            result = self.runner(argv, **kwargs)
            if argv[0] == "make":
                return subprocess.CompletedProcess(argv, 7, b"PRIVATE_TEST_VALUE", b"PRIVATE_TEST_VALUE")
            return result
        output, error = io.StringIO(), io.StringIO()
        status = checker.main(["--repo-root", str(self.repo)], runner=failed_generator,
                              environ=self.caller, stdout=output, stderr=error)
        self.assertEqual(status, 2)
        self.assertIn("exit 7", error.getvalue())
        self.assertIn("no comparison was accepted", error.getvalue())
        self.assertNotIn("PRIVATE_TEST_VALUE", output.getvalue() + error.getvalue())
        self.assertNotIn("PASS", output.getvalue())

    def test_generator_timeout_is_visible_incomplete_result(self):
        def timed_out(argv, **kwargs):
            if argv[0] == "make":
                raise subprocess.TimeoutExpired(argv, kwargs["timeout"], output=b"PRIVATE_TEST_VALUE")
            return self.runner(argv, **kwargs)
        output, error = io.StringIO(), io.StringIO()
        status = checker.main(["--repo-root", str(self.repo), "--timeout", "0.25"], runner=timed_out,
                              environ=self.caller, stdout=output, stderr=error)
        self.assertEqual(status, 2)
        self.assertIn("timed out after 0.25s", error.getvalue())
        self.assertNotIn("PRIVATE_TEST_VALUE", error.getvalue())

    def test_generation_is_serialized_offline_and_does_not_forward_secret_configuration(self):
        self.run_check()
        argv, cwd, env, timeout = self.calls[-1]
        self.assertEqual(cwd, self.repo.resolve())
        self.assertEqual(timeout, 180.0)
        self.assertIn("--jobs=1", argv)
        self.assertEqual([arg for arg in argv if arg.startswith("generate-")],
                         ["generate-contract-ts", "generate-contract-kotlin"])
        self.assertNotIn("generate-clients", argv)
        self.assertTrue(any(arg.startswith("GOBINDIR=") for arg in argv))
        self.assertNotEqual(env["HOME"], self.caller["HOME"])
        self.assertEqual(env["npm_config_cache"], self.caller["NPM_CONFIG_CACHE"])
        self.assertEqual(env["npm_config_offline"], "true")
        self.assertEqual(env["GOTOOLCHAIN"], "local")
        self.assertEqual(env["GOPROXY"], "off")
        self.assertEqual(env["GOSUMDB"], "off")
        self.assertEqual(env["GOENV"], "off")
        self.assertEqual(env["GOROOT"], self.caller["GOROOT"])
        self.assertNotIn("PRIVATE_TEST_VALUE", env.values())
        for name in ("NPM_TOKEN", "NODE_OPTIONS", "npm_config_registry", "MAKEFLAGS"):
            self.assertNotIn(name, env)
        output = next(arg.split("=", 1)[1] for arg in argv if arg.startswith("CONTRACT_GEN_DIR="))
        self.assertTrue(output.isascii())
        self.assertNotIn(" ", output)
        self.assertFalse(Path(output).exists(), "The private output is removed after child completion.")

    def test_invalid_timeout_refuses_before_any_child(self):
        for timeout in (0, -1, float("nan"), float("inf")):
            with self.subTest(timeout=timeout), self.assertRaises(checker.CheckError):
                checker.run_check(self.repo, runner=self.runner, environ=self.caller, timeout=timeout)
        self.assertEqual(self.calls, [])

    def test_cli_exit_one_for_drift_and_zero_for_healthy_bytes(self):
        output, error = io.StringIO(), io.StringIO()
        self.assertEqual(checker.main(["--repo-root", str(self.repo)], runner=self.runner,
                                     environ=self.caller, stdout=output, stderr=error), 0)
        self.assertIn("PASS: 2 indexed", output.getvalue())
        (self.repo / "contract/gen/typescript/status.ts").write_bytes(b"different\n")
        output, error = io.StringIO(), io.StringIO()
        self.assertEqual(checker.main(["--repo-root", str(self.repo)], runner=self.runner,
                                     environ=self.caller, stdout=output, stderr=error), 1)
        self.assertIn("FAIL: contract/gen/typescript/status.ts", error.getvalue())
        self.assertEqual(output.getvalue(), "")


if __name__ == "__main__":
    unittest.main()
