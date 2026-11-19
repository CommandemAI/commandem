"""Real reference-verifier controls for Mission 615's bounded evidence repair.

Run explicitly with the site's existing tests. Fixtures copy only checked-in
declarations and public reference documents, never runtime preference state.
"""
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest

from reference_inventory import SOURCES, inventory
from reference_quality import Document, index_row, scope_for_id
from verify_reference import reference_errors


ROOT = Path(__file__).resolve().parent.parent
FILE_LINK_KEY = "preference:SettingsWindow:openFilesIn"
FILE_LINK_TARGET = "reference-preferences.html#item-102"
INDEX_HELPER_SOURCES = (
    "menubar/Sources/CommandemMenuBar/ChatAutoScrollPrefs.swift",
    "menubar/Sources/CommandemMenuBar/ChatPrefs.swift",
)


def preference_row_errors(root):
    """Compare actual declarations with visible rows, not just JSON evidence."""
    coverage = json.loads((root / "gallery/reference-coverage.json").read_text())
    documents, errors = {}, []
    for key, evidence in inventory(root).items():
        if evidence["kind"] != "preference":
            continue
        page, anchor = coverage["surfaces"][key]["target"].split("#")
        if page not in documents:
            documents[page] = Document((root / "gallery" / page).read_text())
        row = scope_for_id(documents[page], anchor)
        # The first code span is the initializer; later spans may cite the
        # reviewed source. The obsolete-row control retains that citation.
        initializer = next(row.walk("code"), None) if row else None
        rendered = initializer.text() if initializer else None
        expected = evidence["storage"] + " → " + evidence["initializer"]
        if rendered != expected:
            errors.append("source initializer row differs: " + key)
    return errors


def preference_index_errors(root):
    """Search result prose is a second visible copy of each initializer."""
    coverage = json.loads((root / "gallery/reference-coverage.json").read_text())
    document = Document((root / "gallery/reference.html").read_text())
    auto_scroll = (root / INDEX_HELPER_SOURCES[0]).read_text()
    appearance = (root / INDEX_HELPER_SOURCES[1]).read_text()
    errors = []
    for key, evidence in inventory(root).items():
        if evidence["kind"] != "preference":
            continue
        row = index_row(document, coverage["surfaces"][key]["target"])
        summary = next(row.walk("p"), None) if row else None
        text = summary.text() if summary else ""
        # Two existing rows explain the resolved fallback instead of repeating
        # the expression. Validate their actual helper declarations; do not
        # rewrite useful, correct prose into mechanical initializer text.
        if key == "preference:SettingsWindow:chatAutoScroll":
            storage = re.search(r'static let key = "([^"]+)"', auto_scroll).group(1)
            mode = re.search(r"static let defaultMode = ChatAutoScrollMode\.(\w+)", auto_scroll).group(1)
            expected = storage + " uses " + mode + " by default."
            matches = text.startswith(expected + " ") or text == expected
        elif key == "preference:SettingsWindow:longUserStyle":
            storage = re.search(r'static let longUserStyleKey = "([^"]+)"', appearance).group(1)
            expected = storage + " starts as " + json.loads(evidence["initializer"]) + "."
            matches = text.startswith(expected + " ") or text == expected
        else:
            expected = "Source initializer: " + evidence["initializer"]
            # A row may keep reviewed explanatory prose after the exact
            # initializer sentence (chatTabIconsOnly); the value is still bound.
            matches = text == expected or text.startswith(expected + ". ")
        if not matches:
            errors.append("source initializer index differs: " + key)
    return errors


class ReferenceCoverageRepair615Tests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory(prefix="commandem615-reference-")
        self.addCleanup(self.folder.cleanup)
        self.fixture = Path(self.folder.name)
        for source in tuple(dict.fromkeys(SOURCES + INDEX_HELPER_SOURCES)):
            destination = self.fixture / source
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / source, destination)
        gallery = self.fixture / "gallery"
        gallery.mkdir()
        for source in (ROOT / "gallery").glob("*.html"):
            shutil.copyfile(source, gallery / source.name)
        for name in ("reference-coverage.json", "reference-cli.json", "docs-review.json"):
            shutil.copyfile(ROOT / "gallery" / name, gallery / name)

    def change_coverage(self, change):
        path = self.fixture / "gallery/reference-coverage.json"
        coverage = json.loads(path.read_text())
        change(coverage)
        path.write_text(json.dumps(coverage))

    def test_actual_checked_in_reference_passes_production_verifier(self):
        self.assertEqual(reference_errors(ROOT), [])

    def test_all_visible_preference_rows_match_actual_source_initializers(self):
        self.assertEqual(preference_row_errors(ROOT), [])

    def test_all_preference_search_summaries_match_actual_source_initializers(self):
        self.assertEqual(preference_index_errors(ROOT), [])

    def test_original_two_defects_are_red_in_real_fixture(self):
        def restore_defects(coverage):
            coverage["source"] = "4e727f25"
            coverage["surfaces"][FILE_LINK_KEY]["evidence"]["initializer"] = '"pane"'
        self.change_coverage(restore_defects)
        self.assertEqual(reference_errors(self.fixture), [
            "reference review differs from handbook source/date",
            "app surface evidence changed: " + FILE_LINK_KEY,
        ])

    def test_baseline_metadata_mismatch_still_fails(self):
        self.change_coverage(lambda coverage: coverage.update(reviewed="2000-01-01"))
        self.assertEqual(reference_errors(self.fixture), [
            "reference review differs from handbook source/date",
        ])

    def test_new_actual_source_initializer_still_fails(self):
        path = self.fixture / "menubar/Sources/CommandemMenuBar/SettingsWindow.swift"
        text = path.read_text()
        declaration = 'private var openFilesIn = "chat-tab"'
        self.assertEqual(text.count(declaration), 1, "the control must change a real declaration")
        path.write_text(text.replace(declaration, 'private var openFilesIn = "fixture-default"'))
        self.assertIn("app surface evidence changed: " + FILE_LINK_KEY,
                      reference_errors(self.fixture))
        self.assertIn("source initializer row differs: " + FILE_LINK_KEY,
                      preference_row_errors(self.fixture))

    def test_missing_actual_target_still_fails(self):
        missing = "reference-preferences.html#missing-615"
        def remove_target(coverage):
            coverage["surfaces"][FILE_LINK_KEY]["target"] = missing
        self.change_coverage(remove_target)
        errors = reference_errors(self.fixture)
        self.assertIn("reference target missing: " + missing, errors)
        self.assertIn("reference search index omits: " + missing, errors)

    def test_obsolete_visible_row_fails_semantic_guard_with_valid_manifest(self):
        path = self.fixture / "gallery/reference-preferences.html"
        text = path.read_text()
        current = 'FileLinkOpen.prefKey → &quot;chat-tab&quot;'
        self.assertEqual(text.count(current), 1, "the control must change the actual row")
        path.write_text(text.replace(current, 'FileLinkOpen.prefKey → &quot;pane&quot;'))
        # The existing verifier guards tuples/anchors, not authored row text.
        # Keep it unchanged and prove the additional semantic control catches
        # the very defect that a JSON-only evidence update would conceal.
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(preference_row_errors(self.fixture), [
            "source initializer row differs: " + FILE_LINK_KEY,
        ])

    def test_changed_cell_retains_stable_target_and_bounded_qualification(self):
        coverage = json.loads((ROOT / "gallery/reference-coverage.json").read_text())
        review = json.loads((ROOT / "gallery/docs-review.json").read_text())
        self.assertEqual(coverage["source"], review["source"])
        self.assertEqual(coverage["surfaces"][FILE_LINK_KEY]["target"], FILE_LINK_TARGET)
        document = Document((ROOT / "gallery/reference-preferences.html").read_text())
        row = scope_for_id(document, "item-102")
        self.assertIn("Commandem tab", row.text())
        self.assertIn("4ac3b262", row.text())
        self.assertIn("stored", row.text())

    def test_obsolete_search_summary_fails_with_valid_evidence_and_appendix(self):
        path = self.fixture / "gallery/reference.html"
        text = path.read_text()
        current = '<a href="./reference-preferences.html#item-102">openFilesIn</a><p>Source initializer: &quot;chat-tab&quot;</p>'
        self.assertEqual(text.count(current), 1, "the control must change the actual search row")
        path.write_text(text.replace(current, current.replace("chat-tab", "pane")))
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(preference_row_errors(self.fixture), [])
        self.assertEqual(preference_index_errors(self.fixture), [
            "source initializer index differs: " + FILE_LINK_KEY,
        ])

    def test_expression_defined_context_summary_is_source_checked(self):
        path = self.fixture / INDEX_HELPER_SOURCES[0]
        text = path.read_text()
        current = "static let defaultMode = ChatAutoScrollMode.atBottomOnly"
        self.assertEqual(text.count(current), 1, "the control must change the real helper")
        path.write_text(text.replace(current, "static let defaultMode = ChatAutoScrollMode.never"))
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(preference_index_errors(self.fixture), [
            "source initializer index differs: preference:SettingsWindow:chatAutoScroll",
        ])


if __name__ == "__main__":
    unittest.main()
