import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class UsageReceiptOnlyMountedTests: XCTestCase {
    private func visibleText(_ report: UsageTokens.Report) async throws -> String {
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(x: -9000, y: -9000, width: 920, height: 900),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let host = NSHostingView(rootView: UsageReadyContent(report: report, period: .week,
            project: "P", partial: false).environment(\.accessibilityEnabled, true))
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(nanoseconds: 100_000_000)
        host.layoutSubtreeIfNeeded()
        var pending: [NSObject] = [host], seen = Set<ObjectIdentifier>(), text: [String] = []
        while !pending.isEmpty, seen.count < 4096 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            for name in ["accessibilityValue", "accessibilityLabel", "accessibilityTitle"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector), let value = node.perform(selector)?.takeUnretainedValue() as? String { text.append(value) }
            }
            for name in ["accessibilityChildren", "accessibilityContents"] {
                let selector = NSSelectorFromString(name)
                if node.responds(to: selector), let array = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                    for index in 0..<min(array.count, 4096) {
                        if let child = array.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            for key in [NSAccessibility.Attribute.value, .title, .description] {
                if let value = node.accessibilityAttributeValue(key) as? String { text.append(value) }
            }
            // Keep framework-provided children untyped; no NSArray<Element> force cast.
            for key in [NSAccessibility.Attribute.children, .contents] {
                if let array = node.accessibilityAttributeValue(key) as? NSArray {
                    for index in 0..<min(array.count, 4096) {
                        if let child = array.object(at: index) as? NSObject { pending.append(child) }
                    }
                }
            }
            if let view = node as? NSView { pending += view.subviews }
        }
        XCTAssertTrue(pending.isEmpty, "owned accessibility traversal exceeded its bound")
        XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow)
        return text.joined(separator: "\n")
    }
    func testReceiptOnlyDataRemainsVisibleWhenNoArchiveTokensExist() async throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0},"daily":[]},"receipts":{"evidence":"reported","in_window":1,"by_mission":[{"mission_ref":"P::m-12345678","project":"P","title":"Receipt-only delivery","runs":1,"tokens":22}]}}"#))
        let text = try await visibleText(r)
        XCTAssertTrue(text.contains("Agent work: 1"), "receipt summary must remain mounted")
        XCTAssertTrue(text.contains("Receipt-only delivery"), "receipt table must remain mounted")
        XCTAssertFalse(text.contains("No usage in this period"), "archive emptiness is not whole-report emptiness")
    }
    func testFailedReceiptReadDoesNotClaimNoFinishedRuns() async throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0},"daily":[]},"receipts":{"evidence":"partial","in_window":0,"notes":["fixture permission denied"]}}"#))
        let text = try await visibleText(r)
        XCTAssertTrue(text.contains("Agent work: unknown"))
        XCTAssertTrue(text.contains("fixture permission denied"))
        XCTAssertFalse(text.contains("No finished runs"), "failed reads cannot establish an empty log")
    }
    func testTrulyEmptyArchivesRetainAnHonestLocalEmptyState() async throws {
        let text = try await visibleText(UsageFixtures.empty())
        XCTAssertTrue(text.localizedCaseInsensitiveContains("no usage") || text.localizedCaseInsensitiveContains("no recorded archive usage"))
    }
}
