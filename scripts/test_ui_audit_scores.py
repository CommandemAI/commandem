#!/usr/bin/env python3
"""Tests for scripts/ui_audit_scores.py. Fixtures live in scripts/testdata/ui_audit_scores,
so nothing here reads the orchestration folder. Every rule has a planted-bad control: a
validator that accepted anything would fail these."""
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import ui_audit_scores as uas  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "ui_audit_scores"
INVENTORY = uas.read_inventory(DATA / "inventory.csv")
GOOD = (DATA / "scored.md").read_text()
CHAT_TIMING = "0.412 s {run_id=snap-2026-12-03-a; machine=host-mbp16; source=harness}"
CHAT_ROW = next(l for l in GOOD.splitlines() if l.startswith("| Mac | Chat |"))


def errors_for(text, inventory=INVENTORY):
    return uas.validate_text(text, inventory)[0]


def mutate_chat(**replace):
    """The good file with the scored Mac / Chat row's cells replaced by name."""
    cells = uas.split_row(CHAT_ROW)
    for name, value in replace.items():
        cells[uas.COLUMNS.index(name)] = value
    row = "| " + " | ".join(uas.esc(c) for c in cells) + " |"
    return GOOD.replace(CHAT_ROW, row)


class GoodFiles(unittest.TestCase):
    def test_scored_fixture_passes(self):
        errs, counts = uas.validate_text(GOOD, INVENTORY)
        self.assertEqual(errs, [])
        self.assertEqual(counts, {"scored": 1, "provisional": 4})

    def test_migrated_fixture_passes_and_is_all_provisional(self):
        errs, counts = uas.validate_text((DATA / "provisional.md").read_text(), INVENTORY)
        self.assertEqual(errs, [])
        self.assertEqual(counts, {"scored": 0, "provisional": 5})

    def test_migration_is_reproducible_and_never_scores(self):
        with tempfile.TemporaryDirectory() as d:
            out = Path(d) / "scores.md"
            n = uas.migrate(DATA / "inventory.csv", out)
            self.assertEqual(n, 5)
            text = out.read_text()
            self.assertEqual(text, (DATA / "provisional.md").read_text())
            self.assertNotIn("| scored |", text)
            self.assertTrue(text.startswith(uas.STAMP))

    def test_plan_historical_value_has_no_run_id_so_it_cannot_count(self):
        text = (DATA / "provisional.md").read_text()
        plan = next(l for l in text.splitlines() if l.startswith("| Mac | Plan |"))
        self.assertIn("none: historical value without run id", plan)
        self.assertIn("0.587 s", plan)
        self.assertNotIn("source=harness", plan)

    def test_pipe_in_a_surface_name_round_trips(self):
        rows, errs = uas.parse(GOOD)
        self.assertEqual(errs, [])
        self.assertIn("Inbox | Queue", [r["Surface"] for r in rows])


class PlantedBad(unittest.TestCase):
    def assertRejects(self, text, fragment, inventory=INVENTORY):
        errs = errors_for(text, inventory)
        self.assertTrue(errs, "a planted-bad file was accepted")
        self.assertTrue(any(fragment in e for e in errs), f"wanted {fragment!r} in {errs}")

    def test_missing_row(self):
        text = "\n".join(l for l in GOOD.splitlines() if not l.startswith("| Web | Settings |")) + "\n"
        self.assertRejects(text, "missing row for inventoried surface Web / Settings")

    def test_extra_row_not_in_inventory(self):
        extra = GOOD + "| Mac | Invented | provisional | 3 | something to say about it | x | y | none: nothing |\n"
        self.assertRejects(extra, "not in the inventory")

    def test_duplicate_row(self):
        self.assertRejects(GOOD + CHAT_ROW + "\n", "duplicate row")

    def test_score_zero_and_six_and_text(self):
        for bad in ("0", "6", "five", "4.5", "-1"):
            self.assertRejects(mutate_chat(Usefulness=bad), "usefulness must be a whole number 1 to 5")

    def test_scored_row_needs_a_score(self):
        self.assertRejects(mutate_chat(Usefulness=""), "needs a usefulness score")

    def test_empty_and_short_rationale(self):
        for bad in ("", "tbd", "important", "n/a"):
            self.assertRejects(mutate_chat(Rationale=bad), "needs its own rationale")

    def test_boilerplate_rationale(self):
        self.assertRejects(mutate_chat(Rationale="Primary workspace or action needed to unblock work"),
                           "boilerplate")

    def test_placeholder_text_never_reads_as_scored(self):
        self.assertRejects(mutate_chat(Errors="Runtime validation pending"), "placeholder errors")
        self.assertRejects(mutate_chat(Polish="Check normal, empty and error states where applicable"),
                           "placeholder polish")
        self.assertRejects(mutate_chat(Errors=""), "placeholder errors")

    def test_malformed_timings(self):
        for bad in ("fast", "0.4", "0.412 s", "about 0.4 s", "0.412 seconds {run_id=a; machine=b; source=harness}",
                    "", "-", "none:"):
            errs = errors_for(mutate_chat(Timing=bad))
            self.assertTrue(any("timing must be" in e for e in errs), f"{bad!r}: {errs}")

    def test_hand_typed_timing_never_counts(self):
        for bad in ("0.412 s (source: hand timed)", "0.412 s {run_id=snap; machine=mbp; source=manual}",
                    "0.412 s {source=harness}", "0.412 s (source: harness)"):
            errs = errors_for(mutate_chat(Timing=bad))
            self.assertTrue(any("timing must be" in e for e in errs), f"{bad!r}: {errs}")

    def test_missing_run_id(self):
        self.assertRejects(mutate_chat(Timing="0.412 s {machine=host-mbp16; source=harness}"), "run_id")

    def test_missing_machine(self):
        self.assertRejects(mutate_chat(Timing="0.412 s {run_id=snap-a; source=harness}"), "machine")

    def test_empty_run_id_and_machine(self):
        self.assertRejects(mutate_chat(Timing="0.412 s {run_id=; machine=host; source=harness}"), "timing must be")
        self.assertRejects(mutate_chat(Timing="0.412 s {run_id=snap-a; machine=; source=harness}"), "timing must be")

    def test_zero_timing(self):
        self.assertRejects(mutate_chat(Timing="0 s {run_id=snap-a; machine=host; source=harness}"), "greater than zero")

    def test_scored_row_needs_a_harness_timing(self):
        self.assertRejects(mutate_chat(Timing="none: not measured"), "needs a harness-recorded timing")

    def test_mobile_and_web_rows_cannot_be_scored_without_a_harness_timing(self):
        row = next(l for l in GOOD.splitlines() if l.startswith("| iOS | Needs You |"))
        scored = row.replace("| provisional |", "| scored |").replace(
            "Core paired workflow or recovery", "The approval inbox a phone owner opens first when a lane blocks"
        ).replace("Runtime validation pending", "none found on the offline and empty states"
        ).replace("Check normal, empty and error states where applicable", "badge alignment is off by 1 pt")
        self.assertRejects(GOOD.replace(row, scored), "needs a harness-recorded timing")

    def test_unknown_or_missing_status(self):
        self.assertRejects(mutate_chat(Status="done"), "status must be scored or provisional")
        self.assertRejects(mutate_chat(Status=""), "status must be scored or provisional")

    def test_provisional_still_rejects_a_hand_typed_timing(self):
        row = next(l for l in GOOD.splitlines() if l.startswith("| Web | Settings |"))
        bad = row.replace("none: no surface timing verified", "1.2 s (source: stopwatch)")
        self.assertRejects(GOOD.replace(row, bad), "timing must be")

    def test_stamp_rules(self):
        self.assertRejects(GOOD.replace(uas.STAMP, ""), "schema stamp")
        self.assertRejects(GOOD.replace("schema=1", "schema=2"), "newer than this validator")
        self.assertRejects(GOOD.replace("schema=1", "schema=0"), "unsupported schema")

    def test_wrong_columns_and_short_row(self):
        self.assertRejects(GOOD.replace("| Timing |", "| Speed |"), "table columns differ")
        short = GOOD + "| Mac | Short | provisional |\n"
        self.assertRejects(short, "expected 8 cells")


class Cli(unittest.TestCase):
    def test_validate_exit_codes_and_default_inventory(self):
        with tempfile.TemporaryDirectory() as d:
            p = Path(d) / "scores.md"
            p.write_text(GOOD)
            (Path(d) / "surface-scores.csv").write_text((DATA / "inventory.csv").read_text())
            self.assertEqual(uas.main(["validate", str(p)]), 0)
            p.write_text(GOOD.replace("| 5 | The primary", "| 9 | The primary"))
            self.assertEqual(uas.main(["validate", str(p)]), 1)
            self.assertEqual(uas.main(["validate", str(Path(d) / "absent.md")]), 1)

    def test_default_path_uses_the_support_dir(self):
        import os
        old = os.environ.get("COMMANDEM_SUPPORT_DIR")
        os.environ["COMMANDEM_SUPPORT_DIR"] = "/tmp/fixture-support"
        try:
            self.assertEqual(str(uas.default_path()),
                             "/tmp/fixture-support/orchestration/ui-audit-2026-12-02/scores.md")
        finally:
            if old is None:
                del os.environ["COMMANDEM_SUPPORT_DIR"]
            else:
                os.environ["COMMANDEM_SUPPORT_DIR"] = old

    def test_missing_inventory_is_an_error_not_a_pass(self):
        with tempfile.TemporaryDirectory() as d:
            p = Path(d) / "scores.md"
            p.write_text(GOOD)
            errs, _ = uas.validate_file(p)
            self.assertTrue(any("no inventory" in e for e in errs))


if __name__ == "__main__":
    unittest.main()
