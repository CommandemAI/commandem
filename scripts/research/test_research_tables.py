#!/usr/bin/env python3
"""The research table scripts run on the shipped data and agree with the
counts recorded in the write-ups. Offline; no model."""
import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def load(rel):
    spec = importlib.util.spec_from_file_location(Path(rel).stem, ROOT / rel)
    mod = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = mod
    spec.loader.exec_module(mod)
    return mod


class IBTables(unittest.TestCase):
    def setUp(self):
        self.ib = load("scripts/research/ib_tables.py")
        self.clean = load("scripts/research/ib_clean_part1.py")

    def test_cleaner_drops_upstream_output_and_keeps_flags(self):
        row = {"task_id": "t", "conflicting_pass": False, "conflicting_stderr_tail": "x",
               "oneoff_pass": True, "oneoff_stderr_tail": "y"}
        self.assertEqual(self.clean.clean_row(row),
                         {"task_id": "t", "conflicting_pass": False, "oneoff_pass": True})

    def test_cleaner_roundtrip_file(self):
        with tempfile.TemporaryDirectory() as d:
            src, dst = Path(d) / "a.jsonl", Path(d) / "b.jsonl"
            src.write_text(json.dumps({"k": 1, "a_stderr_tail": "z"}) + "\n")
            self.assertEqual(self.clean.clean_file(src, dst), 1)
            self.assertEqual(json.loads(dst.read_text()), {"k": 1})

    def test_shipped_file_has_no_stderr_fields(self):
        text = self.ib.PART1.read_text()
        self.assertNotIn("stderr_tail", text)
        self.assertNotIn("/private/var", text)

    def test_oracle_recount_matches_recorded_summary(self):
        s = self.ib.oracle_summary()
        rec = json.loads((ROOT / "docs/data-ib-zerospend-part1-summary.json").read_text())
        self.assertEqual(s["cells"], rec["n_checked"])
        self.assertEqual(s["conflicting_pass"], rec["n_conflicting_pass"])
        self.assertEqual(s["oneoff_pass"], rec["n_oneoff_pass"])
        self.assertEqual(s["tasks_flagged"], rec["tasks_flagged"])

    def test_citation_table_has_recorded_row(self):
        table = self.ib.citations_table()
        self.assertIn("| Sonnet v4 plain-auto | 96 | 94 | 97.9 | [92.7, 99.4] |", table)


class ReceiptStatus(unittest.TestCase):
    def test_tally_matches_status_doc(self):
        mod = load("scripts/receipt_research/status_table.py")
        total, counts = mod.tally()
        self.assertEqual(total, 330)
        self.assertEqual(counts["UNRUN"], 177)
        self.assertEqual(counts["PASS"], 33)
        self.assertEqual(counts["SILENT"], 18)
        self.assertEqual(counts["FAILED"], 14)


if __name__ == "__main__":
    unittest.main()
