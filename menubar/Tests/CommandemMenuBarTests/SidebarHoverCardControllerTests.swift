import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual native controller/timer safety, entirely offscreen. These tests
/// intentionally make no row-hover, pointer delivery or composed-pixel claim.
@MainActor
final class SidebarHoverCardControllerTests: XCTestCase {
    private let point = NSPoint(x: -20_000, y: -20_000)
    private var eventPumpCalls = 0
    private var ownedEventsSent = 0
    private var windowlessEventsSent = 0
    private var unexpectedWindowEvent = false

    private func settle(_ seconds: TimeInterval) {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            RunLoop.current.run(until: min(deadline, Date().addingTimeInterval(0.01)))
            // The matched native control needs normal layout/display servicing
            // as well as event dispatch. Keep the real animations and original
            // assertions/deadlines; service only this controller's own panel.
            if let panel = SidebarHoverCardController.shared.debugPanel {
                panel.contentView?.layoutSubtreeIfNeeded()
                panel.displayIfNeeded()
            }
            for _ in 0..<100 {
                guard !unexpectedWindowEvent else { return }
                eventPumpCalls += 1
                guard let event = NSApp.nextEvent(matching: .any, until: .distantPast,
                    inMode: .default, dequeue: true) else { break }
                if let receiver = event.window {
                    guard receiver === SidebarHoverCardController.shared.debugPanel else {
                        unexpectedWindowEvent = true
                        XCTFail("Unqualified event for an unexpected window; not dispatched")
                        return
                    }
                    ownedEventsSent += 1
                } else {
                    guard event.windowNumber <= 0 else {
                        unexpectedWindowEvent = true
                        XCTFail("Unqualified unresolved window event; not dispatched")
                        return
                    }
                    windowlessEventsSent += 1
                }
                NSApp.sendEvent(event)
            }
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
            print("HOVER_CONTROLLER_EVENT_PUMP next=\(eventPumpCalls) own=\(ownedEventsSent) windowless=\(windowlessEventsSent) unexpected=\(unexpectedWindowEvent)")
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
            settle(0.15)
            XCTAssertEqual(controller.debugOwnerID, ownerB)
            XCTAssertTrue(controller.debugPanel?.isVisible == true)
            XCTAssertGreaterThanOrEqual(controller.debugPanel?.alphaValue ?? 0, 0.99)
            XCTAssertTrue(controller.debugPanel?.contentView === newHost,
                          "Actual old completion must preserve the exact replacement hosting view")
        }
    }
}
