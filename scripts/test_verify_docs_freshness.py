#!/usr/bin/env python3
"""Hermetic fail-closed freshness fixtures. No provider calls or installs."""
from datetime import date, timedelta
from hashlib import sha256
import json
import re
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import verify_docs_freshness as checker


class FreshnessTests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)
        self.root = Path(self.folder.name)
        self.today = date(2026, 10, 3)
        for path in checker.REVIEW_FILES:
            file = self.root / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text("fixture contract\n")
        for slug in checker.CONTENT_PAGES + checker.ARTICLE_PAGES:
            (self.root / "gallery" / (slug + ".html")).write_text(
                '<meta name="commandem-content-reviewed" content="2026-10-03">'
                '<meta name="commandem-content-source" content="12345678">'
                '<meta name="commandem-content-release" content="pre-release">')
        (self.root / "gallery/docs.html").write_text(
            '<meta name="commandem-docs-reviewed" content="2026-10-03">'
            '<meta name="commandem-docs-source" content="12345678">'
            '<meta name="commandem-docs-release" content="pre-release">')
        self.manifest = {"schema": 1, "reviewed": "2026-10-03", "source": "12345678", "release": "pre-release",
                         "sha256": {p: sha256((self.root / p).read_bytes()).hexdigest() for p in checker.REVIEW_FILES}}
        self.save()

    def save(self):
        (self.root / "gallery/docs-review.json").write_text(json.dumps(self.manifest))

    def errors(self, today=None):
        return checker.freshness_errors(self.root, today or self.today)[0]

    def test_fresh_and_boundary(self):
        self.assertEqual(self.errors(), [])
        self.assertEqual(self.errors(self.today + timedelta(days=30)), [])
        self.assertTrue(self.errors(self.today + timedelta(days=31)))
        self.assertTrue(self.errors(self.today - timedelta(days=1)))

    def test_data_dated_page_keeps_its_own_older_review_date(self):
        # known-issues takes its date from docs/known-issues.json as_of, which
        # is only moved when the entries are re-checked. An older, in-window
        # date is allowed there and nowhere else; a future or expired one is not.
        def stamp(slug, days_ago):
            path = "gallery/" + slug + ".html"
            page = self.root / path
            day = (self.today - timedelta(days=days_ago)).isoformat()
            page.write_text(re.sub(r'(commandem-content-reviewed" content=")[^"]*', r"\g<1>" + day, page.read_text()))
            self.manifest["sha256"][path] = sha256(page.read_bytes()).hexdigest()
            self.save()
        stamp("known-issues", 3)
        self.assertEqual(self.errors(), [])
        stamp("known-issues", -1)
        self.assertIn("content metadata date is newer than the review: known-issues", self.errors())
        stamp("known-issues", 31)
        self.assertIn("content metadata date is older than 30 days: known-issues", self.errors())
        stamp("known-issues", 0)
        stamp("reference", 3)
        self.assertIn("content metadata differs from review manifest: reference/reviewed", self.errors())

    def test_each_contract_and_content_change_requires_review(self):
        for path in checker.REVIEW_FILES:
            with self.subTest(path=path):
                file = self.root / path
                original = file.read_bytes()
                file.write_bytes(original + b"changed")
                self.assertIn("reviewed file changed: " + path, self.errors())
                file.write_bytes(original)

    def test_owned_product_helpers_remain_reviewed_contracts(self):
        for path in (
            "scripts/verify_site_package.py",
            "cmd/commandem/model.go",
            "internal/agents/antigravity.go",
            "docs/antigravity-adapter-assessment.md",
            "menubar/GestureSupport/manifest.json",
            "menubar/GestureSupport/Sources/GestureSupport/StrokeCapture.swift",
            "menubar/GestureSupport/Sources/GestureSupport/BindingTable.swift",
            "menubar/GestureSupport/Sources/GestureRecording/StrokeRecordingView.swift",
            "menubar/Sources/CommandemMenuBar/DesktopGestureSettings.swift",
            "menubar/Sources/CommandemMenuBar/GestureBindingSettings.swift",
            "menubar/Sources/CommandemMenuBar/GestureBindingSettingsModel.swift",
            "cmd/commandem/notes_private_unix.go",
            "cmd/commandem/notes_private_windows.go",
            "cmd/commandem/planning_sync_task.go",
            "cmd/commandem/planning_sync.go",
            "cmd/commandem/planning_sync_mission.go",
            "internal/planningsync/roadmapsource/mission.go",
            "internal/planningsync/contract.go",
            "internal/registry/task_ids.go",
            "menubar/Sources/CommandemMenuBar/CollaborationSavedDestinations.swift",
            "menubar/Sources/CollaborationSyncContract/CollaborationRecoveryContract.swift",
            "menubar/Sources/CollaborationSyncContract/CollaborationSyncContract.swift",
            "menubar/Sources/CommandemMenuBar/CollaborationAdaptersPanel.swift",
            "menubar/Sources/CommandemMenuBar/LocalCommentsThread.swift",
            "menubar/Sources/CommandemMenuBar/SecondaryPanePreview.swift",
            "menubar/Sources/CommandemMenuBar/ProviderAccountView.swift",
            "menubar/Sources/CommandemMenuBar/AgentSetupIdentity.swift",
            "menubar/Sources/CommandemMenuBar/AgentSetupObservation.swift",
            "menubar/Sources/CommandemMenuBar/AgentSetupController.swift",
            "menubar/Sources/CommandemMenuBar/AgentSetupView.swift",
            "menubar/Sources/CommandemMenuBar/AgentSetupFirstChatCard.swift",
        ):
            with self.subTest(path=path):
                self.assertEqual(checker.CONTRACTS.count(path), 1)
                self.assertIn(path, checker.REVIEW_FILES)

    def test_codex_archive_trace_inputs_remain_reviewed_contracts(self):
        for path in ("cmd/commandem/trace.go",
                     "internal/providertrace/trace.go",
                     "internal/providertrace/codex.go"):
            with self.subTest(path=path):
                self.assertEqual(checker.CONTRACTS.count(path), 1,
                                 "owned archive Trace inputs must require handbook review")
                self.assertIn(path, checker.REVIEW_FILES)

    def test_both_private_notes_platform_contracts_are_reviewed(self):
        for path in ("cmd/commandem/notes_private_unix.go",
                     "cmd/commandem/notes_private_windows.go"):
            with self.subTest(path=path):
                self.assertEqual(checker.CONTRACTS.count(path), 1,
                                 "private-notes platform implementation must be pinned")
                self.assertIn(path, checker.REVIEW_FILES)

    def test_pane_find_and_roadmap_search_exact_production_contracts(self):
        for path in (
            'menubar/Sources/CommandemMenuBar/PaneFindTarget.swift',
            'menubar/Sources/CommandemMenuBar/PaneFilterBar.swift',
            'menubar/Sources/CommandemMenuBar/PaneTextDocument.swift',
            'menubar/Sources/CommandemMenuBar/CommandemFiles.swift',
            'menubar/Sources/CommandemMenuBar/CommandemPanes.swift',
            'menubar/Sources/CommandemMenuBar/NotesPane.swift',
            'menubar/Sources/CommandemMenuBar/BoardPaneView.swift',
            'menubar/Sources/CommandemMenuBar/MessagingHistory.swift',
            'menubar/Sources/CommandemMenuBar/PinnedLinksPane.swift',
            'menubar/Sources/CommandemMenuBar/PinnedLinksFind.swift',
            'menubar/Sources/CommandemMenuBar/CommandemDiff.swift',
            'menubar/Sources/CommandemMenuBar/DiffPaneFind.swift',
            'menubar/Sources/CommandemMenuBar/DiffLens.swift',
            'menubar/Sources/CommandemMenuBar/RoadmapView.swift',
            'menubar/Sources/CommandemMenuBar/FindShortcut.swift',
            'menubar/Sources/CommandemMenuBar/CommandemWindow.swift',
        ):
            with self.subTest(path=path):
                self.assertEqual(checker.CONTRACTS.count(path), 1,
                                 "documented pane Find/search behavior must retain its exact production contract")
                self.assertIn(path, checker.REVIEW_FILES)

    def test_pane_find_production_contract_removal_is_refused(self):
        for path in (
            'menubar/Sources/CommandemMenuBar/PaneFindTarget.swift',
            'menubar/Sources/CommandemMenuBar/PaneFilterBar.swift',
            'menubar/Sources/CommandemMenuBar/PaneTextDocument.swift',
            'menubar/Sources/CommandemMenuBar/CommandemFiles.swift',
            'menubar/Sources/CommandemMenuBar/CommandemPanes.swift',
            'menubar/Sources/CommandemMenuBar/NotesPane.swift',
            'menubar/Sources/CommandemMenuBar/BoardPaneView.swift',
            'menubar/Sources/CommandemMenuBar/MessagingHistory.swift',
            'menubar/Sources/CommandemMenuBar/PinnedLinksPane.swift',
            'menubar/Sources/CommandemMenuBar/PinnedLinksFind.swift',
            'menubar/Sources/CommandemMenuBar/CommandemDiff.swift',
            'menubar/Sources/CommandemMenuBar/DiffPaneFind.swift',
            'menubar/Sources/CommandemMenuBar/DiffLens.swift',
            'menubar/Sources/CommandemMenuBar/RoadmapView.swift',
            'menubar/Sources/CommandemMenuBar/FindShortcut.swift',
            'menubar/Sources/CommandemMenuBar/CommandemWindow.swift',
        ):
            with self.subTest(path=path):
                self.assertIn(path, checker.REVIEW_FILES)
                file = self.root / path
                original = file.read_bytes()
                file.unlink()
                try:
                    errors = self.errors()
                    self.assertTrue(any(path in error for error in errors),
                                    "missing production source must not retain a healthy review")
                finally:
                    file.write_bytes(original)

    def test_gemini_saved_archive_exact_production_contracts(self):
        for path in ("cmd/commandem/trace.go",
                     "internal/providertrace/gemini.go",
                     "internal/sources/gemini/archive.go"):
            with self.subTest(path=path):
                self.assertEqual(checker.CONTRACTS.count(path), 1,
                                 "saved Gemini call/response claims must retain their exact reader and CLI source")
                self.assertIn(path, checker.REVIEW_FILES)

    def test_gemini_saved_archive_contract_removal_is_refused(self):
        for path in ("cmd/commandem/trace.go",
                     "internal/providertrace/gemini.go",
                     "internal/sources/gemini/archive.go"):
            with self.subTest(path=path):
                self.assertIn(path, checker.REVIEW_FILES)
                file = self.root / path
                original = file.read_bytes()
                file.unlink()
                try:
                    errors = self.errors()
                    self.assertTrue(any(path in error for error in errors),
                                    "missing Gemini production source must not retain a healthy review")
                finally:
                    file.write_bytes(original)
                self.assertEqual(self.errors(), [])

    def test_gemini_saved_archive_source_disagreement_is_not_auto_accepted(self):
        paths = ("cmd/commandem/trace.go",
                 "internal/providertrace/gemini.go",
                 "internal/sources/gemini/archive.go")
        for changed in paths:
            with self.subTest(path=changed):
                def saved_source(args, **kwargs):
                    if args[1] == "merge-base":
                        return checker.subprocess.CompletedProcess(args, 0, stdout=b"")
                    path = args[-1].split(":", 1)[1]
                    body = (self.root / path).read_bytes()
                    if path == changed:
                        body += b"unreviewed saved schema"
                    return checker.subprocess.CompletedProcess(args, 0, stdout=body)
                with patch.object(checker.subprocess, "run", side_effect=saved_source):
                    self.assertEqual(checker.source_errors(self.root, self.manifest),
                                     ["reviewed source does not contain pinned contract: " + changed])

    def test_required_source_paths_exist_in_the_repository(self):
        root = Path(__file__).resolve().parent.parent
        missing = [path for path in checker.CONTRACTS if not (root / path).is_file()]
        self.assertEqual(missing, [], "renamed source contracts need explicit coverage review")

    def test_missing_and_extra_coverage_refused(self):
        self.manifest["sha256"].pop(checker.CONTRACTS[0])
        self.save()
        self.assertTrue(self.errors())
        self.manifest["sha256"]["../other"] = "a" * 64
        self.save()
        self.assertTrue(self.errors())

    def test_invalid_schema_date_hash_and_source_refused(self):
        for field, bad in (("schema", True), ("schema", 2), ("reviewed", "yesterday"),
                           ("source", "--help"), ("release", ""), ("sha256", [])):
            with self.subTest(field=field, bad=bad):
                old = self.manifest[field]
                self.manifest[field] = bad
                self.save()
                self.assertTrue(self.errors())
                self.manifest[field] = old
        self.manifest["sha256"][checker.CONTRACTS[0]] = "a"
        self.save()
        self.assertTrue(self.errors())

    def test_missing_corrupt_and_duplicate_evidence_refused(self):
        file = self.root / "gallery/docs-review.json"
        for raw in ('{', '[]', '{"schema":1,"schema":1}'):
            file.write_text(raw)
            self.assertTrue(self.errors())
        file.unlink()
        self.assertTrue(self.errors())

    def test_metadata_disagreement_and_duplicate_refused(self):
        file = self.root / "gallery/docs.html"
        file.write_text(file.read_text().replace("12345678", "87654321"))
        self.assertIn("handbook metadata differs from review manifest: source", self.errors())
        file.write_text(file.read_text() + '<meta name="commandem-docs-source" content="87654321">')
        self.assertIn("duplicate handbook review metadata", self.errors())

    def test_source_contract_disagreement_is_not_auto_accepted(self):
        with patch.object(checker.subprocess, "run") as run:
            run.return_value.stdout = b"unreviewed source"
            self.assertEqual(len(checker.source_errors(self.root, self.manifest)), len(checker.CONTRACTS))
            run.side_effect = checker.subprocess.CalledProcessError(1, ["git"])
            self.assertTrue(checker.source_errors(self.root, self.manifest))


if __name__ == "__main__":
    unittest.main()
