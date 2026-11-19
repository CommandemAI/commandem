"""Seven source declarations only; not installed or native behavior proof."""
import html
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest
from collections import Counter

from reference_inventory import SOURCES, inventory
from reference_quality import Document, local_ref, normalized, scope_for_id

ROOT = Path(__file__).resolve().parent.parent
UI = "menubar/Sources/CommandemMenuBar/"
PROVENANCE = ("Source declaration only", "2026-10-17", "2e874387", "not runtime certification")
# identity, owning appendix section, new stable anchor, essential declared scope
SPECS = (
    ("control:RolesSettings:Picker:When a chat turn would demote", "rolessettings", "demotion-handling-declaration", "Global defaults only; ask, auto or never"),
    ("control:SettingsWindow:Button:Import projects from a folder…", "settingswindow", "import-projects-declaration", "Discovery precedes explicit selection; registration writes local state"),
    ("control:SettingsWindow:Button:Read an imported archive…", "settingswindow", "read-archive-declaration", "Explicit imported content; no native resume or rule activation"),
    ("control:SettingsWindow:Button:Preview selected Cursor files…", "settingswindow", "cursor-preview-declaration", "Explicit Markdown and inactive rules; no Apply or archive creation"),
    ("control:SettingsWindow:Picker:Toolbar style", "settingswindow", "toolbar-style-declaration", "Layout: Follow theme, Glass capsule or Underline (compact)"),
    ("preference:SettingsWindow:toolbarStyleRaw", "settingswindow", "toolbar-style-default-declaration", 'ThemePrefs.toolbarStyleKey → ""'),
    ("control:SpeechPlaybackSettings:Button:Refresh voice list", "speechplaybacksettings", "refresh-voices-declaration", "Refresh is unavailable while the physical lookup remains pending"),
)
OWNED = {s[0] for s in SPECS}
EXTRA_SOURCES = ("SpeechVoiceCatalog.swift", "ToolbarChrome.swift", "AppTheme.swift",
                 "ImportProjectsSheet.swift", "ImportedArchiveBrowserSheet.swift", "CursorImportReviewSheet.swift")
HANDLER_MARKERS = {
    "RolesSettings.swift": ('if isGlobal {', '["prefs", "--set", key, value]', 'saveGlobal(key: "roles.demotion_mode", value: $0)'),
    "SettingsWindow.swift": ('Button("Import projects from a folder…") { showingImportFolder = true }',
                             'Button("Read an imported archive…") { showingImportedArchive = true }',
                             'Button("Preview selected Cursor files…") { showingCursorReview = true }',
                             'ImportProjectsSheet(commandemPath: model.commandemPath, model: model)',
                             'ImportedArchiveBrowserSheet(commandemPath: model.commandemPath,',
                             'CursorImportReviewSheet(commandemPath: model.commandemPath,',
                             'Picker("Toolbar style", selection: $toolbarStyleRaw)'),
    "AppTheme.swift": ('static let toolbarStyleKey = "commandem.toolbarStyle"',),
    "ToolbarChrome.swift": ('case followTheme = ""', 'if let pref = ToolbarChromeStyle(rawValue: prefRaw) { return pref }',
                            'if let raw = themeChromeStyle, let fromTheme = ToolbarChromeStyle(rawValue: raw) { return fromTheme }'),
    "SpeechPlaybackSettings.swift": ('Button("Refresh voice list") { catalogSession.refresh() }', '.disabled(!catalogSession.canRefresh)'),
    "SpeechVoiceCatalog.swift": ('var canRefresh: Bool { isLive && !catalog.isReadOnly && !catalog.isReadPending }',
                                 'session.isLive, !isReadOnly, physicalLease == nil else { return false }'),
}


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("INVALID duplicate coverage identity")
        result[key] = value
    return result


def source_declarations(root):
    try:
        current = inventory(root)
    except (OSError, ValueError) as exc:
        raise ValueError("INVALID source inventory: " + type(exc).__name__) from exc
    selected = {}
    for identity, _, _, _ in SPECS:
        kind, owner, *rest = identity.split(":")
        key = ":".join(rest[1:] if kind == "control" else rest)
        expected = {"kind": kind, "key": key, "source": UI + owner + ".swift"}
        if kind == "control":
            expected["type"] = rest[0]
        else:
            expected.update(storage="ThemePrefs.toolbarStyleKey", initializer='""')
        if current.get(identity) != expected:
            raise ValueError("INVALID requested source declaration drift: " + identity)
        selected[identity] = expected
    for name, markers in HANDLER_MARKERS.items():
        try:
            text = (root / UI / name).read_text()
        except OSError as exc:
            raise ValueError("INVALID reviewed source unavailable: " + name) from exc
        if any(marker not in text for marker in markers):
            raise ValueError("INVALID reviewed handler markers changed: " + name)
    return selected


def addendum_errors(root):
    declarations = source_declarations(root)
    folder = root / "gallery"
    coverage = json.loads((folder / "reference-coverage.json").read_text(), object_pairs_hook=unique_object)
    if (not isinstance(coverage, dict) or type(coverage.get("schema")) is not int
            or coverage["schema"] != 1 or not isinstance(coverage.get("surfaces"), dict)):
        raise ValueError("INVALID coverage shape")
    appendix = Document((folder / "reference-preferences.html").read_text())
    index = Document((folder / "reference.html").read_text())
    for section in {spec[1] for spec in SPECS}:
        nodes = [n for n in appendix.root.walk() if n.attrs.get("id") == section]
        if len(nodes) != 1 or nodes[0].tag != "h2":
            raise ValueError("INVALID existing appendix owning section: " + section)
    errors = []
    for identity, section, anchor, boundary in SPECS:
        declaration = declarations[identity]
        target = "reference-preferences.html#" + anchor
        expected = {"evidence": declaration, "target": target}
        if coverage["surfaces"].get(identity) != expected:
            errors.append("declaration mapping missing or changed: " + identity)
        scope = scope_for_id(appendix, section)
        rows = [n for n in scope.walk("tr") if n.attrs.get("data-settings-declaration") == identity] if scope else []
        if len(rows) != 1:
            errors.append("owning declaration row missing or duplicated: " + identity)
        else:
            row = rows[0]
            label = next(row.walk("th"), None)
            code = next(row.walk("code"), None)
            # Preference rows use the handbook-wide "storage → initializer" form
            # (test_615 binds every preference row to it).
            declared_code = (declaration["type"] + " label" if declaration["kind"] == "control"
                             else declaration["storage"] + " → " + declaration["initializer"])
            if (row.attrs.get("id") != anchor or label is None or normalized(label.text()) != declaration["key"]
                    or code is None or normalized(code.text()) != declared_code
                    or boundary not in normalized(row.text())
                    or any(word not in normalized(row.text()) for word in PROVENANCE)):
                errors.append("owning declaration row evidence changed: " + identity)
        indexed = [n for n in index.root.walk("li") if n.attrs.get("data-settings-declaration") == identity]
        if len(indexed) != 1:
            errors.append("typed declaration search row missing or duplicated: " + identity)
        else:
            row = indexed[0]
            link = next(row.walk("a"), None)
            if ("data-reference-row" not in row.attrs or row.attrs.get("data-kind") != declaration["kind"]
                    or link is None or local_ref(link.attrs.get("href", "")) != target
                    or normalized(link.text()) != declaration["key"]):
                errors.append("typed declaration search evidence changed: " + identity)
    return errors


def numeric_context_errors(root):
    # Derive the numbers from the same current-source inventory, rather than
    # making hard-coded prose totals certify one another. Validate the seven
    # reviewed declarations first: drift must remain INVALID.
    source_declarations(root)
    current = inventory(root)
    counts = Counter(value["kind"] for value in current.values())
    document = Document((root / "gallery/reference.html").read_text())
    errors = []
    for label, kind in (("Static controls", "control"), ("Source defaults", "preference")):
        values = [normalized(node.text()) for node in document.root.walk("summary")
                  if re.fullmatch(re.escape(label) + r" \(\d+\)", normalized(node.text()))]
        if values != [f"{label} ({counts[kind]})"]:
            errors.append("source-derived count changed: " + label)
    coverage = scope_for_id(document, "coverage")
    if coverage is None:
        raise ValueError("INVALID existing coverage scope")
    text = normalized(coverage.text())
    for label, pattern, expected in (
            ("app total", r"\b(\d+) declared app surfaces\b", len(current)),
            ("coverage controls", r"\b(\d+) static control labels\b", counts["control"]),
            ("coverage defaults", r"\b(\d+) stored-preference initializers\b", counts["preference"])):
        if re.findall(pattern, text) != [str(expected)]:
            errors.append("source-derived count changed: " + label)
    return errors


class SettingsDeclarationAddendum697Tests(unittest.TestCase):
    def test_seven_current_declarations_have_owning_rows_mappings_and_search(self):
        self.assertEqual(addendum_errors(ROOT), [])

    def test_five_numeric_contexts_match_current_source_inventory(self):
        self.assertEqual(numeric_context_errors(ROOT), [])

    def test_each_of_five_count_mutants_is_detected(self):
        self.assertEqual(numeric_context_errors(ROOT), [], "INVALID numeric mutant setup")
        current = inventory(ROOT)
        counts = Counter(value["kind"] for value in current.values())
        for label, phrase, value in (
                ("Static controls", "Static controls ({})", counts["control"]),
                ("Source defaults", "Source defaults ({})", counts["preference"]),
                ("app total", "{} declared app surfaces", len(current)),
                ("coverage controls", "{} static control labels", counts["control"]),
                ("coverage defaults", "{} stored-preference initializers", counts["preference"])):
            with self.subTest(context=label):
                root = self.fixture()
                path = root / "gallery/reference.html"
                text = path.read_text()
                old, changed = phrase.format(value), phrase.format(value + 1)
                self.assertEqual(text.count(old), 1)
                path.write_text(text.replace(old, changed, 1))
                self.assertEqual(numeric_context_errors(root), ["source-derived count changed: " + label])

    def fixture(self):
        temp = tempfile.TemporaryDirectory(prefix="commandem697-declarations-")
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        for name in SOURCES + tuple(UI + name for name in EXTRA_SOURCES):
            target = root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, target)
        (root / "gallery").mkdir()
        for name in ("reference-preferences.html", "reference.html", "reference-coverage.json"):
            shutil.copyfile(ROOT / "gallery" / name, root / "gallery" / name)
        return root

    def test_non_owned_entries_and_global_metadata_track_current_source(self):
        # The 2026-10-11 baseline digest was a frozen snapshot of 320 entries;
        # any reviewed source change (renamed controls, new panes) legitimately
        # moves it, so it was replaced by the current equivalent: every other
        # mapping must equal the live source inventory, and the global stamp must
        # equal the handbook review manifest (verify_reference enforces the same).
        contract = json.loads((ROOT / "gallery/reference-coverage.json").read_text(), object_pairs_hook=unique_object)
        review = json.loads((ROOT / "gallery/docs-review.json").read_text())
        self.assertEqual({k: v for k, v in contract.items() if k != "surfaces"},
                         {"schema": 1, "reviewed": review["reviewed"], "source": review["source"]})
        others = {k: v["evidence"] for k, v in contract["surfaces"].items() if k not in OWNED}
        live = {k: v for k, v in inventory(ROOT).items() if k not in OWNED}
        self.assertEqual(others, live)
        self.assertEqual(len(contract["surfaces"]) - len(others), len(OWNED))

    def matched_fixture(self):
        self.assertEqual(addendum_errors(ROOT), [], "INVALID negative setup: source not reconciled")
        return self.fixture()

    def test_each_of_21_mapping_appendix_search_omissions_is_detected(self):
        for identity, _, _, _ in SPECS:
            for layer in ("mapping", "appendix", "search"):
                with self.subTest(identity=identity, layer=layer):
                    root = self.matched_fixture()
                    if layer == "mapping":
                        path = root / "gallery/reference-coverage.json"
                        contract = json.loads(path.read_text())
                        del contract["surfaces"][identity]
                        path.write_text(json.dumps(contract))
                        expected = "declaration mapping missing or changed: "
                    else:
                        page, tag = ("reference-preferences.html", "tr") if layer == "appendix" else ("reference.html", "li")
                        path = root / "gallery" / page
                        text = path.read_text()
                        pattern = r'<' + tag + r'\b(?=[^>]*data-settings-declaration="' + re.escape(html.escape(identity)) + r'")[^>]*>.*?</' + tag + '>'
                        text, count = re.subn(pattern, "", text, flags=re.S)
                        self.assertEqual(count, 1)
                        path.write_text(text)
                        expected = "owning declaration row missing or duplicated: " if layer == "appendix" else "typed declaration search row missing or duplicated: "
                    self.assertIn(expected + identity, addendum_errors(root))

    def test_wrong_evidence_or_nonowning_copies_are_detected(self):
        for mode in ("misroute", "wrong-kind", "wrong-type", "changed-label", "changed-storage", "changed-default", "missing-provenance", "footer-copy", "non-table-tag"):
            with self.subTest(mode=mode):
                root = self.matched_fixture()
                spec = SPECS[5] if mode in ("changed-storage", "changed-default") else SPECS[0]
                identity, _, anchor, _ = spec
                search = mode in ("misroute", "wrong-kind")
                path = root / "gallery" / ("reference.html" if search else "reference-preferences.html")
                text = path.read_text()
                tag = "li" if search else "tr"
                pattern = r'<' + tag + r'\b(?=[^>]*data-settings-declaration="' + re.escape(html.escape(identity)) + r'")[^>]*>.*?</' + tag + '>'
                found = re.findall(pattern, text, re.S)
                self.assertEqual(len(found), 1)
                row = found[0]
                if mode == "misroute":
                    changed = row.replace("#" + anchor, "#scope")
                elif mode == "wrong-kind":
                    changed = row.replace('data-kind="control"', 'data-kind="preference"')
                elif mode == "changed-label":
                    changed = row.replace("When a chat turn would demote", "Different label")
                elif mode == "wrong-type":
                    changed = row.replace("Picker label", "Button label")
                elif mode == "changed-storage":
                    changed = row.replace("<code>ThemePrefs.toolbarStyleKey", "<code>other.key", 1)
                elif mode == "changed-default":
                    changed = row.replace(html.escape('ThemePrefs.toolbarStyleKey → ""'), "Different source default")
                elif mode == "missing-provenance":
                    changed = row.replace("not runtime certification", "")
                elif mode == "footer-copy":
                    changed = ""
                else:
                    changed = row.replace("<tr ", "<div ", 1).replace("</tr>", "</div>")
                self.assertNotEqual(changed, row)
                text = text.replace(row, changed, 1)
                if mode == "footer-copy":
                    text += row
                path.write_text(text)
                self.assertTrue(any(identity in error for error in addendum_errors(root)))

    def test_each_of_seven_search_misroutes_is_detected(self):
        for identity, _, anchor, _ in SPECS:
            with self.subTest(identity=identity):
                root = self.matched_fixture()
                path = root / "gallery/reference.html"
                text = path.read_text()
                old = "reference-preferences.html#" + anchor
                self.assertEqual(text.count(old), 1)
                path.write_text(text.replace(old, "reference-preferences.html#reading", 1))
                self.assertEqual(addendum_errors(root), ["typed declaration search evidence changed: " + identity])

    def test_source_and_manifest_drift_is_invalid_not_empty_clean(self):
        for mode in ("source-label", "source-initializer", "missing-source", "malformed-coverage", "future-schema", "duplicate-key", "missing-owning-section"):
            with self.subTest(mode=mode):
                root = self.fixture()
                path = root / "gallery/reference-coverage.json"
                if mode == "missing-source":
                    (root / UI / "SettingsWindow.swift").unlink()
                elif mode == "missing-owning-section":
                    page = root / "gallery/reference-preferences.html"
                    page.write_text(page.read_text().replace('id="rolessettings"', 'id="unsupported-roles"'))
                elif mode.startswith("source-"):
                    source = root / UI / "SettingsWindow.swift"
                    old, new = ('Picker("Toolbar style"', 'Picker("Changed toolbar label"') if mode == "source-label" else ('private var toolbarStyleRaw = ""', 'private var toolbarStyleRaw = "glass"')
                    text = source.read_text()
                    self.assertEqual(text.count(old), 1)
                    source.write_text(text.replace(old, new, 1))
                elif mode == "malformed-coverage":
                    path.write_text("{not-json")
                elif mode == "duplicate-key":
                    path.write_text('{"schema":1,"schema":1,"surfaces":{}}')
                else:
                    contract = json.loads(path.read_text())
                    contract["schema"] = 2
                    path.write_text(json.dumps(contract))
                with self.assertRaises(ValueError):
                    addendum_errors(root)


if __name__ == "__main__":
    unittest.main()
