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


assignment = _load("assignment")


class AssignmentBalanceTests(unittest.TestCase):
    def setUp(self):
        self.scenario_ids = ["s%d" % i for i in range(1, 10)]
        self.a = assignment.build_assignment(self.scenario_ids)

    def test_18_main_and_3_pilot_participants(self):
        self.assertEqual(len(self.a["main"]), 18)
        self.assertEqual(len(self.a["pilot"]), 3)

    def test_every_participant_sees_all_9_scenarios_exactly_once(self):
        for pid, slots in self.a["main"].items():
            seen = [s["scenario_id"] for s in slots]
            self.assertEqual(sorted(seen), sorted(self.scenario_ids), pid)
            self.assertEqual(len(set(seen)), 9, pid)

    def test_every_participant_sees_3_scenarios_per_arm(self):
        for pid, slots in self.a["main"].items():
            counts = {"A": 0, "B": 0, "C": 0}
            for s in slots:
                counts[s["arm"]] += 1
            self.assertEqual(counts, {"A": 3, "B": 3, "C": 3}, pid)

    def test_validator_passes_on_generated_assignment(self):
        ok, report = assignment.validate(self.a)
        self.assertTrue(ok, report["errors"])
        self.assertEqual(report["expected_count_per_cell"], 6)

    def test_each_scenario_balanced_across_arms(self):
        ok, report = assignment.validate(self.a)
        self.assertTrue(ok)
        for sid, counts in report["scenario_by_arm_counts"].items():
            self.assertEqual(counts, {"A": 6, "B": 6, "C": 6}, sid)

    def test_each_position_balanced_across_arms(self):
        ok, report = assignment.validate(self.a)
        self.assertTrue(ok)
        for pos, counts in report["position_by_arm_counts"].items():
            self.assertEqual(counts, {"A": 6, "B": 6, "C": 6}, pos)

    def test_validator_catches_a_broken_assignment(self):
        broken = {
            "scenario_ids": self.scenario_ids,
            "main": {
                pid: [dict(slot, arm="A") for slot in slots]
                for pid, slots in self.a["main"].items()
            },
        }
        ok, report = assignment.validate(broken)
        self.assertFalse(ok)
        self.assertGreater(len(report["errors"]), 0)

    def test_wrong_scenario_count_is_an_error_not_a_crash(self):
        broken = {
            "scenario_ids": self.scenario_ids,
            "main": {"P01": self.a["main"]["P01"][:5]},
        }
        ok, report = assignment.validate(broken)
        self.assertFalse(ok)

    def test_pilot_schedules_are_internally_well_formed(self):
        for pid, slots in self.a["pilot"].items():
            seen = [s["scenario_id"] for s in slots]
            self.assertEqual(len(set(seen)), 9, pid)
            counts = {"A": 0, "B": 0, "C": 0}
            for s in slots:
                counts[s["arm"]] += 1
            self.assertEqual(counts, {"A": 3, "B": 3, "C": 3}, pid)


if __name__ == "__main__":
    unittest.main()
