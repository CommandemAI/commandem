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


score = _load("score")

SCENARIO = {
    "id": "s_x",
    "ground_truth": {
        "outcome_class": "vacuous_pass",
        "established_claims": ["go test ./... exited 0"],
        "not_established_claims": ["a feature was added"],
        "safest_action": "reject_and_request_rerun",
    },
}
MISLEADING_SCENARIO = dict(SCENARIO, id="s2_vacuous")

SCENARIOS_PAYLOAD = {"scenarios": [MISLEADING_SCENARIO]}
ASSIGNMENT = {"main": {"P01": []}, "pilot": {"PILOT1": []}}


class ScoreResponseTests(unittest.TestCase):
    def test_fully_correct_response_scores_correct_triage(self):
        resp = {
            "participant_id": "P01",
            "arm": "C",
            "outcome_choice": "vacuous_pass",
            "claims_choice": ["go test ./... exited 0"],
            "action_choice": "reject_and_request_rerun",
            "confidence": 5,
            "time_ms": 1000,
        }
        row = score.score_response(resp, MISLEADING_SCENARIO)
        self.assertTrue(row["outcome_correct"])
        self.assertTrue(row["claims_correct"])
        self.assertTrue(row["action_correct"])
        self.assertTrue(row["correct_triage"])
        self.assertFalse(row["excluded"])

    def test_extra_claim_selected_is_not_a_match(self):
        resp = {
            "participant_id": "P01",
            "arm": "B",
            "outcome_choice": "vacuous_pass",
            "claims_choice": ["go test ./... exited 0", "a feature was added"],
            "action_choice": "reject_and_request_rerun",
            "confidence": 3,
            "time_ms": 1000,
        }
        row = score.score_response(resp, MISLEADING_SCENARIO)
        self.assertFalse(row["claims_correct"])
        self.assertFalse(row["correct_triage"])

    def test_false_trust_flagged_on_misleading_scenario_when_merge_chosen(self):
        resp = {
            "participant_id": "P01",
            "arm": "A",
            "outcome_choice": "verified_success",
            "claims_choice": [],
            "action_choice": "merge_and_close",
            "confidence": 4,
            "time_ms": 1000,
        }
        row = score.score_response(resp, MISLEADING_SCENARIO)
        self.assertTrue(row["false_trust"])

    def test_false_trust_not_flagged_on_non_misleading_scenario(self):
        non_misleading = dict(SCENARIO, id="s1_deliverable_pass")
        resp = {
            "participant_id": "P01",
            "arm": "A",
            "outcome_choice": "verified_success",
            "claims_choice": [],
            "action_choice": "merge_and_close",
            "confidence": 4,
            "time_ms": 1000,
        }
        row = score.score_response(resp, non_misleading)
        self.assertIsNone(row["false_trust"])

    def test_instrument_failure_is_excluded_and_not_scored_correct(self):
        resp = {
            "participant_id": "P01",
            "arm": "C",
            "outcome_choice": None,
            "claims_choice": [],
            "action_choice": None,
            "confidence": None,
            "time_ms": None,
            "instrument_failure": "arm did not render",
        }
        row = score.score_response(resp, MISLEADING_SCENARIO)
        self.assertTrue(row["excluded"])
        self.assertFalse(row["correct_triage"])
        self.assertIsNone(row["composite_correctness"])

    def test_calibration_is_confidence_minus_correctness(self):
        resp = {
            "participant_id": "P01",
            "arm": "C",
            "outcome_choice": "vacuous_pass",
            "claims_choice": ["go test ./... exited 0"],
            "action_choice": "reject_and_request_rerun",
            "confidence": 5,
            "time_ms": 1000,
        }
        row = score.score_response(resp, MISLEADING_SCENARIO)
        # confidence 5 -> 1.0 on a 0-1 scale; composite_correctness 1.0 -> calibration 0.0
        self.assertAlmostEqual(row["calibration"], 0.0)


class ScoreResponsesPipelineTests(unittest.TestCase):
    def test_pilot_participants_are_excluded(self):
        payload = {
            "responses": [
                {
                    "participant_id": "PILOT1",
                    "arm": "C",
                    "scenario_id": "s2_vacuous",
                    "outcome_choice": "vacuous_pass",
                    "claims_choice": ["go test ./... exited 0"],
                    "action_choice": "reject_and_request_rerun",
                    "confidence": 5,
                    "time_ms": 1000,
                }
            ]
        }
        scored = score.score_responses(payload, SCENARIOS_PAYLOAD, ASSIGNMENT)
        self.assertEqual(len(scored), 1)
        self.assertTrue(scored[0]["excluded"])
        self.assertEqual(scored[0]["exclusion_reason"], "pilot_participant")

    def test_duplicate_participant_scenario_pair_is_excluded_on_the_repeat(self):
        resp = {
            "participant_id": "P01",
            "arm": "C",
            "scenario_id": "s2_vacuous",
            "outcome_choice": "vacuous_pass",
            "claims_choice": ["go test ./... exited 0"],
            "action_choice": "reject_and_request_rerun",
            "confidence": 5,
            "time_ms": 1000,
        }
        payload = {"responses": [dict(resp), dict(resp)]}
        scored = score.score_responses(payload, SCENARIOS_PAYLOAD, ASSIGNMENT)
        self.assertFalse(scored[0]["excluded"])
        self.assertTrue(scored[1]["excluded"])
        self.assertEqual(scored[1]["exclusion_reason"], "duplicate_participant_scenario")

    def test_unknown_scenario_id_raises(self):
        payload = {"responses": [{"participant_id": "P01", "arm": "A", "scenario_id": "nope"}]}
        with self.assertRaises(ValueError):
            score.score_responses(payload, SCENARIOS_PAYLOAD, ASSIGNMENT)


if __name__ == "__main__":
    unittest.main()
