"""Synthetic data controls; no live calibration, source acquisition or model calls."""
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

SCRIPT = Path(__file__).with_name("comparative_corpus_gate.py")
spec = importlib.util.spec_from_file_location("comparative_corpus_gate", SCRIPT)
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


def artifact(root, packet, key, value):
    gate.write_exclusive(root, key + ".json", value)
    raw = (root / (key + ".json")).read_bytes()
    packet["references"][key] = {"path": key + ".json", "bytes": len(raw),
                                 "sha256": hashlib.sha256(raw).hexdigest()}


def healthy(root, mutation=None):
    """Clearly synthetic attestations, not reviewed third-party permissions/power."""
    binding = {"model_sha256": "1" * 64, "settings_sha256": "2" * 64,
               "source_commit": "3" * 40, "binary_sha256": "4" * 64}
    packet = {"schema": gate.SCHEMA, "references": {}, "binding": binding,
              "intended_uses": ["local_retrieval", "experimental_injection", "private_retention"],
              "sources": [], "calibration": [], "heldout": {}, "analysis": {}}
    source = {"id": "synthetic-entry", "upstream": "https://example.invalid/source",
              "revision": "5" * 40, "selector": "RULES.md", "acquired_at": "2026-01-01T00:00:00Z",
              "upstream_sha256": "6" * 64, "text_sha256": "7" * 64, "source_group": "synthetic-origin",
              "transformation": {"algorithm": "verbatim", "version": "v1",
                                 "before_sha256": "6" * 64, "after_sha256": "7" * 64}}
    source["review"] = {"dossier_sha256": gate.digest(source), "license_ref": "license",
                        "notices_ref": "notices", "reviewed_at": "2026-01-02T00:00:00Z",
                        "role": "synthetic-review-control", "privacy_ref": "privacy",
                        "synthetic_only": True,
                        "permissions": {use: "reviewed_allowed" for use in gate.USES}}
    packet["sources"] = [source]
    row = {"task_id": "synthetic-baseline", "task_sha256": "8" * 64,
           "checker_sha256": "9" * 64, "fixture_group": "baseline-fixture",
           "template_group": "baseline-template", "source_group": "baseline-origin",
           "outcomes_ref": "baseline", "nomination_ref": "nomination"}
    packet["calibration"] = [row]
    bodies = {key: {"kind": "SYNTHETIC_CONTROL_NOT_REAL_REVIEW"}
              for key in ("license", "notices", "privacy", "power-code", "control-code")}
    bodies["baseline"] = {"binding": binding, "task_id": row["task_id"], "task_sha256": row["task_sha256"],
                          "checker_sha256": row["checker_sha256"], "fixed_n": 40,
                          "fresh_without": True, "independent": True,
                          "outcomes": [{"id": f"synthetic-trial-{n}", "passed": n < 20, "valid": True}
                                       for n in range(40)]}
    bodies["nomination"] = {"binding": binding, "task_id": row["task_id"], "task_sha256": row["task_sha256"],
                            "checker_sha256": row["checker_sha256"], "nominated_at": "2026-01-02T00:00:00Z",
                            "collection_started_at": "2026-01-03T00:00:00Z"}
    for phase in sorted(gate.PARTITIONS):
        packet["heldout"][phase] = [{"task_id": "synthetic-" + phase, "task_sha256": "8" * 64,
                                     "checker_sha256": "9" * 64, "fixture_group": phase + "-fixture",
                                     "template_group": phase + "-template", "source_group": phase + "-origin"}]
    bodies["protocol"] = {"binding": binding, "paired_seed_settings": True, "counterbalanced": True,
                           "request_boundary_hashes": True, "missingness": "whole_invalid_pair",
                           "stopping": "fixed_allocation", "retries": "none_without_amendment",
                           "adverse_reporting": True}
    packet["analysis"] = {"estimand": "paired_with_minus_without", "meaningful_effect": .2,
                           "target_power": .8, "family_alpha": .05, "comparisons": ["synthetic-effect"],
                           "intended_comparisons": ["synthetic-effect"], "fixed_n": 200,
                           "discordance_range": [.2, .4], "test": "two_sided_exact_mcnemar",
                           "multiplicity": "holm", "protocol_ref": "protocol", "power_ref": "power",
                           "controls_ref": "controls"}
    bodies["power"] = {"protocol_sha256": gate.digest(bodies["protocol"]), "alpha_per_comparison": .05,
                        "fixed_n": 200, "meaningful_effect": .2, "code_ref": "power-code",
                        "cells": [{"comparison": "synthetic-effect", "discordance": q, "power": .85}
                                  for q in (.2, .4)]}
    bodies["controls"] = {"protocol_sha256": gate.digest(bodies["protocol"]), "code_ref": "control-code",
                           "results": [{"id": key, "expected": outcome, "actual": outcome}
                                       for key, outcome in gate.CONTROLS.items()]}
    if mutation:
        mutation(packet, bodies)
    for key, body in bodies.items():
        artifact(root, packet, key, body)
    artifact(root, packet, "candidate", packet)
    # candidate is the input, not a self-referencing evidence record.
    packet["references"].pop("candidate")
    return packet


def cases():
    return [
        ("healthy_40", None, 0, None),
        ("screening_n5", lambda p, b: b["baseline"].update(fixed_n=5, outcomes=b["baseline"]["outcomes"][:5]), 1, "independent_calibration"),
        ("floor", lambda p, b: [r.update(passed=False) for r in b["baseline"]["outcomes"]], 1, "independent_calibration"),
        ("ceiling", lambda p, b: [r.update(passed=True) for r in b["baseline"]["outcomes"]], 1, "independent_calibration"),
        ("missing_outcome", lambda p, b: b["baseline"]["outcomes"].pop(), 1, "independent_calibration"),
        ("duplicate_trial", lambda p, b: b["baseline"]["outcomes"][1].update(id="synthetic-trial-0"), 1, "independent_calibration"),
        ("selection_reuse", lambda p, b: b["baseline"].update(independent=False), 1, "independent_calibration"),
        ("late_nomination", lambda p, b: b["nomination"].update(nominated_at="2026-01-04T00:00:00Z"), 1, "independent_calibration"),
        ("model_drift", lambda p, b: b["baseline"].update(binding={**p["binding"], "model_sha256": "a" * 64}), 1, "independent_calibration"),
        ("checker_drift", lambda p, b: b["baseline"].update(checker_sha256="a" * 64), 1, "independent_calibration"),
        ("boolean_allocation", lambda p, b: b["baseline"].update(fixed_n=True), 1, "independent_calibration"),
        ("unknown_injection", lambda p, b: p["sources"][0]["review"]["permissions"].update(experimental_injection="unresolved"), 1, "source_provenance_permissions"),
        ("stale_dossier", lambda p, b: p["sources"][0].update(text_sha256="a" * 64), 1, "source_provenance_permissions"),
        ("mutable_revision", lambda p, b: p["sources"][0].update(revision="main"), 1, "source_provenance_permissions"),
        ("duplicate_source_id", lambda p, b: p["sources"].append(copy.deepcopy(p["sources"][0])), 1, "source_provenance_permissions"),
        ("renamed_fixture_leak", lambda p, b: p["heldout"]["confirmatory"][0].update(fixture_group="baseline-fixture"), 1, "heldout_integrity"),
        ("comparison_omitted", lambda p, b: p["analysis"]["intended_comparisons"].append("synthetic-other"), 1, "analysis_power_delivery_controls"),
        ("weak_power", lambda p, b: b["power"]["cells"][0].update(power=.4), 1, "analysis_power_delivery_controls"),
        ("failed_red_control", lambda p, b: b["controls"]["results"][-1].update(actual="accepted"), 1, "analysis_power_delivery_controls"),
        ("wrong_delivery", lambda p, b: b["protocol"].update(request_boundary_hashes=False), 1, "analysis_power_delivery_controls"),
        ("stale_artifact", lambda p, b: p["references"].update(stale={"path": "baseline.json", "bytes": 0, "sha256": "0" * 64}), 2, None),
        ("content_field", lambda p, b: p.update(prompt="PRIVATE_SENTINEL"), 2, None),
    ]


def run_controls(root):
    results = []
    for name, mutation, expected_exit, failed_criterion in cases():
        case = Path(root) / name
        case.mkdir(mode=0o700)
        healthy(case, mutation)
        output = case / "output"
        output.mkdir(mode=0o700)
        argv = [sys.executable, "-I", "-S", str(SCRIPT), "--candidate", "candidate.json",
                "--evidence-root", str(case), "--output-root", str(output)]
        run = subprocess.run(argv, capture_output=True, timeout=20, check=False)
        actual = gate.strict_json(run.stdout)
        if run.returncode != expected_exit or run.stderr or actual["launch_authorized"] or actual["provider_calls"]:
            raise AssertionError("control exit/authority failed: " + name)
        if actual["decision"] != {0: "STRUCTURALLY_ELIGIBLE_ONLY", 1: "NO-GO", 2: "INVALID"}[expected_exit]:
            raise AssertionError("control decision failed: " + name)
        if failed_criterion and actual["criteria"][failed_criterion] != "FAIL":
            raise AssertionError("control treatment not discriminated: " + name)
        if b"PRIVATE_SENTINEL" in run.stdout:
            raise AssertionError("content leaked")
        if expected_exit != 2:
            if gate.encode(actual) != (output / "verdict.json").read_bytes() or stat.S_IMODE((output / "verdict.json").stat().st_mode) != 0o600:
                raise AssertionError("durable private report mismatch")
        outer = {"input_sha256": hashlib.sha256((case / "candidate.json").read_bytes()).hexdigest(),
                 "exit_code": run.returncode, "stdout_sha256": hashlib.sha256(run.stdout).hexdigest(),
                 "stderr_sha256": hashlib.sha256(run.stderr).hexdigest(),
                 "stdout": run.stdout.decode(), "stderr": run.stderr.decode(), "provider_calls": 0}
        gate.write_exclusive(case, "outer.json", outer)
        results.append({"case": name, "verdict": "PASS", "expected_exit": expected_exit,
                        "actual_exit": run.returncode, "criteria": actual.get("criteria", {}), **outer})
    gate.write_exclusive(root, "control-verdicts.json", {"controls": results, "provider_calls": 0})
    return results


class GateTests(unittest.TestCase):
    def test_real_cli_known_green_and_red(self):
        with tempfile.TemporaryDirectory() as root:
            self.assertEqual(len(run_controls(root)), 22)

    def test_wilson_matches_existing_calibration_orientation(self):
        self.assertAlmostEqual(gate.wilson(20, 40)[0], .35199526933465375)
        self.assertAlmostEqual(gate.wilson(20, 40)[1], .6480047306653463)
        self.assertAlmostEqual(gate.wilson(1, 5)[0], .03622410863243014)
        self.assertLess(gate.wilson(1, 5)[0], .25)
        for count in (True, -1, 41):
            with self.assertRaises(ValueError):
                gate.wilson(count, 40)

    def test_duplicate_and_nonfinite_json_refuse(self):
        for raw in ('{"a":1,"a":2}', '{"a":NaN}', '{"a":Infinity}'):
            with self.assertRaises(ValueError):
                gate.strict_json(raw)

    def test_changed_evidence_and_alias_refuse(self):
        with tempfile.TemporaryDirectory() as root:
            root = Path(root)
            packet = healthy(root)
            packet["references"]["baseline"]["sha256"] = "0" * 64
            with self.assertRaises(ValueError):
                gate.validate(packet, root)
            (root / "alias").symlink_to(root / "baseline.json")
            with self.assertRaises(OSError):
                gate.read_at(root, "alias")
            (root / "subalias").symlink_to(root, target_is_directory=True)
            with self.assertRaises(OSError):
                gate.read_at(root, "subalias/baseline.json")
            for name in ("../baseline.json", "/baseline.json", "./baseline.json"):
                with self.assertRaises(ValueError):
                    gate.read_at(root, name)
            os.mkfifo(root / "not-regular", 0o600)
            with self.assertRaises(ValueError):
                gate.read_at(root, "not-regular")

    def test_no_output_overwrite(self):
        with tempfile.TemporaryDirectory() as root:
            gate.write_exclusive(root, "verdict.json", {})
            with self.assertRaises(FileExistsError):
                gate.write_exclusive(root, "verdict.json", {})

    def test_report_parser_preserves_old_and_adverse_rows(self):
        reports = gate.saved_reports(SCRIPT.parents[2])
        self.assertFalse(reports["pooled"])
        self.assertFalse(reports["launch_authorized"])
        self.assertEqual([r["reported_completed_outcomes"] for r in reports["reports"]], [60, 110])
        self.assertTrue(all(r["decision"] == "NO-GO" for r in reports["reports"]))
        rows = {r["task_id"]: r for r in reports["reports"][1]["task_rows"]}
        self.assertEqual((rows["directive-secrets-ladder-3"]["without"], rows["directive-secrets-ladder-3"]["with"]), (1, 3))
        self.assertEqual((rows["directive-finish-multiturn"]["without"], rows["directive-finish-multiturn"]["with"]), (5, 4))


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--save-controls":
        print(json.dumps({"controls_passed": len(run_controls(sys.argv[2])), "provider_calls": 0}))
    else:
        unittest.main()
