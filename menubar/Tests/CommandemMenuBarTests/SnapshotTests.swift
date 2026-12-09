import XCTest
@testable import CommandemMenuBar

// SnapshotTests is the UI-regression baseline: spawn the built
// app with POLARIS_SNAPSHOT=<dir> (the supported snapshot mode
// of the SnapshotDelegate already in production), then assert
// each expected PNG was produced and has nontrivial size.
//
// Subprocess invocation (rather than in-process renderAll) is
// required because NSWindow + NSHostingView + RunLoop.run need a
// fully-initialized NSApplication, which only the real
// executable provides. The xctest runner doesn't set one up.
//
// Catches three failure modes that other tests miss:
//
//   1. A SwiftUI render that crashes for a particular view.
//   2. A view that produces a blank PNG (typically a sign
//      that an ObservableObject mutated during layout and
//      SwiftUI bailed).
//   3. A new view added to ProjectDetailView's tabs but NOT
//      wired into Snapshot.renderAll's shot() list -- the
//      expected-files set below won't include it; the gap is
//      load-bearing intentional.
//
// Deliberately not pixel-comparing: macOS rendering varies
// across OS versions, retina settings, and font hinting; a
// strict pixel baseline would be brittle. Per-PNG size floor
// catches blank renders robustly.
final class SnapshotTests: XCTestCase {

    func testRenderAllProducesExpectedPNGs() throws {
        guard let bin = builtAppBinary() else {
            XCTFail("Mandatory snapshot cohort did not run: renderer binary is missing")
            return
        }
        let dir = NSTemporaryDirectory() +
            "commandem-snapshot-tests-\(UUID().uuidString)"
        try? FileManager.default.removeItem(atPath: dir)
        try FileManager.default.createDirectory(
            atPath: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(atPath: dir) }

        var env = ProcessInfo.processInfo.environment
        env["POLARIS_SNAPSHOT"] = dir
        let result = try SnapshotChildLifetime.run(executable: URL(fileURLWithPath: bin), environment: env,
            repository: URL(fileURLWithPath: packageRoot()).deletingLastPathComponent(),
            receiptURL: URL(fileURLWithPath: dir).appendingPathComponent("renderer-lifetime.json"),
            // The cohort renders ~950 PNGs. Measured alone on 2026-11-18 it took 642 s at load 9-25,
            // over the old 600 s budget, so it timed out in two consecutive full runs.
            timeout: 1500,
            // Guest batch 2026-12-08 produced no PNGs and no renderer output to
            // say why. Keep the renderer's own words for every failure below.
            outputURL: URL(fileURLWithPath: dir).appendingPathComponent("renderer.log"))
        let said = result.rendererOutputTail.isEmpty ? "(renderer wrote nothing)" : result.rendererOutputTail
        XCTAssertTrue(result.receipt.renderer_reaped, "Actual renderer wait must close before assertions")
        XCTAssertTrue(result.receipt.guardian_reaped, "Owned group identity must retire after final signals")
        XCTAssertTrue(result.receipt.owned_group_absent, "An exited renderer leader alone is insufficient")
        XCTAssertEqual(result.receipt.cleanup_status, "closed", "Unknown cleanup fails the cohort")
        XCTAssertEqual(result.receipt.outcome, "child_exit", "Renderer must finish within its owned 1500-second deadline. Renderer output tail:\n\(said)")
        XCTAssertEqual(result.watchdogStatus, 0, "Snapshot child failed: \(result.receipt.outcome)")
        XCTAssertEqual(result.receipt.renderer_returncode, 0, "Snapshot renderer must exit zero. Renderer output tail:\n\(said)")
        guard result.watchdogStatus == 0 else { return }

        // Snapshot.renderAll's shot() list, minus the composite
        // 02-window which is known to abort under the off-screen
        // NSHostingView render and is covered by 01+03+07
        // individually (see the comment in Snapshot.swift).
        var expected = [
            "23g-operation-plan-preview.png",
            "filetree-menu-light.png",
            "filetree-namebar-new-light.png",
            "filetree-namebar-rename-error-light.png",
            "filetree-menu-dark.png",
            "filetree-namebar-new-dark.png",
            "filetree-namebar-rename-error-dark.png",
            "overview-busy-1200-dark.png",
            "overview-busy-620-light.png",
            "overview-failed-sources-1200-light.png",
            "overview-failed-sources-620-dark.png",
            "overview-empty-1200-dark.png",
            "overview-old-receipts-620-light.png",
            "resizable-roadmap-full-700.png",
            "resizable-roadmap-full-1100.png",
            "resizable-roadmap-glance-700.png",
            "resizable-roadmap-glance-1100.png",
            "resizable-runner-520.png",
            "composer-00a-idle-light.png",
            "composer-00a-idle-dark.png",
            "composer-00b-long-draft.png",
            "composer-00c-running-stop.png",
            "composer-00d-reply-chips.png",
            "composer-00e-narrow-strip-compact.png",
            "composer-00f-codex-agent.png",
            "composer-00g-default-values.png",
            "composer-v2-wide.png",
            "composer-v2-360.png",
            "composer-v2-session-info.png",
            "composer-v2-model-tabs-light.png", "composer-v2-model-tabs-midnight.png",
            "composer-v2-tab-hover.png",
            "composer-refined-dark-wide.png",
            "composer-refined-light-360.png",
            "55a-compact-quota-type.png",
            "26f-agent-setup.png",
            "26g-agent-setup-first-chat.png",
            "composer-usage-clarity-wide.png",
            "composer-usage-clarity-360.png",
            "composer-usage-weekly-extremes.png",
            "composer-usage-weekly-accounts.png",
            "composer-meter-live-account-switch.png",
            "composer-meter-live-account-switch-light.png",
            "00e-planning-sync.png",
            "00m-planning-preview.png",
            "00n-planning-preview-blocked.png",
            "00d-thinking-updates.png",
            "00g-collaboration-adapters.png",
            "00aa-health-current.png",
            "00aa-health-legacy.png",
            "00aa-health-narrow.png",
            "00r-adapter-browser.png",
            "00s-adapter-browser-no-match.png",
            "00y-file-mode-browser.png",
            "00y-file-mode-search.png",
            "00y-file-mode-narrow.png",
            "00y-file-mode-detail-narrow.png",
            "00y-file-mode-unavailable.png",
            "00t-adapter-catalog-retry.png",
            "00u-adapter-catalog-disconnected.png",
            "00v-adapter-catalog-loading.png",
            "00h-matrix-bridge-feedback.png",
            "00p-matrix-feedback-narrow.png",
            "00q-matrix-feedback-guide.png",
            "00j-chat-notice-row-collapsed.png",
            "00i-project-saved-views.png",
            "00z-edit-workspace-sheet.png",
            "00j-collaboration-recovery.png",
            "00j-recovery-inbox-retry.png",
            "00j-recovery-inbox-conflict.png",
            "00j-recovery-inbox-empty.png",
            "00j-recovery-inbox-unavailable.png",
            "00j-retry-batch-preview.png",
            "00j-retry-batch-unavailable.png",
            "00j-original-review-refused.png",
            "00w-delivery-evidence-complete.png",
            "00w-delivery-evidence-legacy.png",
            "00w-delivery-evidence-orphan.png",
            "00x-saved-destination-complete.png",
            "00x-saved-destination-unknown.png",
            "00x-saved-destination-ambiguous.png",
            "00x-saved-destination-removable.png",
            "00x-saved-destinations-panel.png",
            "00z-destination-setup-form.png",
            "00z-destination-setup-incognito.png",
            "00z-destination-setup-review.png",
            "00z-destination-setup-refusal.png",
            "00z-destination-setup-created.png",
            "00z-destination-setup-replay.png",
            "00z-destination-choices-populated.png",
            "00z-destination-choices-unavailable.png",
            "00z-destination-choices-custom.png",
            "00z-destination-removal-selection.png",
            "00z-destination-removal-review.png",
            "00z-destination-removal-denied.png",
            "00z-destination-removal-unconfirmed.png",
            "00z-destination-removal-confirmed.png",
            "00z-saved-comment-selection.png",
            "00z-saved-comment-allowed.png",
            "00z-saved-comment-denied.png",
            "00z-saved-comment-unconfirmed.png",
            "00z-saved-comment-confirmed.png",
            "00k-note-conflict-review.png",
            "00l-delivery-retry-review.png",
            "26b-theme-picker.png",
            "01-overview.png",
            "01r-review-counts.png",
            "01r-review-counts-narrow.png",
            "01r-review-counts-unavailable.png",
            "01r-review-counts-zero.png",
            "03-detail.png",
            "04-command-palette.png",
            "05-add-project.png",
            "06-usage.png",
            "07-sidebar.png",
            "07-sidebar-groups-full.png",
            "07-sidebar-groups-condensed.png",
            "07b-sidebar-group-order.png",
            "90-sidebar-filter-258-n1-dark.png",
            "90-sidebar-filter-258-n1-light.png",
            "90-sidebar-filter-258-n128-dark.png",
            "90-sidebar-filter-258-n128-light.png",
            "90-sidebar-filter-280-n1-dark.png",
            "90-sidebar-filter-280-n1-light.png",
            "90-sidebar-filter-280-n128-dark.png",
            "90-sidebar-filter-280-n128-light.png",
            "90-sidebar-filter-320-n1-dark.png",
            "90-sidebar-filter-320-n1-light.png",
            "90-sidebar-filter-320-n128-dark.png",
            "90-sidebar-filter-320-n128-light.png",
            "needsyou-scope-cached-dark.png",
            "needsyou-scope-cached-light.png",
            "needsyou-scope-hidden-dark.png",
            "needsyou-scope-hidden-light.png",
            "needsyou-scope-uncached-dark.png",
            "needsyou-scope-uncached-light.png",
            "needsyou-scope-inbox-only-dark.png",
            "needsyou-scope-inbox-only-light.png",
            "08-search.png",
            "09-files.png",
            "10-diff.png",
            "11-brief-editor.png",
            "12-runner-panel.png",
            "12-swarm-home-controls.png",
            "26c-loadout-throughput.png",
            "26c-loadout-throughput-tall.png",
            "13-agents.png",
            "14-monitor.png",
            "18b-theme-import-dark.png",
            "18c-theme-import-light.png",
            "18d-theme-overview-dark.png",
            "18e-theme-overview-light.png",
            "20c-matrix.png",
            "21-roadmap.png",
            "21q-roadmap-news-tab.png",
            "21m-local-comments.png",
            "21q-comments-load-failure.png",
            "21n-home-comment-affordances.png",
            "21p-comment-destination-review.png",
            "21s-comment-destination-retry.png",
            "21t-comment-destination-unsupported.png",
            "21u-comment-destination-before-preview.png",
            "21o-board-messages.png",
            "21p-messaging-history.png",
            "21r-messaging-history-narrow.png",
            "21i-chat-context-header.png",
            "21l-roadmap-done-focus.png",
            "22-source-editor.png",
            "26a-notes-save-failure.png",
            "26b-notes-load-failure.png",
            "26n-native-note-reader-loading.png",
            "26n-native-note-reader-empty.png",
            "26n-native-note-reader-error.png",
            "26n-native-note-reader-incognito.png",
            "26n-native-note-reader-tombstone.png",
            "26n-native-note-reader-captured.png",
            "26n-native-note-reader-long-first-narrow.png",
            "26n-native-note-reader-long-final-narrow.png",
            "26a-settings-layout-link-defaults.png",
            "36c-feed-commit-link.png",
            "37-media-default-dark.png", "37-media-default-light.png",
            "37-media-page-dark.png", "37-media-page-light.png",
            "37-media-conversation-dark.png", "37-media-conversation-light.png",
            "37-media-console-dark.png", "37-media-console-light.png",
            "37-media-toolimage-dark.png", "37-media-toolimage-light.png",
            "24-peer-review.png",
            "26b-settings-audio.png",
            "26b-settings-audio-loading.png",
            "26b-settings-audio-verified-empty.png",
            "26b-settings-audio-cached-refresh.png",
            "26b-settings-audio-missing-saved-id.png",
            "26e-settings-input.png",
            "26e-settings-input-narrow.png",
            "26f-settings-input-protected.png",
            "26f-settings-input-recovery.png",
            "26h-gesture-feedback.png",
            "26i-mouse-buttons.png",
            "28-privacy-project-config.png",
            "29-guided-new.png",
            "29-guided-documents-describe.png",
            "29-guided-simple-describe.png",
            "29-guided-blank-describe.png",
            "29-guided-documents-review.png",
            "29-guided-blank-review.png",
            "29-guided-workspace-created.png",
            "29-guided-workspace-refreshing.png",
            "29-guided-registration-error.png",
            "29-guided-unavailable.png",
            "29-guided-load-error.png",
            "30d-chat-tool-image.png",
            "34a-history-all-providers.png",
            "34-style-bubbles.png",
            "34-style-vsCode.png",
            "34-style-vsCode-light.png",
            "34-style-compact.png",
            "34-style-custom.png",
            "44c-replay.png",
            "44g-context.png",
            "44h-receipt-report.png",
            // Trust states (2026-11-13): Mission rows and panel, the glyph
            // legend, and receipt rows, light and dark.
            "21m-roadmap-trust-glyphs.png",
            "21n-roadmap-trust-states-light.png",
            "21o-roadmap-trust-verified-approved.png",
            "21o-roadmap-trust-verified-approved-dark.png",
            "21p-trust-state-legend-light.png",
            "21p-trust-state-legend-dark.png",
            "44h-receipt-trust-glyphs.png",
            "44i-receipt-trust-states-light.png",
            "59d-matrix-bridge-review.png",
            "59l-chat-tab-agent-marks.png",
            "59m-chat-tab-icons-only.png",
            "59n-chat-tab-duplicate-agents.png",
            "59o-chat-tab-icons-only-mixed.png",
            "59p-chat-tab-even-widths.png",
            "63-imported-archive.png",
            "63-imported-archive-search.png",
            "64-cursor-preview-review.png",
        ]
        // Privacy redesign: the label chip in each look, the refusal card in
        // each state and the Settings control, light and dark.
        expected += Snapshot.privacyRedesignSnapshotNames
        expected += ["57c-chat-quota-hold-switch-offer-light.png", "57c-chat-quota-hold-switch-offer-dark.png",
                     "57d-chat-quota-hold-no-switch-light.png", "57d-chat-quota-hold-no-switch-dark.png",
                     "26a-settings-chat-limits.png"]
#if DEBUG
        expected += ["26h-antigravity-models-ready.png", "26i-antigravity-setup-models.png", "26j-antigravity-account-profile-light.png", "26j-antigravity-account-profile-dark.png", "26k-claude-account-billing-light.png", "26k-claude-account-billing-dark.png",
                     "26n-commandem-account-signed-out-light.png", "26n-commandem-account-signed-out-dark.png",
                     "26n-commandem-account-signed-in-light.png", "26n-commandem-account-signed-in-dark.png"]
#endif
        // The chat look's cases: thinking timeline (streaming, settled), saved steps (collapsed, expanded,
        // failures), the exchange hairline per look, and the agent-start row, each dark and light.
        expected += ChatLookCohort.names
        expected += BadgeIconSnapshotCatalog.names
        // Bridge and Review dashboards: empty, busy, many and filtered, Midnight and Paper.
        expected += DashboardSnapshotCatalog.names
        expected += ReviewDiffSnapshotCatalog.names
        expected += CoordinationTileFixture.states.map { "coordination-\($0).png" }
        expected += SquadronLaunchSnapshotCatalog.names
        expected += SquadronMemberMessagesSnapshotCatalog.names
        expected += BotsSnapshotCatalog.names
        expected += ChatTabSearchSnapshotCatalog.names
#if DEBUG
        expected += QuestionCalloutFixture.names
        expected += WordmarkSnapshotCatalog.names
        expected += DesignPaneSnapshotCatalog.names
        expected += MissionsPaneSnapshotCatalog.names
        expected += PlanDashboardSnapshotCatalog.names
        expected += LimitSettingsSnapshotCatalog.names
        expected += CommitIdentitySnapshotCatalog.names
        expected += ChatModelBulkSnapshotCatalog.names
        expected += ChatCarryOverSnapshotCatalog.names
        expected += NativeStatusSnapshotCatalog.names
        expected.append("03g-created-project-default-destination.png")
        // Sidebar footer per look, state and scheme, plus the menu model as a list.
        expected += ProfileFooterSnapshotCatalog.names()
#endif
        let missing = expected.filter { !FileManager.default.fileExists(atPath: (dir as NSString).appendingPathComponent($0)) }
        if !missing.isEmpty {
            XCTFail("\(missing.count) of \(expected.count) snapshots missing. Renderer output tail:\n\(said)")
        }
        for name in expected {
            let path = (dir as NSString).appendingPathComponent(name)
            XCTAssertTrue(FileManager.default.fileExists(atPath: path),
                          "Snapshot.renderAll must produce \(name)")
            let attrs = try? FileManager.default.attributesOfItem(atPath: path)
            let size = (attrs?[.size] as? NSNumber)?.intValue ?? 0
            // A blank/uniform PNG is ~1-2 KB. 5 KB floor catches a
            // blank render without false-positiving on small panes.
            XCTAssertGreaterThan(size, 5000,
                                 "\(name) is suspiciously small (\(size) bytes) -- likely a blank render")
        }
        for name in ["00aa-health-current", "00aa-health-legacy", "00aa-health-narrow"] {
            let text = try String(contentsOfFile: "\(dir)/\(name).txt", encoding: .utf8)
            XCTAssertTrue(text.contains("Saved local status"))
            XCTAssertTrue(text.contains("Binding: local-health-fixture"))
            XCTAssertTrue(text.contains("Queued: 2 · Retrying: 0 · Failed: 0"))
            XCTAssertLessThanOrEqual(text.utf8.count, CollaborationHealthEvidence.maxBytes)
            if name == "00aa-health-legacy" {
                XCTAssertTrue(text.contains("Recorded state: Healthy"))
                XCTAssertTrue(text.contains("Provider health: Unknown (evidence unavailable)"))
            } else {
                XCTAssertTrue(text.contains("Local record state: Healthy"))
                XCTAssertTrue(text.contains("Provider health: Unknown (not checked)"))
                XCTAssertTrue(text.contains("provider availability, credentials and ACLs were not checked"))
            }
            XCTAssertFalse(text.contains("Provider health: Verified"))
        }
    }

    // builtAppBinary resolves the SwiftPM-built executable across
    // debug + release configurations + arm64/x86_64 layouts.
    // Missing binary fails the mandatory cohort; it must not silently skip.
    private func builtAppBinary() -> String? {
        let pkgRoot = packageRoot()
        let candidates = [
            "\(pkgRoot)/.build/debug/CommandemMenuBar",
            "\(pkgRoot)/.build/arm64-apple-macosx/debug/CommandemMenuBar",
            "\(pkgRoot)/.build/x86_64-apple-macosx/debug/CommandemMenuBar",
            "\(pkgRoot)/.build/release/CommandemMenuBar",
            "\(pkgRoot)/.build/arm64-apple-macosx/release/CommandemMenuBar",
        ]
        for c in candidates {
            if FileManager.default.isExecutableFile(atPath: c) { return c }
        }
        return nil
    }

    // packageRoot finds the Package.swift dir by walking up from
    // the test bundle. Robust across SwiftPM layout changes.
    private func packageRoot() -> String {
        var dir = (#filePath as NSString).deletingLastPathComponent
        while !dir.isEmpty, dir != "/" {
            let pkg = (dir as NSString).appendingPathComponent("Package.swift")
            if FileManager.default.fileExists(atPath: pkg) { return dir }
            dir = (dir as NSString).deletingLastPathComponent
        }
        return "."
    }
}
