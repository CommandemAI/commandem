#!/usr/bin/env python3
"""Source-only handbook count controls. No browser, provider or installed state."""
from collections import Counter
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import unittest


class Index(HTMLParser):
    def __init__(self):
        super().__init__()
        self.rows = []
        self.row = None
        self.summaries = []
        self.summary = None

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if "data-reference-row" in attrs:
            self.row = {"kind": attrs.get("data-kind"), "key": attrs.get("data-reference-key"), "href": None}
            self.rows.append(self.row)
        if tag == "a" and self.row is not None and self.row["href"] is None:
            self.row["href"] = attrs.get("href", "").removeprefix("./")
        if tag == "summary":
            self.summary = ""

    def handle_data(self, data):
        if self.summary is not None:
            self.summary += data

    def handle_endtag(self, tag):
        if tag == "li":
            self.row = None
        if tag == "summary" and self.summary is not None:
            self.summaries.append(self.summary)
            self.summary = None


def count_errors(index_html, cli_html, coverage, cli):
    parsed = Index()
    parsed.feed(index_html)
    expected = Counter(key.split(":", 1)[0] for key in coverage["surfaces"])
    expected["cli"] = len(cli["verbs"])
    actual = Counter(row["kind"] for row in parsed.rows)
    errors = []
    for kind, count in expected.items():
        if actual[kind] != count:
            errors.append(f"{kind} rows: expected {count}, observed {actual[kind]}")
    # Authored explanations and glossary rows are independent of declared registries.
    total = len(coverage["surfaces"]) + len(cli["verbs"]) + actual["feature"] + actual["glossary"]
    if len(parsed.rows) != total:
        errors.append(f"index rows: expected {total}, observed {len(parsed.rows)}")
    for label, kind in (("Static controls", "control"), ("Source defaults", "preference"), ("CLI commands", "cli")):
        if parsed.summaries.count(f"{label} ({expected[kind]})") != 1:
            errors.append("derived group count differs: " + label)
    for value, noun in ((len(coverage["surfaces"]), "declared app surfaces"), (len(cli["verbs"]), "visible commands")):
        if len(re.findall(r"<strong>" + str(value) + " " + noun + r"</strong>", index_html)) != 1:
            errors.append("derived visible count differs: " + noun)
    description = f"All {len(cli['verbs'])} visible commands from man --json"
    if description not in cli_html or re.search(r"All (?!" + str(len(cli["verbs"])) + r"\b)\d+ visible commands from man --json", cli_html):
        errors.append("CLI description count differs")
    if description not in index_html:
        errors.append("reference CLI card count differs")
    return errors


class ReferenceFindCountTests(unittest.TestCase):
    @staticmethod
    def fixture():
        coverage = {"surfaces": {"control:Fixture:Button:Apply": {"target": "reference-settings.html#fixture"}}}
        cli = {"schema_version": 1, "verbs": [{"name": "fixture"}]}
        index = '''<strong>1 declared app surfaces</strong><strong>1 visible commands</strong>
        <summary>Static controls (1)</summary><summary>Source defaults (0)</summary><summary>CLI commands (1)</summary>
        <p>All 1 visible commands from man --json</p>
        <li data-reference-row data-kind="control"><a href="./reference-settings.html#fixture">Apply</a></li>
        <li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-fixture">fixture</a></li>'''
        return index, "All 1 visible commands from man --json", coverage, cli

    def test_count_instrument_discriminates_missing_row_and_stale_counts(self):
        index, cli_html, coverage, cli = self.fixture()
        self.assertEqual(count_errors(index, cli_html, coverage, cli), [])
        bad_count = index.replace("Static controls (1)", "Static controls (2)")
        self.assertIn("derived group count differs: Static controls", count_errors(bad_count, cli_html, coverage, cli))
        missing = re.sub(r'<li data-reference-row data-kind="control">.*?</li>', "", index)
        self.assertIn("control rows: expected 1, observed 0", count_errors(missing, cli_html, coverage, cli))
        stale = cli_html.replace("All 1 visible", "All 2 visible")
        self.assertIn("CLI description count differs", count_errors(index, stale, coverage, cli))
        wrong_total = index.replace("1 declared app surfaces", "2 declared app surfaces")
        self.assertIn("derived visible count differs: declared app surfaces", count_errors(wrong_total, cli_html, coverage, cli))

    def test_real_reference_rows_groups_prose_and_cli_counts_are_consistent(self):
        root = Path(__file__).resolve().parent.parent
        index = (root / "gallery/reference.html").read_text()
        cli_html = (root / "gallery/reference-cli.html").read_text()
        coverage = json.loads((root / "gallery/reference-coverage.json").read_text())
        cli = json.loads((root / "gallery/reference-cli.json").read_text())
        self.assertEqual(count_errors(index, cli_html, coverage, cli), [])

    def test_shared_target_gesture_controls_retain_separate_exact_search_rows(self):
        root = Path(__file__).resolve().parent.parent
        coverage = json.loads((root / "gallery/reference-coverage.json").read_text())
        expected = {key: entry["target"] for key, entry in coverage["surfaces"].items()
                    if key.startswith("control:DesktopGestureSettings:")}
        self.assertEqual(len(expected), 7, "this source-only reconciliation covers the seven reviewed controls")
        parsed = Index()
        parsed.feed((root / "gallery/reference.html").read_text())
        for key, target in expected.items():
            with self.subTest(key=key):
                rows = [row for row in parsed.rows if row["key"] == key and row["kind"] == "control"]
                self.assertEqual(len(rows), 1, "one shared chapter anchor must not deduplicate different controls")
                if rows:
                    self.assertEqual(rows[0]["href"], target)


if __name__ == "__main__":
    unittest.main()
