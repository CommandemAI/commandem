"""Bounded declared-summary evidence; not a handbook review certificate."""
import hashlib
import html
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest

from reference_quality import quality_errors

ROOT = Path(__file__).resolve().parent.parent
OWNED = ("ack", "agents", "approve", "fleet", "mcp", "reminders", "skills", "workbench")
HISTORICAL = {'reference-cli.html': {'count': 3, 'sha256': '1a4ce0fd29501de116b295eb0884ccbfad82a418de2715ace0f9590af9adff0b'}, 'reference.html': {'count': 2, 'sha256': 'f2ab0dd5d2b5dadf6f762e5255b8aeabc6c6cfb1f2e223d431cd705088852942'}}


def owned_summary_errors(folder):
    # Filtering the known ownership set must never turn an invalid declaration
    # into empty/clean evidence. Unsupported/missing identity is INVALID.
    contract = json.loads((folder / "reference-cli.json").read_text())
    if not isinstance(contract, dict):
        raise ValueError("INVALID CLI declaration object")
    verbs = contract.get("verbs")
    if (type(contract.get("schema_version")) is not int
            or contract["schema_version"] != 1
            or not isinstance(verbs, list) or not verbs):
        raise ValueError("INVALID CLI declaration schema")
    if any(not isinstance(entry, dict) or not isinstance(entry.get("name"), str)
           or not isinstance(entry.get("short"), str) for entry in verbs):
        raise ValueError("INVALID CLI declaration fields")
    names = [entry["name"] for entry in verbs]
    if len(set(names)) != len(names) or not set(OWNED).issubset(names):
        raise ValueError("INVALID duplicate or missing owned CLI identity")
    expected = {page + ": rendered CLI summary changed for " + name
                for page in ("reference-cli.html", "reference.html") for name in OWNED}
    observed = quality_errors(folder)
    if any(error.startswith("reference quality: invalid CLI summary evidence:") for error in observed):
        raise ValueError("INVALID CLI summary evidence")
    return [error for error in observed if error in expected]


def owning_scope(text, page, name):
    """Select the real command section/typed CLI row, never a footer copy."""
    if page == "reference-cli.html":
        start = list(re.finditer(r'<h3\b[^>]*\bid="command-' + re.escape(name) + r'"[^>]*>.*?</h3>', text, re.S))
        if len(start) != 1:
            raise ValueError("INVALID command heading identity")
        tail = re.search(r'<h[1-3]\b', text[start[0].end():])
        end = start[0].end() + tail.start() if tail else len(text)
        return text[start[0].end():end]
    rows = re.findall(r'<li\b(?=[^>]*\bdata-reference-row\b)(?=[^>]*\bdata-kind="cli")[^>]*>.*?</li>', text, re.S)
    selected = [row for row in rows if re.search(r'<a\b[^>]*href="\./reference-cli\.html#command-' + re.escape(name) + r'"', row)]
    if len(selected) != 1:
        raise ValueError("INVALID typed command row identity")
    return selected[0]


def historical_agents_errors(folder):
    errors = []
    for page, pinned in HISTORICAL.items():
        text = owning_scope((folder / page).read_text(), page, "agents")
        baseline = re.findall(r'<span\b(?=[^>]*\bdata-agents-baseline\b)[^>]*>.*?</span><p>.*?</p>', text, re.S)
        provenance = re.findall(r'<p\b(?=[^>]*\bdata-agents-provenance\b)[^>]*>.*?</p>', text, re.S)
        values = baseline + provenance
        digest = hashlib.sha256(json.dumps(values, ensure_ascii=False, separators=(",", ":")).encode()).hexdigest()
        if (len(values) != pinned["count"] or digest != pinned["sha256"]
                or [text.index(value) for value in values] != sorted(text.index(value) for value in values)):
            errors.append("Agents historical fragments changed: " + page)
    return errors


class CLISummaryReconciliation697Tests(unittest.TestCase):
    def test_current_eight_declarations_match_both_first_summaries(self):
        self.assertEqual(owned_summary_errors(ROOT / "gallery"), [])

    def test_historical_agents_fragments_remain_exact(self):
        self.assertEqual(historical_agents_errors(ROOT / "gallery"), [])

    def test_current_agents_prefix_precedes_original_baseline(self):
        for page in HISTORICAL:
            scope = owning_scope((ROOT / "gallery" / page).read_text(), page, "agents")
            self.assertEqual(scope.count('data-current-cli-declaration'), 1)
            self.assertEqual(scope.count('data-current-cli-summary'), 1)
            self.assertLess(scope.index('data-current-cli-declaration'), scope.index('data-current-cli-summary'))
            self.assertLess(scope.index('data-current-cli-summary'), scope.index('data-agents-baseline'))
            self.assertIn('Current declared help</span><p data-current-cli-summary>', scope)

    def test_moving_historical_agents_block_out_of_its_scope_is_detected(self):
        for page in HISTORICAL:
            with self.subTest(page=page):
                folder = self.fixture()
                path = folder / page
                before = path.read_text()
                block = re.search(r'<span\b(?=[^>]*\bdata-agents-baseline\b)[^>]*>.*?</span><p>.*?</p>', before, re.S).group()
                path.write_text(before.replace(block, "", 1) + block)
                self.assertIn("Agents historical fragments changed: " + page, historical_agents_errors(folder))
                self.assertEqual(owned_summary_errors(folder), [])

    def fixture(self, require_reconciled=True):
        if require_reconciled:
            self.assertEqual(owned_summary_errors(ROOT / "gallery"), [],
                             "INVALID counter-control setup: source not reconciled")
        temp = tempfile.TemporaryDirectory(prefix="commandem697-summary-")
        self.addCleanup(temp.cleanup)
        folder = Path(temp.name)
        for page in (ROOT / "gallery").glob("*.html"):
            shutil.copyfile(page, folder / page.name)
        shutil.copyfile(ROOT / "gallery/reference-cli.json", folder / "reference-cli.json")
        return folder

    def test_each_of_sixteen_summary_corruptions_is_detected(self):
        for name in OWNED:
            for page in ("reference-cli.html", "reference.html"):
                with self.subTest(verb=name, page=page):
                    folder = self.fixture()
                    contract = json.loads((folder / "reference-cli.json").read_text())
                    short = next(entry["short"] for entry in contract["verbs"] if entry["name"] == name)
                    path = folder / page
                    before = path.read_text()
                    # The complete CURRENT declaration occurs once per page;
                    # the separately retained historical Agents short is shorter.
                    needle = html.escape(short)
                    self.assertEqual(before.count(needle), 1)
                    path.write_text(before.replace(needle, "Deliberately changed declared summary.", 1))
                    self.assertIn(page + ": rendered CLI summary changed for " + name,
                                  owned_summary_errors(folder))

    def test_invalid_declaration_is_not_clean_summary_evidence(self):
        for mode in ("malformed", "missing-owned", "duplicate-identity", "schema-drift", "schema-bool", "empty"):
            with self.subTest(mode=mode):
                # Malformed-source handling is meaningful before or after
                # summary repair; it never claims matching current prose.
                folder = self.fixture(require_reconciled=False)
                path = folder / "reference-cli.json"
                contract = json.loads(path.read_text())
                if mode == "malformed":
                    path.write_text("{not-json")
                else:
                    if mode == "missing-owned":
                        contract["verbs"] = [entry for entry in contract["verbs"]
                                             if entry["name"] != "agents"]
                    elif mode == "duplicate-identity":
                        contract["verbs"].append(contract["verbs"][0])
                    elif mode == "schema-drift":
                        contract["schema_version"] = 2
                    elif mode == "schema-bool":
                        contract["schema_version"] = True
                    else:
                        contract["verbs"] = []
                    path.write_text(json.dumps(contract))
                with self.assertRaises(ValueError):
                    owned_summary_errors(folder)

    def test_removed_historical_agents_note_is_detected(self):
        for page in HISTORICAL:
            with self.subTest(page=page):
                folder = self.fixture()
                path = folder / page
                before = path.read_text()
                after, count = re.subn(r'<p\b(?=[^>]*\bdata-agents-provenance\b)[^>]*>.*?</p>', "", before, count=1, flags=re.S)
                self.assertEqual(count, 1)
                path.write_text(after)
                self.assertIn("Agents historical fragments changed: " + page,
                              historical_agents_errors(folder))
                # Canonical-summary validity alone must NOT stand in for the
                # independent historical-provenance requirement.
                self.assertEqual(owned_summary_errors(folder), [])


if __name__ == "__main__":
    unittest.main()
