"""Bounded declared-CLI reachability/text evidence, never handbook certification.

Run the current-source method alone for the before control. Authored omission
controls require the repaired source first; their setup refusal is INVALID,
not an additional historical current-source failure.
"""
from collections import Counter
import html
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest

from reference_quality import Document, scope_for_id, local_ref
from verify_reference import Targets

ROOT = Path(__file__).resolve().parent.parent
OWNED = ("acp", "codescan", "op", "setup")


def declared_cli_errors(folder):
    contract = json.loads((folder / "reference-cli.json").read_text())
    if contract.get("schema_version") != 1 or not contract.get("verbs"):
        raise ValueError("INVALID declared CLI contract")
    verbs = {entry["name"]: entry for entry in contract["verbs"]}
    if len(verbs) != len(contract["verbs"]):
        raise ValueError("INVALID duplicate declared CLI verb")
    cli_text = (folder / "reference-cli.html").read_text()
    index_text = (folder / "reference.html").read_text()
    targets = Targets()
    targets.feed(cli_text)
    cli = Document(cli_text)
    heading_ids = {node.attrs.get("id") for node in cli.root.walk()
                   if node.tag in {"h1", "h2", "h3", "h4", "h5", "h6"}}
    index = Document(index_text)
    errors = []
    command_rows = []
    rows_by_name = {}
    for row in index.root.walk():
        if "data-reference-row" not in row.attrs or row.attrs.get("data-kind") != "cli":
            continue
        first = next(row.walk("a"), None)
        target = local_ref(first.attrs.get("href", "")) if first is not None else None
        prefix = "reference-cli.html#command-"
        if target is None or not target.startswith(prefix):
            errors.append("Unrecognized CLI search row target")
            continue
        name = target.removeprefix(prefix)
        command_rows.append(name)
        rows_by_name.setdefault(name, row)
    counts = Counter(command_rows)
    for name in sorted(counts):
        if name not in verbs:
            errors.append("Undeclared CLI search row: " + name)
        if counts[name] > 1:
            errors.append("CLI search row duplicated: " + name)
    for name in sorted(verbs):
        anchor = "command-" + name
        section = scope_for_id(cli, anchor)
        row = rows_by_name.get(name)
        if anchor not in heading_ids:
            errors.append("CLI heading missing: " + name)
        if anchor in targets.duplicates:
            errors.append("CLI heading duplicated: " + name)
        if row is None:
            errors.append("CLI search row missing: " + name)
        if name in OWNED:
            for place, scope in (("section", section), ("search", row)):
                if scope is None:
                    continue  # missing target already names the failure
                first = next(scope.walk("p"), None)
                if first is None or first.text() != verbs[name]["short"]:
                    errors.append("CLI " + place + " summary differs: " + name)
    extra = {key.removeprefix("command-") for key in targets.ids
             if key.startswith("command-")} - set(verbs)
    errors.extend("Undeclared CLI heading: " + name for name in sorted(extra))
    return errors


class HandbookCLICoverage777Tests(unittest.TestCase):
    def test_current_declared_cli_targets_and_four_summaries(self):
        self.assertEqual(declared_cli_errors(ROOT / "gallery"), [])

    def test_cli_group_count_matches_declared_commands(self):
        contract = json.loads((ROOT / "gallery/reference-cli.json").read_text())
        document = Document((ROOT / "gallery/reference.html").read_text())
        summaries = []
        for group in document.root.walk("details"):
            if "data-reference-group" not in group.attrs:
                continue
            summary = next(group.walk("summary"), None)
            if summary is not None and summary.text().startswith("CLI commands ("):
                summaries.append(summary.text())
        self.assertEqual(summaries, ["CLI commands (" + str(len(contract["verbs"])) + ")"])

    def test_five_cli_completeness_copies_match_declared_count(self):
        contract = json.loads((ROOT / "gallery/reference-cli.json").read_text())
        count = str(len(contract["verbs"]))
        expected = "All " + count + " visible commands from man --json, grouped by purpose, with scope and execution cautions."
        cli = Document((ROOT / "gallery/reference-cli.html").read_text())
        index = Document((ROOT / "gallery/reference.html").read_text())
        description = [node.attrs.get("content") for node in cli.root.walk("meta")
                       if node.attrs.get("name") == "description"]
        og = [node.attrs.get("content") for node in cli.root.walk("meta")
              if node.attrs.get("property") == "og:description"]
        lede = [node.text() for node in cli.root.walk("p")
                if "lede" in node.attrs.get("class", "").split()]
        tiles = []
        for tile in index.root.walk("section"):
            if "tile" not in tile.attrs.get("class", "").split():
                continue
            heading = next(tile.walk("h3"), None)
            link = next(heading.walk("a"), None) if heading is not None else None
            if link is not None and local_ref(link.attrs.get("href", "")) == "reference-cli.html":
                paragraph = next(tile.walk("p"), None)
                tiles.append(paragraph.text() if paragraph is not None else None)
        for label, actual in (("description", description), ("og-description", og),
                              ("lede", lede), ("index-tile", tiles)):
            with self.subTest(copy=label):
                self.assertEqual(actual, [expected])
        with self.subTest(copy="index-coverage"):
            coverage = scope_for_id(index, "coverage")
            self.assertIsNotNone(coverage)
            self.assertEqual(re.findall(r"The CLI index covers ([0-9]+) visible commands from man --json\.",
                                        coverage.text()), [count])

    def fixture(self):
        # These controls qualify our checker, not a repaired owner's system.
        self.assertEqual(declared_cli_errors(ROOT / "gallery"), [],
                         "INVALID omission-control setup: source is not repaired")
        temp = tempfile.TemporaryDirectory(prefix="commandem777-cli-targets-")
        self.addCleanup(temp.cleanup)
        folder = Path(temp.name)
        for name in ("reference-cli.json", "reference-cli.html", "reference.html"):
            shutil.copyfile(ROOT / "gallery" / name, folder / name)
        return folder

    def test_each_heading_omission_is_detected(self):
        for name in OWNED:
            with self.subTest(verb=name):
                folder = self.fixture()
                path = folder / "reference-cli.html"
                before = path.read_text()
                needle = 'id="command-' + name + '"'
                self.assertEqual(before.count(needle), 1)
                path.write_text(before.replace(needle, 'id="omitted-' + name + '"', 1))
                self.assertIn("CLI heading missing: " + name,
                              declared_cli_errors(folder))

    def test_each_search_target_misroute_is_detected(self):
        for name in OWNED:
            with self.subTest(verb=name):
                folder = self.fixture()
                path = folder / "reference.html"
                before = path.read_text()
                needle = 'href="./reference-cli.html#command-' + name + '"'
                self.assertEqual(before.count(needle), 1)
                path.write_text(before.replace(needle, 'href="./reference-cli.html#omitted-' + name + '"', 1))
                self.assertIn("CLI search row missing: " + name,
                              declared_cli_errors(folder))

    def test_each_owned_summary_copy_mutation_is_detected(self):
        for name in OWNED:
            for page, place in (("reference-cli.html", "section"),
                                ("reference.html", "search")):
                with self.subTest(verb=name, page=page):
                    folder = self.fixture()
                    contract = json.loads((folder / "reference-cli.json").read_text())
                    short = next(entry["short"] for entry in contract["verbs"]
                                 if entry["name"] == name)
                    path = folder / page
                    before = path.read_text()
                    needle = "<p>" + html.escape(short) + "</p>"
                    self.assertEqual(before.count(needle), 1)
                    path.write_text(before.replace(needle, "<p>Deliberately changed fixture summary.</p>", 1))
                    self.assertIn("CLI " + place + " summary differs: " + name,
                                  declared_cli_errors(folder))

    def test_each_owned_nonheading_target_is_rejected(self):
        for name in OWNED:
            with self.subTest(verb=name):
                folder = self.fixture()
                contract = json.loads((folder / "reference-cli.json").read_text())
                short = next(entry["short"] for entry in contract["verbs"]
                             if entry["name"] == name)
                path = folder / "reference-cli.html"
                before = path.read_text()
                old = ('<h3 id="command-' + name + '"><code>commandem ' + name +
                       '</code></h3><p>' + html.escape(short) + '</p>')
                nonheading = ('<div id="command-' + name + '"><code>commandem ' + name +
                              '</code><p>' + html.escape(short) + '</p></div>')
                self.assertEqual(before.count(old), 1)
                path.write_text(before.replace(old, nonheading, 1))
                self.assertIn("CLI heading missing: " + name,
                              declared_cli_errors(folder))

    def test_each_owned_duplicate_search_row_is_detected(self):
        for name in OWNED:
            with self.subTest(verb=name):
                folder = self.fixture()
                path = folder / "reference.html"
                before = path.read_text()
                needle = '<li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-' + name + '"'
                self.assertEqual(before.count(needle), 1)
                duplicate = ('<li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-' +
                             name + '">fixture duplicate</a><p>Fixture duplicate.</p></li>')
                path.write_text(before.replace(needle, duplicate + needle, 1))
                self.assertIn("CLI search row duplicated: " + name,
                              declared_cli_errors(folder))

    def test_undeclared_search_row_is_detected(self):
        folder = self.fixture()
        path = folder / "reference.html"
        before = path.read_text()
        needle = '<li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-setup"'
        self.assertEqual(before.count(needle), 1)
        extra = ('<li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-extra-fixture">'
                 'fixture extra</a><p>Fixture extra.</p></li>')
        path.write_text(before.replace(needle, extra + needle, 1))
        self.assertIn("Undeclared CLI search row: extra-fixture",
                      declared_cli_errors(folder))

    def test_unrelated_heading_is_not_a_command(self):
        folder = self.fixture()
        path = folder / "reference-cli.html"
        path.write_text(path.read_text() + '<h3 id="unrelated-fixture-heading">Unrelated fixture</h3>')
        self.assertEqual(declared_cli_errors(folder), [])


if __name__ == "__main__":
    unittest.main()
