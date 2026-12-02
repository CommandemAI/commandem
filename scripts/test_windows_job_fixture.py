import json
from pathlib import Path
import runpy
import unittest

FIXTURE = runpy.run_path(str(Path(__file__).with_name("windows-job-fixture.py")))
SUMMARIZE = FIXTURE["summarize"]
CONTROLS = sorted(FIXTURE["REQUIRED"])


def events(action, names):
    return "\n".join(json.dumps({"Action": action, "Test": name}) for name in names)


class WindowsJobFixtureTests(unittest.TestCase):
    def test_requires_the_entire_native_fixture(self):
        self.assertTrue(SUMMARIZE(events("pass", CONTROLS), 0)["passed"])
        incomplete = SUMMARIZE(events("pass", CONTROLS[:-1]), 0)
        self.assertFalse(incomplete["passed"])
        self.assertEqual(incomplete["controls_missing"], [CONTROLS[-1]])

    def test_skip_or_go_failure_cannot_pass(self):
        self.assertFalse(SUMMARIZE(events("skip", CONTROLS), 0)["passed"])
        self.assertFalse(SUMMARIZE(events("pass", CONTROLS), 1)["passed"])


if __name__ == "__main__":
    unittest.main()
