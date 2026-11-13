import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ComposerSessionInfoTests: XCTestCase {
    func testActualSessionSnapshotUsesReportedFields() {
        let chat = CommandemChat()
        chat.setSessionIDForTesting("synthetic-session-v2")
        chat.connected = true
        chat.busy = true
        chat.promptTokens = 4000
        chat.outputTokens = 200
        chat.contextWindow = 10000
        chat.costUSD = 0.1234
        let snapshot = ChatHeaderTelemetry.sessionDetails(for: chat)
        XCTAssertEqual(snapshot.sessionID, "synthetic-session-v2")
        XCTAssertEqual(snapshot.state, "Working")
        XCTAssertTrue(snapshot.contextText.contains("40%"))
        XCTAssertEqual(snapshot.costText, "$0.1234")
        XCTAssertEqual(snapshot.filesTouched, chat.filesTouchedCount)
    }

    func testCumulativeTurnSpendDoesNotBecomeFakeOccupancy() {
        let chat = CommandemChat()
        chat.promptTokens = 10001
        chat.contextWindow = 10000
        let snapshot = ChatHeaderTelemetry.sessionDetails(for: chat)
        XCTAssertTrue(snapshot.meter.isCumulativeTurnSpend)
        XCTAssertTrue(snapshot.contextText.hasPrefix("turn"))
        XCTAssertFalse(snapshot.contextText.contains("%"))
        XCTAssertFalse(snapshot.meter.isWarn)
    }

    func testUnknownContextAndIDAreNotInvented() {
        let snapshot = ChatHeaderTelemetry.sessionDetails(for: CommandemChat())
        XCTAssertNil(snapshot.sessionID)
        XCTAssertEqual(snapshot.contextText, "Unavailable")
        XCTAssertEqual(snapshot.state, "Disconnected")
    }

    /// SwiftUI may expose a native AX button without an NSButton subview.
    /// Observe the same-node role/name/enabled state, then deliver the public
    /// in-process AX action; neither an NSView class nor a label alone proves
    /// the actual Copy control exists or works.
    private func copyTargets(in host: NSView) -> [NSObject] {
        var queue: [Any] = [host]
        var seen = Set<ObjectIdentifier>()
        var targets: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            let role: NSAccessibility.Role?
            let names: [String]
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole()
                names = [accessible.accessibilityLabel(), accessible.accessibilityTitle()].compactMap { $0 }
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                let accessible: AnyObject = object
                role = accessible.accessibilityRole?()
                names = [accessible.accessibilityLabel?(), accessible.accessibilityTitle?()].compactMap { $0 }
                queue += accessible.accessibilityChildren?() ?? []
                queue += accessible.accessibilityContents?() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder?() ?? []
            }
            if role == .button && (names.contains("Copy session ID") || names.contains("Copy")) {
                targets.append(object)
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        XCTAssertTrue(queue.isEmpty, "COPY_OBSERVER: owned accessibility traversal exceeded its bound")
        return targets
    }

    private final class CopyFixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    func testCopyActionUsesInjectedSinkWithoutChangingOwnerClipboard() async throws {
        _ = NSApplication.shared
        let suite = "commandem-session-copy-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        // Two distinct values reject a hardcoded result. Missing ID is the
        // disabled opposite; mounting or observing must never call the sink.
        let ids: [String?] = ["synthetic-copy-id", "synthetic-copy-other", nil]
        for id in ids {
            let chat = CommandemChat()
            chat.setSessionIDForTesting(id)
            var copied: [String] = []
            let host = NSHostingView(rootView: ChatHeaderTelemetry(chat: chat, expandedSession: true,
                copySessionID: { copied.append($0) })
                .environment(\.accessibilityEnabled, true).defaultAppStorage(defaults))
            host.frame = NSRect(x: 0, y: 0, width: 330, height: 240)
            let window = CopyFixtureWindow(
                contentRect: NSRect(x: -10000, y: -10000, width: 330, height: 240),
                styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = host
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            window.orderFront(nil) // Nonkey fixture only; never activate the app.
            host.layoutSubtreeIfNeeded()
            var targets = copyTargets(in: host)
            for _ in 0..<100 where targets.isEmpty {
                try await Task.sleep(nanoseconds: 10_000_000)
                host.layoutSubtreeIfNeeded()
                targets = copyTargets(in: host)
            }
            XCTAssertEqual(targets.count, 1, "COPY_OBSERVER: exactly one actual native Copy button required")
            let target = try XCTUnwrap(targets.count == 1 ? targets.first : nil,
                "COPY_OBSERVER: unique native AX Copy target unavailable; this is not an action verdict")
            let enabled: Bool?
            if let accessible = target as? any NSAccessibilityProtocol {
                enabled = accessible.isAccessibilityEnabled()
            } else {
                enabled = (target as AnyObject).isAccessibilityEnabled?()
            }
            XCTAssertTrue(copied.isEmpty, "Mounting/observing must not invoke Copy")
            XCTAssertEqual(try XCTUnwrap(enabled), id != nil)
            guard let id else { continue }
            // The retained SAME node must still be the unique mounted target
            // immediately before the typed action; no await between them.
            let fresh = copyTargets(in: host)
            guard fresh.count == 1, fresh.first === target, enabled == true else {
                XCTFail("COPY_OBSERVER: target identity/enabled state changed before action")
                return
            }
            let delivered: Bool?
            if let accessible = target as? any NSAccessibilityProtocol {
                delivered = accessible.accessibilityPerformPress()
            } else {
                delivered = (target as AnyObject).accessibilityPerformPress?()
            }
            XCTAssertTrue(try XCTUnwrap(delivered, "COPY_OBSERVER: typed press unavailable"))
            for _ in 0..<100 where copied.isEmpty {
                try await Task.sleep(nanoseconds: 10_000_000)
            }
            XCTAssertEqual(copied, [id], "The real Copy action must deliver exactly the reported ID once")
            XCTAssertFalse(chat.connected)
            XCTAssertFalse(chat.isRunning)
        }
    }
}
