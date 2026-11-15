import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Wording only: this receiver deliberately never presses a clearing control.
/// Notification dismissal execution and Review/journal authority stay unchanged.
@MainActor
final class NotificationClearCopyReceivingTests: XCTestCase {
    private enum Admission: Error { case graphBound, nativeToolbarNotPublished }
    private func nodes(_ root: NSView) throws -> [AnyObject] {
        var queue: [AnyObject] = [root], result: [AnyObject] = []
        var seen = Set<ObjectIdentifier>()
        while !queue.isEmpty && seen.count < 2048 {
            let node = queue.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            result.append(node)
            if let a = node as? any NSAccessibilityProtocol {
                queue += (a.accessibilityChildren() ?? []).map { $0 as AnyObject }
                queue += (a.accessibilityChildrenInNavigationOrder() ?? []).map { $0 as AnyObject }
            } else {
                queue += (node.accessibilityChildren?() ?? []).map { $0 as AnyObject }
                queue += (node.accessibilityChildrenInNavigationOrder?() ?? []).map { $0 as AnyObject }
            }
        }
        guard queue.isEmpty else {
            XCTFail("INSTRUMENT_INVALID: owned Notifications AX graph exceeded2048 identities")
            throw Admission.graphBound
        }
        return result
    }
    private func label(_ node: AnyObject) -> String {
        if let a = node as? any NSAccessibilityProtocol {
            return a.accessibilityLabel() ?? a.accessibilityTitle() ?? ""
        }
        return node.accessibilityLabel?() ?? node.accessibilityTitle?() ?? ""
    }
    private func isButton(_ node: AnyObject) -> Bool {
        if let a = node as? any NSAccessibilityProtocol { return a.accessibilityRole() == .button }
        return node.accessibilityRole?() == .button
    }

    func testActualNotificationsToolbarNamesOnlyNotifications() async throws {
        _ = NSApplication.shared
        let suite = "NotificationClearCopyReceivingTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previousDefaults = TestPrefsOverride.active
        let previousKnownProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = previousKnownProjects
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        let store = NotificationCenterStore(defaults: defaults)
        store.loading = false
        let model = CommandemModel(notificationCenter: store, synchronizeManifestPreferences: false)
        let beforeSeen = store.seenObservationKeys
        // An empty preview renders the ACTUAL toolbar but bypasses every fetch
        // and creates no row-presentation task or interaction-evidence write.
        let host = NSHostingView(rootView: AnyView(
            NotificationCenterView(model: model, onOpenProject: { _ in }, onOpenReview: { _, _ in }, preview: [])
                .frame(width: 580, height: 340)
                .environment(\.accessibilityEnabled, true)
                .accessibilityElement(children: .contain)))
        host.frame = NSRect(x: 0, y: 0, width: 580, height: 340)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 580, height: 340),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let acceptedAdmissionLabels = Set(["Clear All", "Clear All Notifications", "Clear Notifications"])
        let deadline = ContinuousClock.now.advanced(by: .seconds(3))
        var buttons: [AnyObject] = []
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            buttons = try nodes(host).filter { isButton($0) && acceptedAdmissionLabels.contains(label($0)) }
            if !buttons.isEmpty { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        guard !buttons.isEmpty else {
            XCTFail("INSTRUMENT_INVALID: actual Notifications toolbar did not publish an old OR new clear label")
            throw Admission.nativeToolbarNotPublished
        }
        XCTAssertEqual(buttons.map { label($0) }, ["Clear Notifications"],
                       "The actual toolbar must name its Notifications scope, never imply all Inbox work")
        XCTAssertEqual(store.seenObservationKeys, beforeSeen, "A wording receiver must not execute dismissal")
    }

    func testBothActualClearLabelsRetainTheirExistingNotificationAction() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar")
        let source = try String(contentsOf: root.appendingPathComponent("NotificationCenterView.swift"), encoding: .utf8)
        let begin = try XCTUnwrap(source.range(of: "struct NotificationCenterView: View {"))
        let end = try XCTUnwrap(source.range(of: "    @ViewBuilder private var content:", range: begin.upperBound..<source.endIndex))
        let actualEntries = String(source[begin.lowerBound..<end.lowerBound])
        let expected = #"Button("Clear Notifications") { clearAllNotifications() }"#
        XCTAssertEqual(actualEntries.components(separatedBy: expected).count - 1, 2,
                       "Both actual toolbar and context-menu labels must name Notifications with the same existing action")
        XCTAssertFalse(actualEntries.contains(#"Button("Clear All Notifications")"#))
        XCTAssertFalse(actualEntries.contains(#"Button("Clear All")"#))
        XCTAssertTrue(source.contains(#"guard model.clearAllNotifications(surface: "notification_center") > 0 else { return }"#),
                      "Copy-only work retains the existing model-owned Notifications execution path")
    }
}
