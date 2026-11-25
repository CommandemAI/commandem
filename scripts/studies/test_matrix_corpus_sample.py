"""Synthetic known-green/known-red controls through the real offline CLI."""
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest

# The reserved project is local configuration; tests pin a neutral fixture.
os.environ["COMMANDEM_MATRIX_RESERVED_PROJECT"] = "Keystone"

SCRIPT = Path(__file__).with_name("matrix_corpus_sample.py")
spec = importlib.util.spec_from_file_location("matrix_corpus_sample", SCRIPT)
subject = importlib.util.module_from_spec(spec)
spec.loader.exec_module(subject)


def labels(count=120):
    rows = []
    providers = ["claude", "codex", "gemini"]
    for i in range(count):
        rows.append({"from": f"synthetic-a-{i:03}", "to": f"synthetic-b-{i:03}",
                     "from_project": f"fixture-{i % 8}", "to_project": f"fixture-{i % 8}",
                     "from_provider": providers[i % 3], "to_provider": providers[(i + 1) % 3],
                     "feature_revision": subject.REVISION, "related": i % 2 == 0,
                     "created_at": "2026-09-27T00:00:00Z",
                     "features": {"similarity": 0.5, "shared_file": False,
                                  "shared_mission": False, "same_model": False,
                                  "cross_provider": True, "time_proximity": 0}})
    return rows


def cache(rows):
    nodes = {}
    for row in rows:
        for side in ("from", "to"):
            nodes[row[side]] = {"id": row[side], "project": row[side + "_project"],
                                "source": row[side + "_provider"], "title": "PRIVATE_SENTINEL"}
    edges = [{"parent": row["from"], "child": row["to"], "kind": "similar", "weight": 0.5}
             for row in rows[:3]]
    return {"schema": 3, "updated_at": "2026-09-27T00:00:00Z",
            "projection": {"index_updated_at": "2026-09-27T00:00:00Z", "truncated": False,
                           "graph": {"nodes": list(nodes.values()), "edges": edges}}}


def control_cases():
    healthy = labels()
    repeated = labels(3)
    reverse = copy.deepcopy(repeated)
    for row in reverse:
        for a, b in (("from", "to"), ("from_project", "to_project"), ("from_provider", "to_provider")):
            row[a], row[b] = row[b], row[a]
    keystone = copy.deepcopy(healthy)
    keystone[0]["from_project"] = "Keystone"
    single_class = copy.deepcopy(healthy)
    for row in single_class:
        row["related"] = True
    concentrated = copy.deepcopy(healthy)
    for row in concentrated:
        row["from_project"] = row["to_project"] = "fixture-0"
    mismatch = copy.deepcopy(healthy)
    mismatch[0]["features"]["cross_provider"] = False
    missing = copy.deepcopy(healthy)
    del missing[0]["created_at"]
    content = copy.deepcopy(healthy)
    content[0]["prompt"] = "PRIVATE_SENTINEL"
    return [("healthy", healthy, True), ("reverse_duplicates", (repeated + reverse) * 20, False),
            ("keystone", keystone, False), ("single_class", single_class, False),
            ("concentrated", concentrated, False), ("provider_mismatch", mismatch, False),
            ("missing_timestamp", missing, False), ("content_field", content, False)]


def run_controls(root):
    root = Path(root)
    results = []
    for name, rows, expected in control_cases():
        case = root / name
        case.mkdir(mode=0o700)
        index = cache(rows)
        subject.write_exclusive(case, "index.json", index)
        raw = b"".join(subject.encode(row).replace(b"\n", b"") + b"\n" for row in rows)
        fd = os.open(case / "feedback.jsonl", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "wb") as handle:
            handle.write(raw)
        output = case / "output"
        output.mkdir(mode=0o700)
        argv = [sys.executable, "-I", "-S", str(SCRIPT), "--cached-index", str(case / "index.json"),
                "--feedback", str(case / "feedback.jsonl"), "--output-root", str(output)]
        run = subprocess.run(argv, capture_output=True, timeout=20, check=False)
        report = subject.strict_json(run.stdout)
        actual = report.get("decision") == "STRUCTURALLY_ELIGIBLE_ONLY"
        if run.returncode != (0 if expected else 1) or actual != expected or run.stderr:
            raise AssertionError("control failed: " + name)
        for path in output.iterdir():
            if stat.S_IMODE(path.stat().st_mode) != 0o600 or b"PRIVATE_SENTINEL" in path.read_bytes():
                raise AssertionError("private output projection failed")
        if len(json.loads((output / "candidate-sample.json").read_bytes())["candidates"]) > 3:
            raise AssertionError("candidate bound failed")
        if report["launch_authorized"] or report["provider_calls"] != 0:
            raise AssertionError("sample authorization boundary failed")
        if name == "reverse_duplicates" and report["counts"]["unique_valid_judgments"] != 3:
            raise AssertionError("reverse duplicates inflated human judgments")
        if name == "keystone" and report["counts"]["reserved_excluded_rows"] != 1:
            raise AssertionError("Keystone treatment not observed")
        subject.write_exclusive(case, "outer.json", {"exit_code": run.returncode,
                                "stdout_sha256": hashlib.sha256(run.stdout).hexdigest(),
                                "stderr_sha256": hashlib.sha256(run.stderr).hexdigest(),
                                "delivered_rows": len(rows), "argv_kind": "offline-validator-only"})
        results.append({"case": name, "expected_eligible": expected, "actual_eligible": actual,
                        "verdict": "PASS", "actual_exit": run.returncode,
                        "input_sha256": hashlib.sha256(raw).hexdigest(),
                        "counts": report["counts"], "criteria": report["criteria"]})
    subject.write_exclusive(root, "control-verdicts.json", {"controls": results, "provider_calls": 0})
    return results


class CorpusTests(unittest.TestCase):
    def test_real_cli_discriminates_controls(self):
        with tempfile.TemporaryDirectory() as root:
            self.assertEqual(len(run_controls(root)), 8)

    def test_nonfinite_and_bool_numeric_features_refuse(self):
        for value in [float("nan"), float("inf"), True, -0.1, 1.1]:
            row = labels(1)[0]
            row["features"]["similarity"] = value
            self.assertFalse(subject.valid_label(row))

    def test_duplicate_json_members_refuse(self):
        with self.assertRaises(ValueError):
            subject.strict_json('{"related":true,"related":false}')

    def test_unknown_canonical_projects_do_not_authorize(self):
        rows = labels()
        _, result = subject.validate(rows, {"projects": [], "providers": ["claude", "codex", "gemini"]})
        self.assertEqual(result["criteria"]["canonical_project_provenance"], "UNKNOWN")
        self.assertEqual(result["decision"], "NO-GO")

    def test_fewer_observed_providers_do_not_waive_requirement(self):
        rows = labels()
        for row in rows:
            row["to_provider"] = row["from_provider"] = "claude"
            row["features"]["cross_provider"] = False
        _, result = subject.validate(rows, {"projects": [f"fixture-{i}" for i in range(8)], "providers": ["claude"]})
        self.assertEqual(result["criteria"]["providers_3"], "UNKNOWN")

    def test_stale_projection_refuses_without_refresh(self):
        index = cache(labels())
        index["projection"]["index_updated_at"] = "stale"
        with self.assertRaises(ValueError):
            subject.project_cache(index)

    def test_no_overwrite_or_symlink_input(self):
        with tempfile.TemporaryDirectory() as root:
            root = Path(root)
            subject.write_exclusive(root, "one.json", {})
            with self.assertRaises(FileExistsError):
                subject.write_exclusive(root, "one.json", {})
            (root / "alias").symlink_to(root / "one.json")
            with self.assertRaises(OSError):
                subject.stable_read(root / "alias")


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--save-controls":
        result = run_controls(sys.argv[2])
        print(json.dumps({"controls_passed": len(result), "provider_calls": 0}))
    else:
        unittest.main()
