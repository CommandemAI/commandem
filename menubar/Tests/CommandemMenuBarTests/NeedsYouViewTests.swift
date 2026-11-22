import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Tests for NeedsYouView (owner decision 2026-10-28, Option C from the
// menu-redundancy audit -- see docs/design-needs-you-view.md in this
// workbench). RED baseline: before this change, `NeedsYouTab`/
// `NeedsYouCount`/`NeedsYouView` existed nowhere in the tree (confirmed by
// `grep -rn "NeedsYouTab\b|NeedsYouCount\b|struct NeedsYouView\b"
// menubar/Sources menubar/Tests` returning no matches prior to this
// commit); these tests assert the GREEN state this commit establishes.
@MainActor
final class NeedsYouViewTests: XCTestCase {

    // MARK: - NeedsYouCount.badge

    func testBadgeIsTheMaxOfLivePendingApprovalsAndReviewTotal() {
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 2, reviewTotal: 5), 5)
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 7, reviewTotal: 5), 7)
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 0, reviewTotal: nil), 0)
    }

    func testBadgeDeduplicatesRatherThanSummingTheTwoActionableFields() {
        // model.reviewTotal (Go review_total) already folds every pending
        // approval in -- cmd/commandem/inbox.go's reviewQueueTotal calls
        // inboxApprovals() -- so the badge is NOT pendingApprovals +
        // reviewTotal; that would double-count the same approvals.
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 3, reviewTotal: 3), 3)
    }

    func testBadgeNeverReadsNotificationCount() {
        // Trigger: the design brief's own constraint -- "the
        // notification-history count must not inflate it." Pinned two
        // ways: the function's SIGNATURE has no notificationCount
        // parameter at all (nothing to accidentally fold in later), and a
        // live fixture with a real, nonzero notification history still
        // reports a ZERO badge once its two ACTIONABLE inputs are zero.
        let model = Snapshot.reviewQueueFixtureModel(count: 0)
        XCTAssertEqual(model.notificationCount, 3, "fixture sanity: notifications exist")
        // reviewQueueFixtureModel always seeds 3 synthetic live approvals
        // (independent of the `count:` -> reviewTotal argument) to drive
        // its own notificationCount fixture -- isolate the badge's two
        // actual inputs from that by clearing them directly.
        model.pendingApprovals = []
        XCTAssertEqual(
            NeedsYouCount.badge(pendingApprovals: model.pendingApprovals.count, reviewTotal: model.reviewTotal),
            0,
            "a nonzero notification history must never inflate the actionable badge")
    }

    func testBadgeTracksAnUnknownReviewTotalAsZeroNotCrash() {
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 0, reviewTotal: nil), 0)
        XCTAssertEqual(NeedsYouCount.badge(pendingApprovals: 4, reviewTotal: nil), 4)
    }

    // MARK: - NeedsYouTab.defaultTab

    func testDefaultTabPrefersApprovalsWhenAnyAreLivePending() {
        // Approvals always wins: a live pending tool approval is blocking
        // an agent turn right now, regardless of how large the other two
        // counts are.
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 1, reviewTotal: 0, notificationCount: 99), .approvals)
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 1, reviewTotal: 50, notificationCount: 50), .approvals)
    }

    func testDefaultTabFallsBackToInboxWhenNoLiveApprovalButReviewTotalIsPositive() {
        // A positive reviewTotal with zero live approvals means a
        // NON-approval inbox item (a plan, a killed run) is waiting.
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: 2, notificationCount: 0), .inbox)
    }

    func testDefaultTabFallsBackToNotificationsWhenOnlyHistoryIsNonEmpty() {
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: 0, notificationCount: 5), .notifications)
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: nil, notificationCount: 5), .notifications)
    }

    func testDefaultTabFallsBackToApprovalsWhenEverythingIsEmpty() {
        // Never an EMPTY tab by chance of enum order -- all-empty picks
        // the one stable fallback (Approvals), not whichever case happens
        // to be listed first in NeedsYouTab's declaration.
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: 0, notificationCount: 0), .approvals)
        XCTAssertEqual(NeedsYouTab.defaultTab(pendingApprovals: 0, reviewTotal: nil, notificationCount: 0), .approvals)
    }

    // MARK: - tab identity

    func testEveryTabHasAStableAccessibilityIdentifierAndIsDistinct() {
        XCTAssertEqual(NeedsYouTab.allCases.count, 3)
        XCTAssertEqual(Set(NeedsYouTab.allCases.map(\.accessibilityIdentifier)).count, 3)
        XCTAssertEqual(NeedsYouTab.approvals.accessibilityIdentifier, "needsyou.tab.approvals")
        XCTAssertEqual(NeedsYouTab.inbox.accessibilityIdentifier, "needsyou.tab.inbox")
        XCTAssertEqual(NeedsYouTab.notifications.accessibilityIdentifier, "needsyou.tab.notifications")
    }

    // MARK: - tab-bar dispatch (controller, not AX discovery)
    //
    // Mirrors CoreStageButtonsBarTests' own doctrine note: a Button's
    // action in NeedsYouTabBar.body is exactly `{ tab = t }` on the
    // caller's Binding -- calling the same closure shape directly
    // exercises the real dispatch a tap performs.
    func testTabBarBindingReflectsEverySelection() {
        var selected = NeedsYouTab.approvals
        let binding = Binding<NeedsYouTab>(get: { selected }, set: { selected = $0 })
        for t in NeedsYouTab.allCases {
            binding.wrappedValue = t
            XCTAssertEqual(selected, t)
        }
    }

    // MARK: - routing of old entry points (source-pinning)
    //
    // CommandemWindow's real pendingWindowCommand switch is too large to
    // mount in a unit test -- the codebase's own convention here is
    // "assert state/controller, not AX discovery" (CoreStageButtonsBarTests'
    // own doc comment), and testWaveTwoRenderAndPollingContract already
    // reads real source files as strings for exactly this kind of
    // structural pin. These assertions confirm every STABLE
    // pendingWindowCommand string every other call site in the app
    // (CommandemApp.swift, DockMenu.swift, HomeCommandCenter.swift,
    // KeyBindings.swift) already dispatches ("approvals"/"inbox"/
    // "notifications") now routes through the ONE openNeedsYou(_:)
    // function, and that the three former separate surfaces are gone.

    private func readSource(_ file: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/\(file)"), encoding: .utf8)
    }

    func testStablePendingWindowCommandStringsRouteThroughOpenNeedsYou() throws {
        let window = try readSource("CommandemWindow.swift")
        XCTAssertTrue(window.contains("case \"approvals\": openNeedsYou(.approvals)"))
        XCTAssertTrue(window.contains("case \"inbox\": openNeedsYou(.inbox)"))
        XCTAssertTrue(window.contains("case \"notifications\": openNeedsYou(.notifications)"))
    }

    func testTheThreeFormerSeparateSurfacesAreGone() throws {
        let window = try readSource("CommandemWindow.swift")
        // The booleans that used to back three separate presentations no
        // longer exist as live declarations (only inside explanatory
        // "the old `x`" prose comments, never as a real @State line).
        XCTAssertFalse(window.contains("@State private var showApprovals"))
        XCTAssertFalse(window.contains("@State private var showInbox"))
        XCTAssertFalse(window.contains("@State private var notifCenterActive"))
        // No standalone Approvals titlebar button remains.
        XCTAssertFalse(window.contains("Button { showApprovals = true }"))
        // Exactly one combined destination, carrying the de-duplicated badge.
        XCTAssertTrue(window.contains("commandcenter.toolbar.needsyou"))
        // The badge reads the one shared value (model.needsYouBadgeCount), which
        // falls back to NeedsYouCount.badge only until the list is known.
        XCTAssertTrue(window.contains("model.needsYouBadgeCount"))
    }

    func testCoreStageDestinationNoLongerIncludesInbox() throws {
        let source = try readSource("CoreStageButtons.swift")
        // Bridge and Review joined the set in d9d9b1740; Inbox stays out.
        XCTAssertFalse(source.contains("case plan, bridge, review, monitor, week, inbox"))
        XCTAssertTrue(source.contains("case plan, bridge, review, monitor, week"))
    }

    func testHomeWidgetRegistryNoLongerDeclaresAStandaloneApprovalsWidget() throws {
        let source = try readSource("HomeWidget.swift")
        XCTAssertFalse(source.contains("HomeWidget(id: \"approvals\""))
        XCTAssertTrue(source.contains("HomeWidget(id: \"inbox\", title: \"Inbox\""))
    }

    func testHomeCommandCenterNoLongerMountsTheStandaloneApprovalsSection() throws {
        let source = try readSource("HomeCommandCenter.swift")
        XCTAssertFalse(source.contains("case \"approvals\": if !approvals.isEmpty { approvalsSection }"))
        // The Cmd-Shift-A / Cmd-Return / Cmd-Delete keyboard flow must
        // survive the card's removal -- it acts on live model data, not
        // the removed card.
        XCTAssertTrue(source.contains("private var approvalShortcuts"))
        XCTAssertTrue(source.contains("private func decideFocused"))
    }

    // MARK: - embedded seam (structural: the frame/header branch exists)

    func testApprovalsInboxViewEmbeddedSuppressesItsOwnFixedFrame() throws {
        let source = try readSource("ApprovalsInbox.swift")
        XCTAssertTrue(source.contains("var embedded: Bool = false"))
        XCTAssertTrue(source.contains(".frame(width: embedded ? nil : 480, height: embedded ? nil : 380)"))
    }

    func testInboxViewEmbeddedSuppressesItsOwnFixedFrame() throws {
        let source = try readSource("InboxView.swift")
        XCTAssertTrue(source.contains("var embedded: Bool = false"))
        XCTAssertTrue(source.contains(".frame(width: embedded ? nil : 580, height: embedded ? nil : 480)"))
    }

    // MARK: - tab selection is a live Binding, not a one-time seed
    //
    // RED finding (first `make live-snapshots` run of this feature,
    // 2026-10-29): live-09-notification-center.png and
    // live-09b-needsyou-approvals.png -- captured by dispatching
    // pendingWindowCommand "notifications" then "approvals" while the
    // pane stayed continuously open -- came back BYTE-IDENTICAL
    // (sha256 acbf870a...793a0 for both). Mechanism: NeedsYouView
    // originally seeded `@State var tab` ONCE via a custom
    // `init(initialTab:)`; since the pane's `needsYouActive` never
    // toggled false in between, SwiftUI never re-ran that initializer,
    // so the second `openNeedsYou(.approvals)` call silently failed to
    // move the already-open pane off its first tab. Fixed by making
    // `tab` an externally-owned `@Binding` (CommandemWindow's own
    // `needsYouTab`), which is live for every assignment regardless of
    // mount state. These assertions pin the fix structurally so it
    // cannot regress back to a one-time seed.
    func testTabIsAnExternallyOwnedBindingNotAOneTimeSeed() throws {
        let source = try readSource("NeedsYouView.swift")
        XCTAssertTrue(source.contains("@Binding var tab: NeedsYouTab"))
        XCTAssertFalse(source.contains("@State var tab: NeedsYouTab"))
        XCTAssertFalse(source.contains("_tab = State(initialValue:"))
    }

    func testCommandemWindowPassesTheLiveBindingNotAOneTimeInitialTab() throws {
        let window = try readSource("CommandemWindow.swift")
        XCTAssertTrue(window.contains("tab: $needsYouTab"))
        XCTAssertFalse(window.contains("initialTab: needsYouTab"))
    }
}
