import importlib.util
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
PKG = HERE.parent
sys.path.insert(0, str(PKG))


def _load(name):
    spec = importlib.util.spec_from_file_location(name, PKG / (name + ".py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


analyze_mod = _load("analyze")


def _row(pid, arm, scenario_id, correct, excluded=False, reason=None,
         outcome_choice="x", action_choice="y", time_ms=20000, confidence=3):
    return {
        "participant_id": pid,
        "arm": arm,
        "scenario_id": scenario_id,
        "position": 0,
        "excluded": excluded,
        "exclusion_reason": reason,
        "outcome_choice": outcome_choice,
        "action_choice": action_choice,
        "outcome_correct": correct,
        "claims_correct": correct,
        "action_correct": correct,
        "correct_triage": correct,
        "composite_correctness": 1.0 if correct else 0.0,
        "false_trust": (not correct) if scenario_id in analyze_mod.MISLEADING_SUCCESS_SCENARIOS else None,
        "confidence": confidence,
        "calibration": 0.0,
        "time_ms": time_ms,
        "timed_out": False,
    }


class IdenticalArmsTests(unittest.TestCase):
    """When every arm performs identically, the study should say so, not
    manufacture a spurious win."""

    def setUp(self):
        rows = []
        for i in range(6):
            pid = "P%02d" % i
            pattern = bool(i % 2)
            for arm in ("A", "B", "C"):
                rows.append(_row(pid, arm, "s1_deliverable_pass", pattern))
        self.report = analyze_mod.analyze(rows)

    def test_equal_correct_triage_rates(self):
        p = self.report["primary_endpoint_correct_triage"]
        self.assertEqual(p["A"]["correct_triage_pct"], p["B"]["correct_triage_pct"])
        self.assertEqual(p["B"]["correct_triage_pct"], p["C"]["correct_triage_pct"])

    def test_permutation_observed_diff_is_zero_and_p_is_one(self):
        pt = self.report["permutation_test"]["C_vs_B"]
        self.assertAlmostEqual(pt["observed_diff"], 0.0)
        self.assertEqual(pt["p_value"], 1.0)

    def test_does_not_claim_ready_for_first_product_slice(self):
        self.assertFalse(self.report["threshold_checks"]["ready_for_first_product_slice"])
        self.assertFalse(self.report["threshold_checks"]["primary_meets_threshold_15pt"])


class ClearWinTests(unittest.TestCase):
    """When C clearly outperforms B/A and false trust drops, the thresholds
    should say so."""

    def setUp(self):
        rows = []
        for i in range(18):
            pid = "P%02d" % i
            rows.append(_row(pid, "A", "s2_vacuous", False, time_ms=25000))
            rows.append(_row(pid, "B", "s2_vacuous", i % 5 == 0, time_ms=25000))
            rows.append(_row(pid, "C", "s2_vacuous", True, time_ms=27000))
        self.report = analyze_mod.analyze(rows)

    def test_primary_gain_meets_threshold(self):
        checks = self.report["threshold_checks"]
        self.assertGreaterEqual(checks["primary_gain_c_vs_b_points"], 15.0)
        self.assertTrue(checks["primary_meets_threshold_15pt"])

    def test_false_trust_is_lower_under_c(self):
        s = self.report["secondary_endpoints"]
        self.assertLess(s["C"]["false_trust_rate_pct"], s["B"]["false_trust_rate_pct"])

    def test_time_penalty_within_bound(self):
        self.assertTrue(self.report["threshold_checks"]["time_penalty_within_20pct"])

    def test_permutation_p_value_is_small(self):
        pt = self.report["permutation_test"]["C_vs_B"]
        self.assertLess(pt["p_value"], 0.05)


class ExclusionVisibilityTests(unittest.TestCase):
    def test_excluded_rows_are_counted_and_reasoned_not_hidden(self):
        rows = [
            _row("P01", "A", "s1_deliverable_pass", True),
            _row("P02", "A", "s1_deliverable_pass", False, excluded=True, reason="pilot_participant"),
        ]
        report = analyze_mod.analyze(rows)
        self.assertEqual(report["n_total_responses"], 2)
        self.assertEqual(report["n_included"], 1)
        self.assertEqual(report["n_excluded"], 1)
        self.assertIn("pilot_participant", report["exclusion_reasons"])


class ScenarioHeterogeneityTests(unittest.TestCase):
    def test_reports_a_row_per_scenario_present_in_data(self):
        rows = [
            _row("P01", "C", "s1_deliverable_pass", True),
            _row("P01", "C", "s4_tampered", False),
        ]
        report = analyze_mod.analyze(rows)
        table = report["scenario_heterogeneity_correct_triage_pct"]
        self.assertIn("s1_deliverable_pass", table)
        self.assertIn("s4_tampered", table)
        self.assertEqual(table["s1_deliverable_pass"]["C"], 100.0)
        self.assertEqual(table["s4_tampered"]["C"], 0.0)


class SyntheticLabelTests(unittest.TestCase):
    BANNER = "SYNTHETIC SAMPLE: generated from seeded fixture data to exercise the pipeline. Not a study result; no participants."

    def _rows(self):
        return [_row("P01", "C", "s1_deliverable_pass", True)]

    def test_synthetic_report_carries_banner_and_field(self):
        report = analyze_mod.analyze(self._rows(), synthetic=True)
        self.assertIs(report["synthetic"], True)
        self.assertIn("note", report)
        self.assertEqual(analyze_mod.to_markdown(report).splitlines()[0], self.BANNER)

    def test_non_synthetic_report_has_no_label(self):
        report = analyze_mod.analyze(self._rows())
        self.assertNotIn("synthetic", report)
        self.assertNotIn("note", report)
        self.assertNotIn("SYNTHETIC", analyze_mod.to_markdown(report))

    def test_marker_in_sibling_responses_file_is_detected(self):
        import json, tempfile
        with tempfile.TemporaryDirectory() as d:
            d = Path(d)
            (d / "x.json").write_text(json.dumps({"note": "SYNTHETIC fixture for pipeline testing."}))
            (d / "x.scored.json").write_text("[]")
            self.assertTrue(analyze_mod.detect_synthetic(d / "x.scored.json"))
            (d / "y.json").write_text(json.dumps({"note": "real"}))
            (d / "y.scored.json").write_text("[]")
            self.assertFalse(analyze_mod.detect_synthetic(d / "y.scored.json"))

    def test_committed_sample_report_is_labeled(self):
        import json
        rep = json.loads((PKG.parent.parent / "docs/receipt-study/aggregate_report.json").read_text())
        self.assertIs(rep["synthetic"], True)
        md = (PKG.parent.parent / "docs/receipt-study/aggregate_report.md").read_text()
        self.assertEqual(md.splitlines()[0], self.BANNER)


if __name__ == "__main__":
    unittest.main()
