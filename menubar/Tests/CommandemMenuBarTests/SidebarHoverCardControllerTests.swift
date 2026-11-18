import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual native controller/timer safety, entirely offscreen. These tests
/// intentionally make no row-hover, pointer delivery or composed-pixel claim.
@MainActor
final class SidebarHoverCardControllerTests: XCTestCase {
    private let point = NSPoint(x: -20_000, y: -20_000)

    /// HoverCardPolicy.suppressed is process-global. Earlier suites that really
    /// track an NSMenu (ImportedArchiveSearchTests, DesktopRightClickReplaySpikeTests)
    /// with MenuTrackingObserver installed leave it true until a mouse move, which
    /// never comes headless; show() then returns early and every owner assertion
    /// here read nil (2026-11-18 full run, 5 tests; all 5 pass in isolation).
    /// These tests are about owner identity, so start from a clean policy and
    /// leave one behind.
    override func setUp() {
        super.setUp()
        HoverCardPolicy.clearSuppression()
    }
    override func tearDown() {
        HoverCardPolicy.clearSuppression()
        super.tearDown()
    }

    private func settle(_ seconds: TimeInterval) {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            RunLoop.current.run(until: min(deadline, Date().addingTimeInterval(0.01)))
            // Service only this controller's own panel. These direct controller
            // tests do not drain the application's shared event queue; earlier
            // suite fixtures can leave unresolved window events there.
            if let panel = SidebarHoverCardController.shared.debugPanel {
                panel.contentView?.layoutSubtreeIfNeeded()
                panel.displayIfNeeded()
            }

        }
    }

    /// Wait for the panel's real alpha fade to actually reach the given
    /// threshold, instead of a fixed sleep. AppKit drives NSWindow.alphaValue
    /// animations via its own internal timer, not this test's CPU time, so
    /// under heavy host load the fade can still be mid-flight well past a
    /// fixed duration -- especially here, where hide(A) and show(B) fire two
    /// overlapping NSAnimationContext groups on the SAME panel back-to-back
    /// with no intervening run-loop turn (2026-10-20 full suite at load ~45:
    /// alphaValue read 0.62 where >= 0.99 was required after a fixed 0.15s
    /// total wait). Polling the real value never loosens the threshold
    /// itself -- it only gives a slow-to-converge fade more real time.
    private func settleUntilAlpha(_ controller: SidebarHoverCardController, atLeast threshold: CGFloat,
                                   timeout: TimeInterval = 5.0) {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if (controller.debugPanel?.alphaValue ?? 0) >= threshold { return }
            settle(0.02)
        }
    }

    private func model(_ marker: String) -> SidebarHoverCardModel {
        SidebarHoverCardModel(projectName: "Synthetic controller fixture", avatar: ProjectAvatar(),
            bucketLabel: "Review", bucketColor: .orange, reason: marker,
            branch: nil, dirty: nil, ahead: 0, behind: 0, group: nil, tags: [],
            pendingApprovals: 0, boardUnread: 0, runningSummary: nil,
            chatLanes: [], lastActivity: "", chatSnapshotAvailable: false)
    }

    private func withOwners(_ body: (SidebarHoverCardController, String, UUID, UUID) throws -> Void) rethrows {
        _ = NSApplication.shared
        let controller = SidebarHoverCardController.shared
        let key = "Synthetic owner " + UUID().uuidString
        let ownerA = UUID(), ownerB = UUID()
        defer {
            if let panel = controller.debugPanel {
                XCTAssertLessThan(panel.frame.maxX, -10_000, "Every controller fixture stays entirely offscreen")
                print("HOVER_CONTROLLER_SCOPE frame=\(NSStringFromRect(panel.frame)) visible_before_cleanup=\(panel.isVisible)")
            }
            controller.hideNow(for: key, owner: ownerA)
            controller.hideNow(for: key, owner: ownerB)
            settle(0.25)
            controller.debugFadeObserver = nil
        }
        try body(controller, key, ownerA, ownerB)
    }

    func testSameKeyNewOwnerReplacesHostedView() throws {
        try withOwners { controller, key, ownerA, ownerB in
            controller.show(key: key, owner: ownerA, model: model("OLD_OWNER_MARKER"), variant: .rich, near: point)
            settle(0.15)
            let oldHost = try XCTUnwrap(controller.debugPanel?.contentView)
            XCTAssertTrue(oldHost is NSHostingView<AnyView>)
            controller.show(key: key, owner: ownerB, model: model("NEW_OWNER_MARKER"), variant: .light, near: point)
            settle(0.15)
            XCTAssertEqual(controller.debugOwnerID, ownerB)
            let newHost = try XCTUnwrap(controller.debugPanel?.contentView)
            XCTAssertTrue(newHost is NSHostingView<AnyView>)
            XCTAssertFalse(oldHost === newHost, "Same key with a new owner must replace the actual hosting view")
            print("HOVER_CONTROLLER_HOST_REPLACEMENT distinct=\(oldHost !== newHost) model_type_erased=true")
            XCTAssertLessThan(controller.debugPanel?.frame.maxX ?? 0, -10_000, "Fixture must stay entirely offscreen")
        }
    }

    func testOldSameKeyOwnerCannotHideReplacement() {
        withOwners { controller, key, ownerA, ownerB in
            controller.show(key: key, owner: ownerB, model: model("CURRENT_OWNER"), variant: .rich, near: point)
            controller.hideNow(for: key, owner: ownerA)
            controller.scheduleHide(for: key, owner: ownerA)
            settle(0.35)
            XCTAssertEqual(controller.debugOwnerID, ownerB)
            XCTAssertTrue(controller.debugPanel?.isVisible == true)
            XCTAssertGreaterThanOrEqual(controller.debugPanel?.alphaValue ?? 0, 0.99)
        }
    }

    func testDifferentProjectCannotHideCurrentOwner() {
        withOwners { controller, key, ownerA, _ in
            controller.show(key: key, owner: ownerA, model: model("CURRENT_PROJECT"), variant: .rich, near: point)
            controller.hideNow(for: key + " other", owner: ownerA)
            controller.scheduleHide(for: key + " other", owner: ownerA)
            settle(0.35)
            XCTAssertEqual(controller.debugProjectKey, key)
            XCTAssertTrue(controller.debugPanel?.isVisible == true)
        }
    }

    func testActualScheduledHideCompletesForCurrentOwnerPositiveControl() {
        withOwners { controller, key, ownerA, _ in
            var received = false
            controller.debugFadeObserver = { observedKey, owner, _, applies in
                if observedKey == key, owner == ownerA { received = applies }
            }
            controller.show(key: key, owner: ownerA, model: model("CURRENT_HIDE"), variant: .rich, near: point)
            controller.scheduleHide(for: key, owner: ownerA)
            let deadline = Date().addingTimeInterval(1)
            while !received, Date() < deadline { settle(0.01) }
            XCTAssertTrue(received, "Real scheduled hide must deliver the positive completion")
            XCTAssertFalse(controller.debugPanel?.isVisible == true)
            XCTAssertNil(controller.debugProjectKey)
        }
    }

    func testActualOldFadeCompletionRefusesSameKeyNewOwner() throws {
        try withOwners { controller, key, ownerA, ownerB in
            var oldDecisions: [Bool] = []
            controller.debugFadeObserver = { observedKey, owner, _, applies in
                if observedKey == key, owner == ownerA { oldDecisions.append(applies) }
            }
            controller.show(key: key, owner: ownerA, model: model("OLD_FADE"), variant: .rich, near: point)
            let oldHost = try XCTUnwrap(controller.debugPanel?.contentView)
            controller.hideNow(for: key, owner: ownerA)
            controller.show(key: key, owner: ownerB, model: model("NEW_FADE_OWNER"), variant: .rich, near: point)
            let newHost = try XCTUnwrap(controller.debugPanel?.contentView)
            XCTAssertFalse(oldHost === newHost)
            let deadline = Date().addingTimeInterval(1)
            while oldDecisions.isEmpty, Date() < deadline { settle(0.01) }
            XCTAssertEqual(oldDecisions, [false], "The actual old completion must arrive and refuse to order out B")
            settleUntilAlpha(controller, atLeast: 0.99)
            XCTAssertEqual(controller.debugOwnerID, ownerB)
            XCTAssertTrue(controller.debugPanel?.isVisible == true)
            XCTAssertGreaterThanOrEqual(controller.debugPanel?.alphaValue ?? 0, 0.99)
            XCTAssertTrue(controller.debugPanel?.contentView === newHost,
                          "Actual old completion must preserve the exact replacement hosting view")
        }
    }
}
