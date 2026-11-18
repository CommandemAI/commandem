import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// A hover card at `.popUpMenu` can sit over a menu window near the cursor
/// (2026-11-18 field report: menu tracking ran, nothing drawn). Cards must
/// stay below menu level and vanish when a menu or a click begins.
/// Offscreen; no support directory or preferences are touched.
@MainActor
final class HoverCardMenuVisibilityTests: XCTestCase {
    private let offscreen = NSPoint(x: -20_000, y: -20_000)

    private func showBoth() -> (NSPanel, NSPanel) {
        _ = NSApplication.shared
        let sidebar = SidebarHoverCardController.shared
        sidebar.show(key: "menu-vis " + UUID().uuidString, owner: UUID(),
                     model: SidebarHoverCardModel(projectName: "Synthetic", avatar: ProjectAvatar(),
                        bucketLabel: "Review", bucketColor: .orange, reason: "x",
                        branch: nil, dirty: nil, ahead: 0, behind: 0, group: nil, tags: [],
                        pendingApprovals: 0, boardUnread: 0, runningSummary: nil,
                        chatLanes: [], lastActivity: "", chatSnapshotAvailable: false),
                     variant: .light, near: offscreen)
        ChatTabHoverCardController.shared.show(
            ChatTabHoverSnapshot(project: "Synthetic", agentLabel: "Fixture", modelLabel: "m",
                                 effortLabel: "e", stateLabel: "idle"),
            owner: UUID(), near: offscreen)
        return (sidebar.debugPanel!, ChatTabHoverCardController.shared.debugPanel!)
    }

    func testHoverPanelsStayBelowMenuLevel() {
        let (a, b) = showBoth()
        defer { HoverCardPolicy.hideAll() }
        XCTAssertLessThan(a.level.rawValue, NSWindow.Level.popUpMenu.rawValue)
        XCTAssertLessThan(b.level.rawValue, NSWindow.Level.popUpMenu.rawValue)
        XCTAssertGreaterThan(a.level.rawValue, NSWindow.Level.normal.rawValue)
    }

    func testMenuTrackingBeginHidesHoverCards() {
        MenuTrackingObserver.install(logging: false)
        HoverCardPolicy.clearSuppression()
        let (a, b) = showBoth()
        defer { HoverCardPolicy.clearSuppression(); HoverCardPolicy.hideAll() }
        XCTAssertTrue(a.isVisible && b.isVisible, "precondition: cards are showing")
        NotificationCenter.default.post(name: NSMenu.didBeginTrackingNotification, object: NSMenu(title: "t"))
        XCTAssertFalse(a.isVisible)
        XCTAssertFalse(b.isVisible)
        XCTAssertNil(ChatTabHoverCardController.shared.debugSnapshot)
        XCTAssertNil(SidebarHoverCardController.shared.debugProjectKey)
    }

    func testCardsStaySuppressedAfterMenuEndsUntilMouseMoves() {
        MenuTrackingObserver.install(logging: false)
        HoverCardPolicy.clearSuppression()
        defer { HoverCardPolicy.clearSuppression(); HoverCardPolicy.hideAll() }
        let menu = NSMenu(title: "t")
        NotificationCenter.default.post(name: NSMenu.didBeginTrackingNotification, object: menu)
        NotificationCenter.default.post(name: NSMenu.didEndTrackingNotification, object: menu)
        XCTAssertTrue(HoverCardPolicy.suppressed, "still suppressed after end, before a mouse move")
        ChatTabHoverCardController.shared.show(
            ChatTabHoverSnapshot(project: "Synthetic", agentLabel: "Fixture", modelLabel: "m",
                                 effortLabel: "e", stateLabel: "idle"),
            owner: UUID(), near: offscreen)
        XCTAssertNil(ChatTabHoverCardController.shared.debugSnapshot)
        HoverCardPolicy.clearSuppression()
        XCTAssertFalse(HoverCardPolicy.suppressed)
    }
}
