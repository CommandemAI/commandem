"""Hermetic CLI-producer checks; no real Go compiler or installed artifacts."""
import importlib.util
from pathlib import Path
import unittest
import json
import os
import fcntl
import hashlib
import subprocess
import re
import stat
import shutil
import tempfile
from types import SimpleNamespace
import cli_receipt_test_fixture

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("app_fixture", ROOT / "scripts/test_verify_app_producer.py")
app_fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(app_fixture)


class CLIReceiptTests(unittest.TestCase):
    setUp = app_fixture.VerifyAppProducerTests.setUp
    git = app_fixture.VerifyAppProducerTests.git
    app = app_fixture.VerifyAppProducerTests.app
    make = app_fixture.VerifyAppProducerTests.make
    assertRefused = app_fixture.VerifyAppProducerTests.assertRefused

    def test_toolchain_instrument_discriminates_auto_local_and_unavailable(self):
        selected, launcher = cli_receipt_test_fixture.prepare_toolchain_selection(self)
        def inspect():
            return subprocess.run([str(launcher / "bin/go"), "env", "-json"], cwd=self.repo,
                                  env=self.env, capture_output=True, text=True, timeout=10)
        auto = inspect()
        self.assertEqual(auto.returncode, 0, auto.stderr)
        self.assertEqual(json.loads(auto.stdout)["GOVERSION"], "go1.27.2")
        self.assertEqual(json.loads(auto.stdout)["GOROOT"], str(selected))
        self.env["GOTOOLCHAIN"] = "local"
        local = inspect()
        self.assertEqual(local.returncode, 0, local.stderr)
        self.assertEqual(json.loads(local.stdout)["GOVERSION"], "go1.27.1")
        self.assertEqual(json.loads(local.stdout)["GOROOT"], str(launcher))
        self.env.pop("GOTOOLCHAIN")
        self.change_config(preferred_unavailable=True)
        self.assertEqual(inspect().returncode, 43)
        self.assertTrue(all(row["preferred_delivered"] for row in cli_receipt_test_fixture.selection_calls(self)))

    def test_default_install_pins_module_selected_compiler(self):
        selected, _ = cli_receipt_test_fixture.prepare_toolchain_selection(self)
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        inputs = json.loads(self.receipt().read_text())["slices"]["arm64"]["inputs"]
        self.assertEqual(inputs["go_version"], "go1.27.2")
        self.assertEqual(inputs["go"], str(selected / "bin/go"))
        self.assertEqual(inputs["build_env"]["GOROOT"], str(selected))
        self.assertEqual(inputs["build_env"]["GOTOOLCHAIN"], "local")
        calls = cli_receipt_test_fixture.selection_calls(self)
        self.assertTrue(any(row["role"] == "launcher" and row["GOTOOLCHAIN"] is None
                            and row["reported_version"] == "go1.27.2" for row in calls))
        handoff = next(index for index, row in enumerate(calls)
                       if row["argv"] == ["env", "GOROOT"] and row["GOTOOLCHAIN"] is None)
        helper_calls = calls[handoff + 1:]
        self.assertTrue(helper_calls)
        self.assertTrue(all(row["role"] == "selected" and row["GOTOOLCHAIN"] == "local"
                            for row in helper_calls), "all helper queries must use the pinned local compiler")
        builds = [row for row in calls if row["argv"][0] == "build"]
        self.assertEqual(len(builds), 1)
        self.assertEqual(builds[0]["role"], "selected")
        self.assertEqual(builds[0]["GOTOOLCHAIN"], "local")

    def test_unavailable_selected_toolchain_refuses_without_replacement(self):
        cli_receipt_test_fixture.prepare_toolchain_selection(self)
        for mode in ("unavailable", "empty-root", "missing-executable"):
            with self.subTest(mode=mode):
                root = "" if mode == "empty-root" else str(self.folder / "missing-toolchain")
                self.change_config(preferred_unavailable=mode == "unavailable",
                                   selection_root_override=None if mode == "unavailable" else root)
                paths = (self.cli, self.receipt(), self.state / "last-installed-go-sha")
                before = [path.read_bytes() for path in paths]
                result = cli_receipt_test_fixture.invoke(self, "install-native")
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual([path.read_bytes() for path in paths], before)
                calls = cli_receipt_test_fixture.selection_calls(self)
                self.assertFalse(any(row["argv"][0] == "build" for row in calls))
                self.assertTrue(all(row["GOPROXY"] == "off" and row["GOSUMDB"] == "off" for row in calls))

    def test_recorded_selected_root_verifies_with_older_default_launcher(self):
        selected, launcher = cli_receipt_test_fixture.prepare_toolchain_selection(self)
        self.env.update(GOTOOLCHAIN="local", GOROOT=str(selected))
        (self.bin / "go").unlink()
        (self.bin / "go").symlink_to(selected / "bin/go")
        installed = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(installed.returncode, 0, installed.stdout + installed.stderr)
        inputs = json.loads(self.receipt().read_text())["slices"]["arm64"]["inputs"]
        self.assertEqual(inputs["go_version"], "go1.27.2")
        self.assertEqual(inputs["build_env"]["GOROOT"], str(selected))
        paths = (self.cli, self.receipt(), self.state / "last-installed-go-sha")
        before = [path.read_bytes() for path in paths]
        (self.bin / "go").unlink()
        (self.bin / "go").symlink_to(launcher / "bin/go")
        self.env.pop("GOTOOLCHAIN")
        self.env.pop("GOROOT")
        offset = len(cli_receipt_test_fixture.selection_calls(self))
        verified = self.make()
        self.assertEqual(verified.returncode, 0, verified.stdout + verified.stderr)
        self.assertEqual([path.read_bytes() for path in paths], before)
        after = cli_receipt_test_fixture.selection_calls(self)[offset:]
        self.assertTrue(any(row["role"] == "selected" for row in after))
        self.assertFalse(any(row["argv"][0] == "build" for row in after))
        self.assertTrue(all(row["reported_root"] == str(selected) for row in after))

    def test_older_producer_with_non_go_advance_is_compatible(self):
        (self.repo / "unrelated.md").write_text("synthetic unrelated documentation\n")
        self.git("add", "unrelated.md")
        self.git("commit", "-qm", "unrelated")
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_missing_cli_receipt_refuses(self):
        (self.state / "last-installed-go-receipt.json").unlink()
        self.assertRefused(self.make(), "CLI producer receipt")

    def test_current_producer_is_healthy(self):
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_changed_binary_refuses(self):
        self.cli.write_text("#!/bin/sh\necho 'commandem incorrect'\n")
        self.assertRefused(self.make(), "installed CLI does not match")

    def change_config(self, **updates):
        data = json.loads(self.fixture_config.read_text())
        data.update(updates)
        self.fixture_config.write_text(json.dumps(data))

    def receipt(self):
        return self.state / "last-installed-go-receipt.json"

    def refuse_install(self, message):
        before = self.cli.read_bytes()
        receipt = self.receipt().read_bytes()
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertRefused(result, message)
        self.assertEqual(self.cli.read_bytes(), before)
        self.assertEqual(self.receipt().read_bytes(), receipt)

    def test_universal_installs_and_verifies_each_slice(self):
        result = cli_receipt_test_fixture.invoke(self, "universal")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(set(json.loads(self.receipt().read_text())["slices"]), {"arm64", "amd64"})
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_modified_selected_source_refuses_before_install(self):
        (self.repo / "cmd/commandem/main.go").write_text("package main\n// modified\n")
        self.refuse_install("modified selected compiler input")

    def test_untracked_selected_source_refuses(self):
        (self.repo / "cmd/commandem/new.go").write_text("package main\n")
        self.refuse_install("untracked/redirected compiler input")

    def test_committed_selected_source_change_invalidates_receipt(self):
        (self.repo / "cmd/commandem/main.go").write_text("package main\n// new source\n")
        self.git("add", "cmd/commandem/main.go")
        self.git("commit", "-qm", "selected source change")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_committed_embed_change_invalidates_receipt(self):
        (self.repo / "cmd/commandem/assets/data.txt").write_text("different embed\n")
        self.git("add", "cmd/commandem/assets/data.txt")
        self.git("commit", "-qm", "embed change")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_new_embed_invalidates_receipt(self):
        (self.repo / "cmd/commandem/assets/new.txt").write_text("new embed\n")
        self.git("add", "cmd/commandem/assets/new.txt")
        self.git("commit", "-qm", "new embed")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_dependency_source_change_invalidates_receipt(self):
        data = json.loads(self.fixture_config.read_text())
        (Path(data["modules"]) / "dependency.go").write_text("package dependency\n// changed\n")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_toolchain_fingerprint_change_invalidates_receipt(self):
        data = json.loads(self.fixture_config.read_text())
        (Path(data["toolchain"]) / "pkg/tool/darwin_arm64/compile").write_text("changed compiler\n")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_selected_symlink_refuses(self):
        original = self.repo / "cmd/commandem/main.go"
        target = self.folder / "redirected.go"
        target.write_bytes(original.read_bytes()); original.unlink(); original.symlink_to(target)
        self.refuse_install("Too many levels")

    def test_marker_only_refuses(self):
        self.receipt().unlink()
        self.assertRefused(self.make(), "CLI producer receipt")

    def test_marker_receipt_mismatch_refuses(self):
        (self.state / "last-installed-go-sha").write_text("0" * 40 + "\n")
        self.assertRefused(self.make(), "marker/receipt mismatch")

    def test_redirected_receipt_refuses(self):
        target = self.folder / "receipt.json"
        self.receipt().rename(target); self.receipt().symlink_to(target)
        self.assertRefused(self.make(), "Too many levels")

    def test_open_receipt_permissions_refuse(self):
        self.receipt().chmod(0o644)
        self.assertRefused(self.make(), "mode 0600")

    def test_in_progress_install_refuses_reader(self):
        with (self.state / "cli-install.lock").open("rb") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self.assertRefused(self.make(), "in progress")

    def test_failed_build_preserves_previous_binary_and_receipt(self):
        self.change_config(build_failure=True)
        self.refuse_install("command failed")

    def test_input_drift_during_build_preserves_previous_install(self):
        self.change_config(drift_selected=True)
        self.refuse_install("modified selected compiler input")

    def publication_state(self):
        return {str(path): {"sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
                            "mode": stat.S_IMODE(path.stat().st_mode)}
                for path in (self.cli, self.receipt(), self.state / "last-installed-go-sha")}

    def record_diagnostic_probe(self, result, facts):
        evidence = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
        if evidence:
            directory = Path(evidence) / ("diagnostic-" + self._testMethodName)
            directory.mkdir(mode=0o700)
            value = {"fixture_only": True, "real_build_install_or_provider": False,
                     "make_argv": result.args, "make_exit": result.returncode,
                     "named_artifacts": re.findall(r"(?m)^verify-install: refusal diagnostics: (.+/diagnostic\.json)$",
                                                   result.stderr), **facts}
            path = directory / "PROBE.json"
            path.write_text(json.dumps(value, sort_keys=True) + "\n")
            path.chmod(0o600)

    def diagnostic_bundle(self, result, action="install-native"):
        matches = re.findall(r"(?m)^verify-install: refusal diagnostics: (.+/diagnostic\.json)$", result.stderr)
        self.assertEqual(len(matches), 1, "Refusal must name one durable diagnostic bundle")
        path = Path(matches[0])
        self.assertTrue(path.is_absolute())
        self.assertFalse(path.is_symlink())
        self.assertFalse(path.parent.is_symlink())
        self.assertEqual(path.parent.parent.resolve(), Path("/var/tmp").resolve())
        self.assertTrue(path.parent.name.startswith("commandem-cli-refusal-"))
        self.assertEqual(path.stat().st_uid, os.getuid())
        self.assertEqual(path.parent.stat().st_uid, os.getuid())
        self.assertEqual(stat.S_IMODE(path.parent.stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
        self.addCleanup(shutil.rmtree, path.parent)
        raw = path.read_bytes()
        evidence = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
        if evidence:
            saved = Path(evidence) / ("diagnostic-" + self._testMethodName) / "diagnostic.json"
            saved.write_bytes(raw)
            saved.chmod(0o600)
        value = json.loads(raw)
        self.assertEqual(set(value), {"diagnostic_schema", "action", "stage", "architecture",
                                      "refusal", "before", "after", "differences",
                                      "manifest_kind", "replayable", "redactions"})
        self.assertEqual(value["manifest_kind"], "selected-input-fingerprints")
        self.assertIs(value["replayable"], False)
        self.assertEqual(value["redactions"], ["manifest.build_env values replaced by SHA256/size"])
        self.assertEqual(value["diagnostic_schema"], 1)
        self.assertEqual(value["action"], action)
        self.assertTrue(value["stage"])
        self.assertEqual(set(value["refusal"]), {"type", "reason"})
        self.assertTrue(value["refusal"]["type"])
        self.assertTrue(value["refusal"]["reason"])
        for envelope in (value["before"], value["after"]):
            self.assertEqual(set(envelope), {"status", "reason", "manifest"})
            self.assertIn(envelope["status"], ("complete", "partial", "unavailable"))
            self.assertIsInstance(envelope["reason"], str)
        self.assertIsInstance(value["differences"], list)
        self.assertTrue(value["differences"], "A refusal cannot emit an empty or missing named diff")
        for difference in value["differences"]:
            self.assertEqual(set(difference), {"field", "before", "after"})
            self.assertTrue(difference["field"].startswith("/"))
            for side in (difference["before"], difference["after"]):
                self.assertIsInstance(side["present"], bool)
                if side["present"]:
                    self.assertRegex(side["sha256"], r"^[0-9a-f]{64}$")
        return value, raw

    def test_external_input_drift_persists_complete_named_diagnostic(self):
        dependency = Path(json.loads(self.fixture_config.read_text())["modules"]) / "dependency.go"
        before_hash = hashlib.sha256(dependency.read_bytes()).hexdigest()
        publication = self.publication_state()
        calls_before = len((self.folder / "fake-calls.jsonl").read_text().splitlines())
        self.env["CLI_DIAGNOSTIC_PRIVATE_CANARY"] = "synthetic-secret-never-retain-in-diagnostics"
        self.change_config(drift_external_selected=True)
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        after_hash = hashlib.sha256(dependency.read_bytes()).hexdigest()
        calls = [json.loads(line) for line in (self.folder / "fake-calls.jsonl").read_text().splitlines()][calls_before:]
        builds = [row for row in calls if row["tool"] == "fake-go" and row["argv"][0] == "build"]
        self.record_diagnostic_probe(result, {"before_external_sha256": before_hash,
            "after_external_sha256": after_hash, "fake_builds": len(builds),
            "publication_before": publication, "publication_after": self.publication_state(),
            "builder_temporary_paths_remaining": [str(p) for p in self.bin.glob(".commandem-install-*")]})
        self.assertRefused(result, "selected CLI inputs/configuration changed during build")
        self.assertEqual(len(builds), 1)
        self.assertNotEqual(before_hash, after_hash, "The fake build must deliver the selected external mutation")
        self.assertEqual(self.publication_state(), publication)
        self.assertEqual(list(self.bin.glob(".commandem-install-*")), [], "Diagnostic must survive builder cleanup")
        value, raw = self.diagnostic_bundle(result)
        self.assertEqual(value["architecture"], "arm64")
        for side, expected in (("before", before_hash), ("after", after_hash)):
            envelope = value[side]
            self.assertEqual(envelope["status"], "complete")
            self.assertEqual(envelope["manifest"]["files"][str(dependency)]["sha256"], expected)
        changes = [d for d in value["differences"] if "dependency.go" in d["field"] and d["field"].endswith("/sha256")]
        self.assertTrue(changes, "The diff must identify the changed selected path and hash field")
        self.assertTrue(any(d["before"].get("file_sha256") == before_hash
                            and d["after"].get("file_sha256") == after_hash for d in changes))
        self.assertNotIn(self.env["CLI_DIAGNOSTIC_PRIVATE_CANARY"].encode(), raw)
        self.assertNotIn(b"synthetic external selected input changed during fake build", raw)
        self.assertTrue(all(isinstance(v, dict) and "sha256" in v
                            for v in value["before"]["manifest"]["build_env"].values()))

    def test_malformed_receipt_reference_is_not_a_complete_diagnostic(self):
        receipt = json.loads(self.receipt().read_text())
        self.assertIsInstance(receipt["slices"]["arm64"]["inputs"]["go_version"], str)
        receipt["slices"]["arm64"]["inputs"]["go_version"] = None
        self.receipt().write_text(json.dumps(receipt, sort_keys=True) + "\n")
        before = self.publication_state()
        result = self.make()
        after = self.publication_state()
        self.record_diagnostic_probe(result, {"publication_before": before,
                                              "publication_after": after,
                                              "malformed_field": "/slices/arm64/inputs/go_version",
                                              "malformed_value": None})
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("CLI compiler-selected inputs/configuration differ from producer", result.stderr)
        self.assertEqual(after, before)
        value, _ = self.diagnostic_bundle(result, action="verify")
        self.assertIn(value["before"]["status"], ("partial", "unavailable"),
                      "Malformed receipt reference must never be labeled complete")

    def test_tracked_input_failure_persists_truthful_partial_diagnostic(self):
        publication = self.publication_state()
        self.change_config(drift_selected=True)
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.record_diagnostic_probe(result, {"publication_before": publication,
                                             "publication_after": self.publication_state()})
        self.assertRefused(result, "modified selected compiler input")
        self.assertEqual(self.publication_state(), publication)
        value, _ = self.diagnostic_bundle(result)
        self.assertEqual(value["before"]["status"], "complete")
        self.assertIn(value["after"]["status"], ("partial", "unavailable"))
        self.assertTrue(value["after"]["reason"])
        if value["after"]["status"] == "unavailable":
            self.assertIsNone(value["after"]["manifest"])
        else:
            self.assertIsInstance(value["after"]["manifest"], dict)
            self.assertIn("$REPO/cmd/commandem/main.go", value["after"]["manifest"]["files"])

    def test_unsafe_state_path_never_receives_diagnostic_writes(self):
        publication = self.publication_state()
        saved = self.state.with_name("commandem-hook.saved")
        target = self.folder / "unsafe-state-target"
        target.mkdir(mode=0o700)
        sentinel = target / "synthetic-sentinel"
        sentinel.write_bytes(b"must remain untouched\n")
        original = sentinel.read_bytes()
        self.state.rename(saved)
        self.state.symlink_to(target, target_is_directory=True)
        try:
            result = cli_receipt_test_fixture.invoke(self, "install-native")
        finally:
            self.state.unlink()
            saved.rename(self.state)
        self.record_diagnostic_probe(result, {"publication_before": publication,
                                             "publication_after": self.publication_state(),
                                             "unsafe_target_names": sorted(p.name for p in target.iterdir())})
        self.assertRefused(result, "CLI producer state is missing, redirected or writable")
        self.assertEqual(self.publication_state(), publication)
        self.assertEqual(list(target.iterdir()), [sentinel])
        self.assertEqual(sentinel.read_bytes(), original)
        value, _ = self.diagnostic_bundle(result)
        self.assertEqual(value["before"]["status"], "unavailable")
        self.assertIsNone(value["before"]["manifest"])
        self.assertEqual(value["after"]["status"], "unavailable")
        self.assertIsNone(value["after"]["manifest"])

    def test_head_drift_during_build_preserves_previous_install(self):
        self.change_config(drift_head=True)
        self.refuse_install("producer changed during build")

    def test_wrong_vcs_metadata_cannot_be_published(self):
        self.change_config(metadata_settings={"vcs.revision": "0" * 40})
        self.refuse_install("producer/flags/VCS metadata mismatch")

    def test_wrong_ldflags_cannot_be_published(self):
        self.change_config(metadata_settings={"-ldflags": "-X main.version=invented"})
        self.refuse_install("producer/flags/VCS metadata mismatch")

    def test_wrong_module_cannot_be_published(self):
        self.change_config(metadata={"Main": {"Path": "wrong.module"}})
        self.refuse_install("module metadata mismatch")

    def test_wrong_dependencies_cannot_be_published(self):
        self.change_config(metadata={"Deps": []})
        self.refuse_install("dependency metadata mismatch")

    def test_non_go_dirty_state_is_disclosed_without_stripping(self):
        (self.repo / "seed").write_text("unrelated dirty tracked guidance\n")
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        receipt = json.loads(self.receipt().read_text())
        self.assertTrue(receipt["producer"]["modified"])
        self.assertTrue(receipt["producer"]["version"].endswith("-dirty"))
        self.assertEqual(self.make().returncode, 0)

    def test_universal_lipo_failure_preserves_previous_install(self):
        self.env["CLI_RECEIPT_FAKE_LIPO_FAIL"] = "1"
        before = self.cli.read_bytes(); receipt = self.receipt().read_bytes()
        result = cli_receipt_test_fixture.invoke(self, "universal")
        self.assertRefused(result, "command failed")
        self.assertEqual(self.cli.read_bytes(), before)
        self.assertEqual(self.receipt().read_bytes(), receipt)

    def test_interrupted_binary_publication_refuses_old_receipt(self):
        # The binary->receipt->marker transaction is not a multi-file atomic
        # syscall. A crash after the first replacement must never be a PASS.
        self.cli.write_bytes(self.cli.read_bytes() + b"new generation")
        self.assertRefused(self.make(), "installed CLI does not match")

    def test_interrupted_marker_publication_refuses_new_receipt(self):
        data = json.loads(self.receipt().read_text())
        data["producer"]["sha"] = "0" * 40
        self.receipt().write_text(json.dumps(data))
        self.assertRefused(self.make(), "marker/receipt mismatch")

    def test_committed_module_change_invalidates_receipt(self):
        with (self.repo / "go.mod").open("a") as stream:
            stream.write("// synthetic module change\n")
        self.git("add", "go.mod"); self.git("commit", "-qm", "module descriptor change")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_removed_embed_invalidates_receipt(self):
        self.git("rm", "cmd/commandem/assets/data.txt"); self.git("commit", "-qm", "remove embed")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_unsupported_flags_refuse_before_replacement(self):
        self.env["GOFLAGS"] = "-overlay=untracked.json"
        self.refuse_install("unsupported GOFLAGS")

    def test_fips_selection_refuses_before_replacement(self):
        self.env["GOFIPS140"] = "latest"
        self.refuse_install("FIPS toolchain/module selection")

    def test_external_cache_program_refuses_before_replacement(self):
        self.env["GOCACHEPROG"] = "untracked-cache-program"
        self.refuse_install("external Go cache programs")

    def test_default_pgo_change_invalidates_receipt(self):
        (self.repo / "cmd/commandem/default.pgo").write_bytes(b"synthetic PGO profile")
        self.git("add", "cmd/commandem/default.pgo"); self.git("commit", "-qm", "add PGO")
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        (self.repo / "cmd/commandem/default.pgo").write_bytes(b"changed profile")
        self.git("add", "cmd/commandem/default.pgo"); self.git("commit", "-qm", "change PGO")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_assembly_header_change_invalidates_receipt(self):
        (self.repo / "cmd/commandem/synthetic.s").write_text('#include "local.h"\n')
        (self.repo / "cmd/commandem/local.h").write_text("// synthetic header\n")
        self.git("add", "cmd/commandem"); self.git("commit", "-qm", "assembly inputs")
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        (self.repo / "cmd/commandem/local.h").write_text("// changed header\n")
        self.git("add", "cmd/commandem/local.h"); self.git("commit", "-qm", "changed header")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_unknown_assembly_include_expression_refuses(self):
        (self.repo / "cmd/commandem/synthetic.s").write_text("#include UNKNOWN_HEADER\n")
        self.git("add", "cmd/commandem"); self.git("commit", "-qm", "unknown assembly include")
        self.refuse_install("unsupported assembly include expression")

    def test_go_asm_header_is_bound_to_selected_sources_and_compiler(self):
        (self.repo / "cmd/commandem/synthetic.s").write_text('#include "go_asm.h"\n')
        self.git("add", "cmd/commandem"); self.git("commit", "-qm", "compiler generated assembly header")
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        receipt = json.loads(self.receipt().read_text())
        package = next(p for p in receipt["slices"]["arm64"]["inputs"]["packages"] if p["name"] == "main")
        self.assertEqual(package["generated_inputs"], ["cmd/compile:-asmhdr:go_asm.h"])
        self.assertEqual(self.make().returncode, 0)

    def test_wrong_compiler_metadata_cannot_be_published(self):
        self.change_config(metadata_settings={"-compiler": "gccgo"})
        self.refuse_install("producer/flags/VCS metadata mismatch")

    def test_unrequested_build_flag_cannot_be_published(self):
        self.change_config(metadata_settings={"-race": "true"})
        self.refuse_install("unrequested compiler flags")

    def test_wrong_toolchain_metadata_cannot_be_published(self):
        self.change_config(metadata={"GoVersion": "go0.0.synthetic"})
        self.refuse_install("toolchain metadata mismatch")

    def test_stripped_dirty_metadata_cannot_be_published(self):
        (self.repo / "seed").write_text("unrelated dirty guidance\n")
        self.change_config(metadata_settings={"vcs.modified": "false"})
        self.refuse_install("producer/flags/VCS metadata mismatch")

    def test_packer_fingerprint_change_invalidates_receipt(self):
        data = json.loads(self.fixture_config.read_text())
        (Path(data["toolchain"]) / "pkg/tool/darwin_arm64/pack").write_text("changed packer\n")
        self.assertRefused(self.make(), "compiler-selected inputs/configuration differ")

    def test_universal_inspection_tool_change_refuses(self):
        result = cli_receipt_test_fixture.invoke(self, "universal")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        with (self.bin / "lipo").open("a") as stream:
            stream.write("# changed inspection tool\n")
        self.assertRefused(self.make(), "inspection tool differs from producer")

    def test_inactive_c_header_is_not_an_assembly_root(self):
        (self.repo / "cmd/commandem/inactive_c.h").write_text("#include <stdlib.h> // size_t\n#include <stdint.h> // uint8_t\n")
        self.git("add", "cmd/commandem/inactive_c.h")
        self.git("commit", "-qm", "inactive C header without selected assembly")
        result = cli_receipt_test_fixture.invoke(self, "install-native")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        receipt = json.loads(self.receipt().read_text())
        self.assertIn("$REPO/cmd/commandem/inactive_c.h", receipt["slices"]["arm64"]["inputs"]["files"])
        result = self.make()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_assembly_reachable_c_include_still_refuses(self):
        (self.repo / "cmd/commandem/inactive_c.h").write_text("#include <stdlib.h> // size_t\n")
        (self.repo / "cmd/commandem/selected.s").write_text('#include "inactive_c.h"\n')
        self.git("add", "cmd/commandem/inactive_c.h", "cmd/commandem/selected.s")
        self.git("commit", "-qm", "assembly reaches unsupported header expression")
        self.refuse_install("unsupported assembly include expression")


class CLIReceiptGoEnvTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="goenv")
        self.addCleanup(self.temporary.cleanup)
        folder = Path(self.temporary.name)
        data = cli_receipt_test_fixture.prepare_go_make_harness(folder)
        self.case = SimpleNamespace(folder=folder, repo=Path(data["root"]),
                                    bin=Path(data["fake_bin"]), env=data["env"],
                                    _testMethodName=self._testMethodName)
        self.assertEqual(data["preparation_builds"], 0)
        self.assertFalse((folder / "fake-calls.jsonl").exists())

    def calls(self):
        path = self.case.folder / "fake-calls.jsonl"
        return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

    def record(self, facts):
        root = os.environ.get("COMMANDEM_VERIFY_TEST_EVIDENCE_DIR")
        if root:
            path = Path(root) / self._testMethodName
            path.mkdir(mode=0o700)
            for name, value in (("FACTS.json", facts), ("CALLS.json", self.calls())):
                target = path / name
                target.write_text(json.dumps(value, indent=2) + "\n")
                target.chmod(0o600)

    def test_truthful_goenv_reports_off_default_empty_and_custom(self):
        default = str(Path(self.case.env["HOME"]) / "Library/Application Support/go/env")
        custom = str(self.case.folder / "custom-go-env")
        observed = []
        for value, expected in (("off", ""), (None, default), ("", default), (custom, custom)):
            with self.subTest(value=value):
                env = dict(self.case.env)
                if value is None:
                    env.pop("GOENV", None)
                else:
                    env["GOENV"] = value
                result = subprocess.run([str(self.case.bin / "go"), "env", "-json"],
                                        cwd=self.case.repo, env=env, capture_output=True,
                                        text=True, timeout=10)
                self.assertEqual(result.returncode, 0, result.stderr)
                actual = json.loads(result.stdout)["GOENV"]
                observed.append({"effective": value, "reported": actual, "expected": expected})
                self.assertEqual(actual, expected)
        self.assertFalse(any(row.get("argv", [None])[0] == "build" for row in self.calls()))
        self.record({"observed": observed, "fake_builds": 0})

    def test_goenv_off_install_preserves_disabled_replay(self):
        self.case.env["GOENV"] = "off"
        result = cli_receipt_test_fixture.invoke(self.case, "install-native")
        calls = self.calls()
        receipt = self.case.repo / ".git/commandem-hook/last-installed-go-receipt.json"
        self.record({"argv": result.args, "literal_exit": result.returncode,
                     "stdout": result.stdout, "stderr": result.stderr,
                     "fake_builds": sum(row.get("argv", [None])[0] == "build" for row in calls),
                     "receipt_exists": receipt.exists(),
                     "installed_fake_cli_exists": (self.case.bin / "commandem").exists()})
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        value = json.loads(receipt.read_text())
        self.assertEqual(value["slices"]["arm64"]["inputs"]["build_env"]["GOENV"], "off")
        env_calls = [row for row in calls if row.get("argv", [None])[0] == "env"]
        self.assertTrue(env_calls)
        self.assertTrue(all(row["effective_GOENV"] == "off" and row["reported_GOENV"] == ""
                            for row in env_calls))
        self.assertEqual(sum(row.get("argv", [None])[0] == "build" for row in calls), 1)


if __name__ == "__main__":
    unittest.main()
