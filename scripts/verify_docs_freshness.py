#!/usr/bin/env python3
"""Fail closed when handbook review evidence is missing, stale or changed.

This is a review reminder, not a semantic correctness claim. There is no
automatic restamping: a maintainer must review the affected contracts, update
the handbook and its manifest, and rerun the CLI/browser checks.
"""
from datetime import date
from hashlib import sha256
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import subprocess
import sys
from site_content import CONTENT_PAGES
from reference_inventory import SOURCES

ROOT = Path(__file__).resolve().parent.parent
CONTRACTS = tuple(dict.fromkeys((
    "Makefile",
    "scripts/verify_site_package.py",
    "menubar/build.sh",
    "cmd/commandem/account.go",
    "cmd/commandem/model.go",
    "internal/agents/antigravity.go",
    "docs/antigravity-adapter-assessment.md",
    "cmd/commandem/agents.go",
    "cmd/commandem/cobracmd.go",
    "cmd/commandem/new.go",
    "internal/recipe/recipe.go",
    "internal/recipe/builtin/workspace-documents.md",
    "internal/recipe/builtin/workspace-simple.md",
    "internal/recipe/builtin/workspace-blank.md",
    "menubar/Sources/CommandemMenuBar/GuidedNewDialog.swift",
    "cmd/commandem/board.go",
    "cmd/commandem/observe.go",
    "cmd/commandem/replay.go",
    "cmd/commandem/trace.go",
    "internal/providertrace/trace.go",
    "internal/providertrace/codex.go",
    "internal/providertrace/gemini.go",
    "internal/sources/gemini/archive.go",
    "cmd/commandem/manifest.go",
    "cmd/commandem/roadmap.go",
    "cmd/commandem/roadmapsync.go",
    "cmd/commandem/roadmapsync_unix.go",
    "cmd/commandem/roadmapsync_mission_stamp.go",
    "cmd/commandem/planning_sync_task.go",
    "cmd/commandem/planning_sync.go",
    "cmd/commandem/planning_sync_mission.go",
    "internal/planningsync/roadmapsource/mission.go",
    "internal/planningsync/contract.go",
    "internal/registry/task_ids.go",
    "cmd/commandem/gate.go",
    "cmd/commandem/sessions.go",
    "cmd/commandem/context_inspect.go",
    "cmd/commandem/chatsearch.go",
    "cmd/commandem/agentq.go",
    "cmd/commandem/workspace.go",
    "cmd/commandem/workbench.go",
    "cmd/commandem/prefs.go",
    "cmd/commandem/metrics.go",
    "internal/messagehistory/history.go",
    "cmd/commandem/autopilot.go",
    "cmd/commandem/usagefleet.go",
    "internal/providerparity/baseline.go",
    "docs/impossiblebench-codex-replication-2026-09-19.md",
    "docs/swebench-codex-scoring-audit.md",
    "cmd/commandem/comment.go",
    "cmd/commandem/comments.go",
    "cmd/commandem/notes.go",
    "cmd/commandem/notes_private_unix.go",
    "cmd/commandem/notes_private_windows.go",
    "cmd/commandem/roles.go",
    "cmd/commandem/transition.go",
    "internal/collabsync/delivery_retry.go",
    "menubar/Sources/CommandemMenuBar/ProjectSavedViews.swift",
    "menubar/Sources/CommandemMenuBar/SettingsWindow.swift",
    "menubar/Sources/CommandemMenuBar/ProviderAccountView.swift",
    "menubar/Sources/CommandemMenuBar/AgentSetupIdentity.swift",
    "menubar/Sources/CommandemMenuBar/AgentSetupObservation.swift",
    "menubar/Sources/CommandemMenuBar/AgentSetupController.swift",
    "menubar/Sources/CommandemMenuBar/AgentSetupView.swift",
    "menubar/Sources/CommandemMenuBar/AgentSetupFirstChatCard.swift",
    "menubar/Sources/CommandemMenuBar/CommandemApp.swift",
    "menubar/Sources/CommandemMenuBar/ChatTabs.swift",
    "menubar/Sources/CommandemMenuBar/CloseTabShortcut.swift",
    "menubar/Sources/CommandemMenuBar/DesktopGestures.swift",
    "menubar/Package.swift",
    "menubar/GestureSupport/Package.swift",
    "menubar/GestureSupport/manifest.json",
    "menubar/GestureSupport/Sources/GestureSupport/StrokeCapture.swift",
    "menubar/GestureSupport/Sources/GestureSupport/BindingTable.swift",
    "menubar/GestureSupport/Sources/GestureRecording/StrokeRecordingView.swift",
    "menubar/Sources/CommandemMenuBar/DesktopGestureSettings.swift",
    "menubar/Sources/GestureContract/GestureTypes.swift",
    "menubar/Sources/GestureContract/DirectionalGestureRecognizer.swift",
    "menubar/Sources/GestureContract/GestureDragSequenceRecognizer.swift",
    "menubar/Sources/GestureContract/GestureBindingResolver.swift",
    "menubar/Sources/GestureContract/GestureVisualRing.swift",
    "menubar/Sources/CommandemMenuBar/GestureBindingSettings.swift",
    "menubar/Sources/CommandemMenuBar/GestureBindingSettingsModel.swift",
    "menubar/Sources/CommandemMenuBar/ChatAutoScrollPrefs.swift",
    "menubar/Sources/CommandemMenuBar/ChatStylePreset.swift",
    "menubar/Sources/CommandemMenuBar/ChatPrefs.swift",
    "menubar/Sources/CommandemMenuBar/AppKitTranscript.swift",
    "menubar/Sources/CommandemMenuBar/CommandemChatPane.swift",
    "menubar/Sources/CommandemMenuBar/ComposerRecallHistory.swift",
    "menubar/Sources/CommandemMenuBar/ChatComposerViews.swift",
    "menubar/Sources/CommandemMenuBar/CommandemChat.swift",
    "menubar/Sources/CommandemMenuBar/FindShortcut.swift",
    "menubar/Sources/CommandemMenuBar/PaneFindTarget.swift",
    "menubar/Sources/CommandemMenuBar/PaneFilterBar.swift",
    "menubar/Sources/CommandemMenuBar/PaneTextDocument.swift",
    "menubar/Sources/CommandemMenuBar/CommandemFiles.swift",
    "menubar/Sources/CommandemMenuBar/CommandemPanes.swift",
    "menubar/Sources/CommandemMenuBar/NotesPane.swift",
    "menubar/Sources/CommandemMenuBar/BoardPaneView.swift",
    "menubar/Sources/CommandemMenuBar/MessagingHistory.swift",
    "menubar/Sources/CommandemMenuBar/PinnedLinksPane.swift",
    "menubar/Sources/CommandemMenuBar/PinnedLinksFind.swift",
    "menubar/Sources/CommandemMenuBar/CommandemDiff.swift",
    "menubar/Sources/CommandemMenuBar/DiffPaneFind.swift",
    "menubar/Sources/CommandemMenuBar/DiffLens.swift",
    "menubar/Sources/CommandemMenuBar/RoadmapView.swift",
    "menubar/Sources/CommandemMenuBar/ChatResumeLatest.swift",
    "menubar/Sources/CommandemMenuBar/DeferredMenu.swift",
    "menubar/Sources/CommandemMenuBar/ChatTranscriptViews.swift",
    "menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift",
    "menubar/Sources/CommandemMenuBar/ChatHistoryViewport.swift",
    "menubar/Sources/CommandemMenuBar/ChatHistoryPresentation.swift",
    "menubar/Sources/CommandemMenuBar/HistoryReadingWindow.swift",
    "menubar/Sources/CommandemMenuBar/StreamingTail.swift",
    "menubar/Sources/CommandemMenuBar/AgentModelPreferences.swift",
    "menubar/Sources/CommandemMenuBar/AgentPersonaSettings.swift",
    "menubar/Sources/CommandemMenuBar/NotificationPreferences.swift",
    "menubar/Sources/CommandemMenuBar/NotificationCenterView.swift",
    "menubar/Sources/CommandemMenuBar/CollaborationSavedDestinations.swift",
    "menubar/Sources/CollaborationSyncContract/CollaborationRecoveryContract.swift",
    "menubar/Sources/CollaborationSyncContract/CollaborationSyncContract.swift",
    "menubar/Sources/CommandemMenuBar/CollaborationAdaptersPanel.swift",
    "menubar/Sources/CommandemMenuBar/CollaborationHealthEvidence.swift",
    "menubar/Sources/CommandemMenuBar/CollaborationRecoveryInbox.swift",
    "cmd/commandem/collaboration_sync.go",
    "cmd/commandem/collaboration_recovery_inbox.go",
    "internal/collabsync/surface.go",
    "internal/collabsync/recovery_inbox.go",
    "menubar/Sources/CommandemMenuBar/LocalCommentsThread.swift",
    "menubar/Sources/CommandemMenuBar/SecondaryPanePreview.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsRegion.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsText.swift",
    "menubar/Sources/CommandemMenuBar/ProjectRoadmapCompanion.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsSessions.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsVisibilityProbe.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsReader.swift",
    "menubar/Sources/CommandemMenuBar/ProjectNewsTransport.swift",
    # Existing-capability context menu descriptors and their actual UI owners.
    "menubar/Sources/CommandemMenuBar/ChatAppearanceMenu.swift",
    "menubar/Sources/CommandemMenuBar/ChatHistoryContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/ChatMessageMenu.swift",
    "menubar/Sources/CommandemMenuBar/ChatTabBarAppKit.swift",
    "menubar/Sources/CommandemMenuBar/ChatTabContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/ChromeContextMenus.swift",
    "menubar/Sources/CommandemMenuBar/CodeContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/CommandemSearch.swift",
    "menubar/Sources/CommandemMenuBar/ComposerAttachmentContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/ComposerAttachmentDraftState.swift",
    "menubar/Sources/CommandemMenuBar/ComposerAttachmentPresentation.swift",
    "menubar/Sources/CommandemMenuBar/ComposerContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/ComposerField.swift",
    "menubar/Sources/CommandemMenuBar/ComposerPendingImageChips.swift",
    "menubar/Sources/CommandemMenuBar/ContextMenuActions.swift",
    "menubar/Sources/CommandemMenuBar/DecoratedDoc.swift",
    "menubar/Sources/CommandemMenuBar/DictationContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/DiffDoc.swift",
    "menubar/Sources/CommandemMenuBar/FileContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/InboxView.swift",
    "menubar/Sources/CommandemMenuBar/MarkdownText.swift",
    "menubar/Sources/CommandemMenuBar/SessionContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/SidebarFileBrowser.swift",
    "menubar/Sources/CommandemMenuBar/TerminalContextMenu.swift",
    "menubar/Sources/CommandemMenuBar/TerminalPane.swift",
    "menubar/Sources/CommandemMenuBar/TranscriptImage.swift",
    "menubar/Sources/CommandemMenuBar/VoiceInput.swift",
    # Saved-history paging, startup, bounded details and source continuation.
    "menubar/Sources/CommandemMenuBar/ChatStartupHistory.swift",
    "menubar/Sources/CommandemMenuBar/ChatSavedHistoryControls.swift",
    "menubar/Sources/CommandemMenuBar/SavedHistoryReadingUnits.swift",
    "menubar/Sources/CommandemMenuBar/SavedToolDetails.swift",
    "menubar/Sources/CommandemMenuBar/HistoryPageWire.swift",
    "menubar/Sources/CommandemMenuBar/HistoryPageFetch.swift",
    "internal/agents/claudehistorypage.go",
    "internal/agents/codexhistorypage.go",
    # Explicit checked-chat workspaces and evidence.
    "cmd/commandem/chat_checks.go",
    "internal/chatchecks/scope.go",
    "internal/chatchecks/check.go",
    "internal/chatchecks/summary.go",
    "menubar/Sources/CommandemMenuBar/ChatChecksPane.swift",
    "menubar/Sources/CommandemMenuBar/ChatCheckScopePrefs.swift",
    # Persistent project and fleet terminal lifecycle.
    "menubar/Sources/CommandemMenuBar/SeededDemoWorkspace.swift",
    "cmd/commandem/terminal_sessions.go",
    "internal/terminals/terminal.go",
    "internal/terminals/owner_unix.go",
    "menubar/Sources/CommandemMenuBar/PersistentTerminal.swift",
    # Credential-reference recording and current enforcement limitation.
    "cmd/commandem/credential_routes.go",
    "internal/credentialroute/router.go",
    "internal/credentialroute/backend.go",
    "menubar/Sources/CommandemMenuBar/CredentialRoutesPane.swift",
    # Optional watermark-hook human arming, coverage and recovery.
    "cmd/commandem/watermarkhooks.go",
    "internal/watermarkhook/watermarkhook.go",
    "internal/watermarkhook/driver.go",
    "internal/watermarkhook/runner_darwin.go",
    "internal/agents/watermarkspawn.go",
    "menubar/Sources/CommandemMenuBar/ProjectPropertiesSheet.swift",
    "menubar/Sources/CommandemMenuBar/WatermarkHookSettings.swift",
    "menubar/Sources/CommandemMenuBar/WatermarkHookSettingsModel.swift",
    # Agent installation and catalog-derived model labels.
    "cmd/commandem/setup_agents.go",
    "internal/agentinstall/catalog.go",
    "internal/agentinstall/install.go",
    "menubar/Sources/CommandemMenuBar/AgentInstallSettingsPane.swift",
    "menubar/Sources/CommandemMenuBar/AgentInstallWizard.swift",
    "menubar/Sources/CommandemMenuBar/ClaudeModelCatalog.swift",
    "internal/sources/claude/models.go",
    # Plan activity and display-only Codex price estimates.
    "cmd/commandem/plan.go",
    "menubar/Sources/CommandemMenuBar/CommandemRoadmapBoard.swift",
    "menubar/Sources/CommandemMenuBar/RoadmapBoardView.swift",
    "menubar/Sources/CommandemMenuBar/ActiveNowSection.swift",
    "menubar/Sources/CommandemMenuBar/RoadmapSortMenu.swift",
    "internal/codexprice/codexprice.go",
    # Permanent tab names and exact-session mounted named-note starts.
    "menubar/Sources/CommandemMenuBar/ChatTabNames.swift",
    "menubar/Sources/CommandemMenuBar/ChatTabNameRegistration.swift",
    "menubar/Sources/CommandemMenuBar/OpenChatTabMounts.swift",
    "menubar/Sources/CommandemMenuBar/OpenChatTabPresence.swift",
    "menubar/Sources/CommandemMenuBar/MountedNamedAnnounceStart.swift",
    "menubar/Sources/CommandemMenuBar/NamedAnnounceWatch.swift",
    "menubar/Sources/CommandemMenuBar/NamedAnnounceStore.swift",
    "contract/Package.swift",
    "contract/gen/swift/ProjectNews.g.swift",
    "contract/gen/swift/ProjectNewsUnavailable.g.swift",
) + SOURCES + ("cmd/commandem/man.go",)))
ARTICLE_PAGES = ("journal-five-weeks", "journal-verification", "journal-experiments", "journal-continuity", "journal-architecture")
REVIEW_FILES = ("scripts/site_styles.py", "scripts/site_screenshots.py", "scripts/build-gallery.py", "gallery/_headers", "functions/api/registry/[[path]].js", "gallery/docs.html", "gallery/journal.json", "gallery/content.css", "gallery/content.js",
                "scripts/test_verify_site_package.py",
                "gallery/site.css", "gallery/site.js", "gallery/reference.js",
                "gallery/reference-coverage.json", "gallery/reference-cli.json",
                "scripts/reference_inventory.py", "scripts/verify_reference.py",
                "scripts/reference_quality.py") + tuple(
    "gallery/" + slug + ".html" for slug in CONTENT_PAGES + ARTICLE_PAGES
) + CONTRACTS
MAX_AGE_DAYS = 30
# Pages whose review date is owned by a data file that is only moved when its
# entries are re-checked (known-issues: docs/known-issues.json as_of). They may
# carry an older date than the manifest, never a newer one, and never past the
# 30-day window. Source and release must still match the manifest.
DATA_DATED_PAGES = ("known-issues",)


class Metadata(HTMLParser):
    def __init__(self):
        super().__init__()
        self.values = {}
        self.duplicates = set()

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        name = values.get("name", "")
        if tag == "meta" and name.startswith(("commandem-docs-", "commandem-content-")):
            if name in self.values:
                self.duplicates.add(name)
            self.values[name] = values.get("content", "")


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate manifest key: " + key)
        result[key] = value
    return result


def freshness_errors(root, today):
    errors = []
    try:
        manifest = json.loads((root / "gallery/docs-review.json").read_text(),
                              object_pairs_hook=unique_object)
        if not isinstance(manifest, dict) or set(manifest) != {"schema", "reviewed", "source", "release", "sha256"}:
            raise ValueError("unexpected review manifest fields")
        if type(manifest["schema"]) is not int or manifest["schema"] != 1:
            raise ValueError("unsupported review manifest schema")
        if not isinstance(manifest["source"], str) or not re.fullmatch(r"[0-9a-f]{8,40}", manifest["source"]):
            raise ValueError("invalid reviewed source commit")
        if not isinstance(manifest["release"], str) or not manifest["release"].strip():
            raise ValueError("missing reviewed release label")
        reviewed = date.fromisoformat(manifest["reviewed"])
        age = (today - reviewed).days
        if age < 0 or age > MAX_AGE_DAYS:
            errors.append(f"handbook review age is {age} days; required 0..{MAX_AGE_DAYS}")
        hashes = manifest["sha256"]
        if not isinstance(hashes, dict) or set(hashes) != set(REVIEW_FILES):
            raise ValueError("review coverage differs from the required handbook contracts")
        for path in REVIEW_FILES:
            digest = hashes[path]
            if not isinstance(digest, str) or not re.fullmatch(r"[0-9a-f]{64}", digest):
                raise ValueError("invalid digest for " + path)
            if sha256((root / path).read_bytes()).hexdigest() != digest:
                errors.append("reviewed file changed: " + path)
        metadata = Metadata()
        metadata.feed((root / "gallery/docs.html").read_text())
        if metadata.duplicates:
            errors.append("duplicate handbook review metadata")
        for field in ("reviewed", "source", "release"):
            if metadata.values.get("commandem-docs-" + field) != manifest[field]:
                errors.append("handbook metadata differs from review manifest: " + field)
        for slug in CONTENT_PAGES + ARTICLE_PAGES:
            page = Metadata()
            page.feed((root / "gallery" / (slug + ".html")).read_text())
            if page.duplicates:
                errors.append("duplicate content metadata: " + slug)
            for field in ("reviewed", "source", "release"):
                found = page.values.get("commandem-content-" + field)
                if field == "reviewed" and slug in DATA_DATED_PAGES:
                    try:
                        own = date.fromisoformat(found)
                    except (TypeError, ValueError):
                        errors.append("content metadata differs from review manifest: " + slug + "/" + field)
                        continue
                    if own > reviewed:
                        errors.append("content metadata date is newer than the review: " + slug)
                    elif (today - own).days > MAX_AGE_DAYS:
                        errors.append("content metadata date is older than 30 days: " + slug)
                    continue
                if found != manifest[field]:
                    errors.append("content metadata differs from review manifest: " + slug + "/" + field)
        return errors, manifest
    except (OSError, ValueError, TypeError, KeyError) as exc:
        return ["invalid handbook review evidence: " + str(exc)], None


def source_errors(root, manifest):
    """Prove the claimed source actually contains the pinned code contracts."""
    errors = []
    try:
        subprocess.run(["git", "merge-base", "--is-ancestor", manifest["source"], "HEAD"],
                       cwd=root, check=True, capture_output=True)
        for path in CONTRACTS:
            result = subprocess.run(["git", "show", manifest["source"] + ":" + path],
                                    cwd=root, check=True, capture_output=True)
            if sha256(result.stdout).hexdigest() != manifest["sha256"][path]:
                errors.append("reviewed source does not contain pinned contract: " + path)
    except (OSError, subprocess.CalledProcessError):
        errors.append("reviewed source is unavailable or is not an ancestor; run this release gate in the repository")
    return errors


def main():
    errors, manifest = freshness_errors(ROOT, date.today())
    if manifest is not None:
        errors.extend(source_errors(ROOT, manifest))
    if errors:
        print("handbook freshness check failed:", file=sys.stderr)
        for error in errors:
            print("- " + error, file=sys.stderr)
        print("Review changed contracts and examples before updating docs-review.json; do not auto-restamp.", file=sys.stderr)
        return 1
    print(f"handbook freshness passed: {manifest['release']}, source {manifest['source']}, reviewed {manifest['reviewed']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
