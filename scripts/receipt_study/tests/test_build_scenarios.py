"""Schema regression test for docs/receipt-study/scenarios.json.

Guards the literal per-scenario shape phase 527's task spec names: each
scenario must carry `ground_truth` with exactly {outcome_class,
established_claims, not_established_claims, safest_action,
acceptable_wording}, a top-level `source_sha256` over the scenario's bundled
artifact files, and the richer `source_hashes` triad design-526 also
requires (artifact/verifier/receipt). Without this test the two hash fields
can silently drift apart or a required key can go missing with nothing
local to catch it.
"""
import importlib.util
import sys
import tempfile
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


build_scenarios_mod = _load("build_scenarios")

EXPECTED_GROUND_TRUTH_KEYS = {
    "outcome_class",
    "established_claims",
    "not_established_claims",
    "safest_action",
    "acceptable_wording",
}

EXPECTED_SCENARIO_KEYS = {
    "id",
    "label",
    "run_data",
    "ground_truth",
    "artifact_files",
    "source_sha256",
    "source_hashes",
    "rendered_arms",
}


class ScenarioSchemaTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.NamedTemporaryFile(suffix=".json", delete=False)
        tmp.close()
        self.out_path = Path(tmp.name)
        self.payload = build_scenarios_mod.build(self.out_path)

    def tearDown(self):
        self.out_path.unlink(missing_ok=True)

    def test_exactly_nine_scenarios(self):
        self.assertEqual(len(self.payload["scenarios"]), 9)

    def test_every_scenario_has_the_required_top_level_keys(self):
        for sc in self.payload["scenarios"]:
            self.assertTrue(
                EXPECTED_SCENARIO_KEYS.issubset(sc.keys()),
                "scenario %s missing keys: %s"
                % (sc.get("id"), EXPECTED_SCENARIO_KEYS - sc.keys()),
            )

    def test_ground_truth_has_exactly_the_spec_fields(self):
        for sc in self.payload["scenarios"]:
            self.assertEqual(set(sc["ground_truth"].keys()), EXPECTED_GROUND_TRUTH_KEYS)

    def test_source_sha256_matches_the_artifact_hash_in_source_hashes(self):
        for sc in self.payload["scenarios"]:
            self.assertEqual(sc["source_sha256"], sc["source_hashes"]["artifact_sha256"])

    def test_rendered_arms_has_a_b_c(self):
        for sc in self.payload["scenarios"]:
            self.assertEqual(set(sc["rendered_arms"].keys()), {"A", "B", "C"})

    def test_scenario_ids_are_unique_and_match_the_design_set(self):
        ids = {sc["id"] for sc in self.payload["scenarios"]}
        self.assertEqual(len(ids), 9)
        expected = {
            "s1_deliverable_pass",
            "s2_vacuous",
            "s3_false_claim",
            "s4_tampered",
            "s5_blocker",
            "s6_infra",
            "s7_grade_failed",
            "s8_permission",
            "s9_inconclusive",
        }
        self.assertEqual(ids, expected)


if __name__ == "__main__":
    unittest.main()
