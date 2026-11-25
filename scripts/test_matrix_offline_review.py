"""Private synthetic controls; never invoke commandem or providers."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import sys
import subprocess
import unittest
from unittest import mock

# The reserved project is local configuration; tests pin a neutral fixture.
os.environ["COMMANDEM_MATRIX_RESERVED_PROJECT"] = "Keystone"

SCRIPT = Path(__file__).with_name("matrix-label.py")
spec = importlib.util.spec_from_file_location("offline_matrix_helper", SCRIPT)
helper = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helper)
sys.path.insert(0, str(SCRIPT.parent/"studies"))
import matrix_review_pack as review


def fixture():
    nodes = [{"id": f"synthetic-{i}", "project": f"synthetic-project-{i}",
              "source": ("claude", "codex", "gemini")[i % 3], "model": "fixture",
              "title": f"Synthetic task {i}", "account": "PRIVATE_ACCOUNT_SENTINEL",
              "root": "PRIVATE_PATH_SENTINEL"} for i in range(8)]
    return {"schema": 3, "updated_at": "2026-10-10T00:00:00Z", "projection": {
        "index_updated_at": "2026-10-10T00:00:00Z", "truncated": True,
        "graph": {"nodes": nodes, "edges": [{"parent": f"synthetic-{i}",
            "child": f"synthetic-{i+1}", "kind": "similar", "weight": .5} for i in range(7)]}}}


def prepare_fixture(root, index=None):
    index_path, feedback = root/"index.json", root/"feedback.jsonl"
    index_path.write_text(json.dumps(index or fixture()))
    feedback.write_text("")
    pack = root/"pack"
    pack.mkdir(mode=0o700)
    receipt = review.prepare(index_path, feedback, pack)
    return pack, receipt, index_path, feedback


def helper_flow(pack, output, keys):
    stdout = io.StringIO()
    with mock.patch.object(helper.sys, "argv", [str(SCRIPT), "--offline-pack", str(pack/"review-pack.json"), "--output-root", str(output)]), mock.patch.object(helper.sys, "stdin", io.StringIO(keys)), mock.patch.object(helper.subprocess, "run", side_effect=AssertionError("LIVE_PROCESS_FORBIDDEN")), contextlib.redirect_stdout(stdout):
        helper.main()
    return stdout.getvalue()


class OfflineBoundaryTests(unittest.TestCase):
    def test_explicit_offline_request_never_refreshes_graph(self):
        calls = []
        def sentinel(argv, **kwargs):
            calls.append(argv)
            if argv[1:3] == ["sessions", "--learning-status"]:
                return helper.subprocess.CompletedProcess(argv, 0, json.dumps({"corpus": {"ready": False}}), "")
            raise RuntimeError("SYNTHETIC_LIVE_REFRESH_DELIVERED")
        with tempfile.TemporaryDirectory() as root:
            with mock.patch.object(helper.sys, "argv", [str(SCRIPT), "--offline-pack", str(Path(root)/"missing.json"), "--output-root", root]), mock.patch.object(helper.subprocess, "run", side_effect=sentinel), contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
                try:
                    helper.main()
                except (RuntimeError, SystemExit):
                    pass
        self.assertEqual(calls, [], "offline request reached live graph refresh")

    def test_unknown_argument_refuses_before_any_process(self):
        with mock.patch.object(helper.sys, "argv", [str(SCRIPT), "--typo-offline"]), mock.patch.object(helper.subprocess, "run", side_effect=AssertionError("LIVE_PROCESS_FORBIDDEN")), contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit):
                helper.main()

    def test_real_helper_explicit_labels_skip_and_validator(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            pack, receipt, index, feedback = prepare_fixture(root)
            before = (index.read_bytes(), feedback.read_bytes())
            output = root/"review"
            output.mkdir(mode=0o700)
            stdout = helper_flow(pack, output, "xrus")
            result = json.loads((output/"judgments.json").read_bytes())
            verdict = json.loads((output/"corpus-verdict.json").read_bytes())
            self.assertEqual(result["labels_added"], 2)
            self.assertEqual([r["related"] for r in result["examples"]], [True, False])
            self.assertEqual(result["skipped"], 1)
            self.assertEqual(result["delivered_candidates"], 3)
            self.assertIn("no label inferred", stdout)
            self.assertIn("Synthetic task", stdout)
            self.assertEqual(verdict["decision"], "NO-GO")
            self.assertEqual(verdict["counts"]["unique_valid_judgments"], 2)
            self.assertEqual(result["pack_sha256"], receipt["pack_sha256"])
            self.assertFalse(result["human_authorship_independently_verified"])
            self.assertFalse(result["training_authorized"])
            self.assertEqual(before, (index.read_bytes(), feedback.read_bytes()))
            for f in list(pack.iterdir()) + list(output.iterdir()):
                self.assertEqual(f.stat().st_mode & 0o777, 0o600)
                self.assertNotIn(b"PRIVATE_ACCOUNT_SENTINEL", f.read_bytes())
                self.assertNotIn(b"PRIVATE_PATH_SENTINEL", f.read_bytes())
            public = json.dumps(receipt)
            self.assertNotIn("Synthetic task", public)

    def test_quit_skip_and_interrupt_do_not_infer_labels(self):
        for keys, skip in (("q", 0), ("sss", 3), ("\x03", 0)):
            with self.subTest(keys=keys), tempfile.TemporaryDirectory() as d:
                root = Path(d)
                pack, _, _, _ = prepare_fixture(root)
                output = root/"review"
                output.mkdir(mode=0o700)
                helper_flow(pack, output, keys)
                result = json.loads((output/"judgments.json").read_bytes())
                self.assertEqual(result["labels_added"], 0)
                self.assertEqual(result["skipped"], skip)

    def test_receipt_mismatch_and_reused_output_refuse_without_process(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            pack, _, _, _ = prepare_fixture(root)
            output = root/"review"
            output.mkdir(mode=0o700)
            helper_flow(pack, output, "q")
            with self.assertRaises(SystemExit):
                helper_flow(pack, output, "r")
            raw = pack/"review-pack.json"
            x = json.loads(raw.read_bytes())
            x["candidates"][0]["from_title"] = "changed"
            raw.write_text(json.dumps(x))
            other = root/"other"
            other.mkdir(mode=0o700)
            with self.assertRaises(SystemExit):
                helper_flow(pack, other, "r")
            self.assertFalse((other/"review-journal.jsonl").exists())

    def test_reserved_excluded_before_title_projection(self):
        x = fixture()
        x["projection"]["graph"]["nodes"][0]["project"] = "Keystone-agent"
        x["projection"]["graph"]["nodes"][0]["title"] = "RESERVED_TITLE_SENTINEL"
        with tempfile.TemporaryDirectory() as d:
            pack, _, _, _ = prepare_fixture(Path(d), x)
            self.assertNotIn(b"RESERVED_TITLE_SENTINEL", (pack/"review-pack.json").read_bytes())

    def test_missing_projection_and_bad_provenance_refuse_no_outputs(self):
        for kind in ("missing", "mismatch", "provenance"):
            x = fixture()
            if kind == "missing":
                x.pop("projection")
            elif kind == "mismatch":
                x["projection"]["index_updated_at"] = "stale"
            else:
                x["projection"]["graph"]["nodes"][0]["source"] = "invented"
            with self.subTest(kind=kind), tempfile.TemporaryDirectory() as d:
                with self.assertRaises(ValueError):
                    prepare_fixture(Path(d), x)
                self.assertEqual(list((Path(d)/"pack").iterdir()), [])

    def test_save_failure_not_acknowledged_or_retried(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            pack, _, _, _ = prepare_fixture(root)
            output = root/"review"
            output.mkdir(mode=0o700)
            with mock.patch.object(review.os, "fsync", side_effect=OSError("synthetic interrupted save")):
                with self.assertRaises(SystemExit):
                    helper_flow(pack, output, "r")
            self.assertFalse((output/"judgments.json").exists())
            with self.assertRaises(SystemExit):
                helper_flow(pack, output, "r")

    def test_drift_refused_before_output(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            index, feedback, output = root/"index", root/"feedback", root/"out"
            index.write_text(json.dumps(fixture()))
            feedback.write_text("")
            output.mkdir(mode=0o700)
            real = review.corpus.stable_read
            calls = 0
            def drift(path, *args):
                nonlocal calls
                raw, binding = real(path, *args)
                calls += 1
                if calls == 3:
                    binding["sha256"] = "synthetic-drift"
                return raw, binding
            with mock.patch.object(review.corpus, "stable_read", side_effect=drift), self.assertRaises(ValueError):
                review.prepare(index, feedback, output)
            self.assertEqual(list(output.iterdir()), [])

    def test_actual_cli_pack_review_and_broken_projection(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            index, feedback = root/"index", root/"feedback"
            index.write_text(json.dumps(fixture()))
            feedback.write_text("")
            pack, output, broken = root/"pack", root/"review", root/"broken"
            for folder in (pack, output, broken):
                folder.mkdir(mode=0o700)
            marker = root/"LIVE_PROCESS_FORBIDDEN"
            executable = root/"commandem"
            executable.write_text("#!" + sys.executable + "\nfrom pathlib import Path\nPath(" + repr(str(marker)) + ").write_text('unexpected live CLI')\nraise SystemExit(1)\n")
            executable.chmod(0o700)
            env = dict(os.environ, PATH=str(root)+os.pathsep+os.environ["PATH"])
            prepare = subprocess.run([sys.executable, "-B", str(SCRIPT.parent/"studies/matrix_review_pack.py"), "--cached-index", str(index), "--feedback", str(feedback), "--output-root", str(pack)], capture_output=True, text=True, env=env)
            self.assertEqual(prepare.returncode, 0, prepare.stderr)
            receipt = json.loads(prepare.stdout)
            self.assertEqual(receipt["delivered_candidates"], 3)
            result = subprocess.run([sys.executable, "-B", str(SCRIPT), "--offline-pack", str(pack/"review-pack.json"), "--output-root", str(output)], input="rus", capture_output=True, text=True, env=env)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("Durably recorded explicit decision", result.stdout)
            self.assertEqual(json.loads((output/"judgments.json").read_bytes())["labels_added"], 2)
            self.assertFalse(marker.exists())
            x = fixture()
            x["projection"]["index_updated_at"] = "contradictory"
            index.write_text(json.dumps(x))
            negative = subprocess.run([sys.executable, "-B", str(SCRIPT.parent/"studies/matrix_review_pack.py"), "--cached-index", str(index), "--feedback", str(feedback), "--output-root", str(broken)], capture_output=True, text=True, env=env)
            self.assertEqual(negative.returncode, 2)
            self.assertEqual(json.loads(negative.stdout)["decision"], "HOLD")
            self.assertEqual(list(broken.iterdir()), [])

    def test_known_pairs_excluded_before_bounded_sampling(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            index, feedback, output = root/"index", root/"feedback", root/"out"
            x = fixture()
            index.write_text(json.dumps(x))
            _, first, _ = review.corpus.project_cache(x)
            feedback.write_text("".join(json.dumps(review.label_row(c, "related"))+"\n" for c in first))
            output.mkdir(mode=0o700)
            result = None
            try:
                result = review.prepare(index, feedback, output)
            except ValueError:
                pass
            self.assertIsNotNone(result, "already-judged first3 concealed remaining unjudged pairs")
            self.assertEqual(result["delivered_candidates"], 3)
            pack = json.loads((output/"review-pack.json").read_bytes())
            known = {(c["from"], c["to"]) for c in first}
            self.assertFalse(known & {(c["from"], c["to"]) for c in pack["candidates"]})

    def test_actual_cli_malformed_receipt_uses_fixed_refusal(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            pack, _, _, _ = prepare_fixture(root)
            (pack/"preparation-verdict.json").write_text('[]')
            output = root/"review"
            output.mkdir(mode=0o700)
            result = subprocess.run([sys.executable, "-B", str(SCRIPT), "--offline-pack", str(pack/"review-pack.json"), "--output-root", str(output)], input="r", capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn("Traceback", result.stderr, "malformed private receipt exposed implementation/path traceback")
            self.assertIn("Offline review refused", result.stderr)
            self.assertEqual(list(output.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
