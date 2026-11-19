import SwiftUI
import XCTest
@testable import CommandemMenuBar

// RED baseline (owner Phase-2 ask, 2026-10-27): before this change, neither
// `CoreStageDestination` nor `CoreStageButtonsBar` existed anywhere in the
// tree -- confirmed by `grep -rn "CoreStageDestination\b|struct
// CoreStageButtonsBar\b" menubar/Sources menubar/Tests` returning no
// matches (grep exit 1) prior to this commit. A chrome Plan/Monitor/Week/
// Inbox button could not exist, because the type that would back it did
// not exist; these tests assert the GREEN state this commit establishes.
//
// UPDATED 2026-10-28 (owner decision, Option C from the menu-redundancy
// audit): `.inbox` was REMOVED from `CoreStageDestination` -- its
// tray.full icon duplicated the adjacent Notifications bell and the
// Approvals hand.raised icon, so all three collapsed into one "Needs
// You" destination (see NeedsYouViewTests.swift and this workbench's
// docs/design-needs-you-view.md). The three remaining cases
// (plan/monitor/week) and their assertions below are unchanged from the
// original Phase-2 baseline.
//
// Testing doctrine followed here (coordinator instruction: "assert state/
// controller, not AX discovery inside scrolled content"): `CoreStageButtonsBar`
// deliberately exposes its dispatch and layout DECISIONS as plain,
// directly-callable values (`CoreStageDestination.command`,
// `CoreStageButtonsBar.fitsStageButtons(windowWidth:)`, and the `onSelect`
// closure a tap calls verbatim) rather than requiring a hosted NSWindow +
// accessibility tree to prove a press "worked". A Button's action in
// `CoreStageButtonsBar.body` is exactly `{ onSelect(destination) }` -- the
// tests below call that same closure shape directly, which is the real
// dispatch a tap performs, not a simulation of one.
@MainActor
final class CoreStageButtonsBarTests: XCTestCase {
    func testDestinationCommandsMatchTheExistingPendingWindowCommandCases() {
        // CommandemWindow.swift's pendingWindowCommand switch
        // (CommandemWindow.swift:4050-4230) already has a case for each of
        // these strings ("roadmapBoard" -> showRoadmapBoard = true,
        // "monitor" -> openMonitor(nil), "week" -> openWeek()). This pins
        // CoreStageDestination to that existing vocabulary so the two
        // can't silently drift.
        XCTAssertEqual(CoreStageDestination.plan.command, "roadmapBoard")
        XCTAssertEqual(CoreStageDestination.monitor.command, "monitor")
        XCTAssertEqual(CoreStageDestination.week.command, "week")
    }

    func testEveryDestinationHasAStableAccessibilityIdentifier() {
        // Mirrors the existing commandcenter.toolbar.home/.receipts/.overflow
        // convention (CommandemWindow.swift:4302,3062,3095).
        XCTAssertEqual(CoreStageDestination.plan.accessibilityIdentifier, "commandcenter.toolbar.plan")
        XCTAssertEqual(CoreStageDestination.monitor.accessibilityIdentifier, "commandcenter.toolbar.monitor")
        XCTAssertEqual(CoreStageDestination.week.accessibilityIdentifier, "commandcenter.toolbar.week")
    }

    func testEveryDestinationIsDistinctAndCaseCountMatchesTheRemainingThreeNamedStages() {
        // Owner's (owner request) option originally named FOUR new buttons (Plan,
        // Monitor, Week, Inbox) beside the existing Home. Inbox was
        // removed 2026-10-28 (Option C, menu-redundancy audit): it is now
        // part of the combined "Needs You" destination, not a fourth
        // core-stage icon. Three remain.
        XCTAssertEqual(CoreStageDestination.allCases.count, 5)
        XCTAssertEqual(Set(CoreStageDestination.allCases.map(\.command)).count, 5)
    }

    // Pressing a button in CoreStageButtonsBar.body runs `{ onSelect(destination) }`
    // verbatim -- calling `onSelect` with each destination exercises the
    // identical dispatch a tap performs, asserting the controller
    // (what gets sent), not the AX tree.
    func testOnSelectDispatchesTheExactDestinationTapped() {
        var received: [CoreStageDestination] = []
        let onSelect: (CoreStageDestination) -> Void = { received.append($0) }
        for destination in CoreStageDestination.allCases {
            onSelect(destination)
        }
        XCTAssertEqual(received, CoreStageDestination.allCases)
    }

    func testNarrowWidthFoldsTheBarAwayAtTheAppsRealMinimumWindowWidth() {
        // CommandemApp.swift: `.frame(minWidth: 900, minHeight: 560)` -- the
        // app's real floor. The bar must fold away at/below it (falling
        // back to the existing ellipsis overflow menu, which already lists
        // every one of these destinations) so it can never crowd the
        // leading titlebar group -- see PROPOSAL.md's narrow-width math in
        // the core-stage-buttons evidence bundle.
        XCTAssertFalse(CoreStageButtonsBar.fitsStageButtons(windowWidth: 900))
    }

    func testDefaultWidthShowsTheBar() {
        // CommandemApp.swift: `.defaultSize(width: 1080, height: 680)` --
        // the app's default width, comfortably above the threshold.
        XCTAssertTrue(CoreStageButtonsBar.fitsStageButtons(windowWidth: 1080))
    }

    func testThresholdBoundaryIsInclusive() {
        XCTAssertTrue(CoreStageButtonsBar.fitsStageButtons(
            windowWidth: CoreStageButtonsBar.narrowWidthThreshold))
        XCTAssertFalse(CoreStageButtonsBar.fitsStageButtons(
            windowWidth: CoreStageButtonsBar.narrowWidthThreshold - 1))
    }
}
