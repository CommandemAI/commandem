import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API mounted controls: the same file can run on the unchanged base.
/// No provider refresh, chat start, preference write, or async window lifetime.
@MainActor
final class ComposerMetricClarityTests: XCTestCase {
    private struct Observation {
        let helps: [String]
    }

    private func inspect(_ root: NSView) throws -> Observation {
        var pending: [NSObject] = [root]
        var seen = Set<ObjectIdentifier>()
        var helps: [String] = []
        while !pending.isEmpty && seen.count < 4096 {
            let node = pending.removeFirst()
            guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
            if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
            let children: NSArray?
            if let ax = node as? any NSAccessibilityProtocol {
                if let help = ax.accessibilityHelp(), !help.isEmpty { helps.append(help) }
                children = ax.accessibilityChildren() as NSArray?
            } else {
                if let help = (node as AnyObject).accessibilityHelp?(), !help.isEmpty { helps.append(help) }
                children = (node as AnyObject).accessibilityChildren?() as NSArray?
            }
            if let children {
                for child in children {
                    if let child = child as? NSObject { pending.append(child) }
                }
            }
            if let view = node as? NSView {
                pending += view.subviews
                if let help = view.toolTip, !help.isEmpty { helps.append(help) }
            }
        }
        guard pending.isEmpty else { throw AdmissionFailure.traversalBoundExceeded }
        return Observation(helps: helps)
    }

    private enum AdmissionFailure: Error { case noPublishedQuotaHelp, traversalBoundExceeded }

    private func withObservation<V: View>(_ view: V, _ check: (Observation) throws -> Void) throws {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: AnyView(view
            .environment(\.accessibilityEnabled, true)
            .accessibilityElement(children: .contain)))
        host.frame = NSRect(x: 0, y: 0, width: 360, height: 40)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.hasShadow = false
        window.contentView = host
        window.setFrameOrigin(NSPoint(x: -10_000, y: -10_000))
        window.orderFront(nil)
        defer {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 3
        repeat {
            host.layoutSubtreeIfNeeded()
            let observed = try inspect(host)
            // This admission is already healthy on the base: never wait for
            // the changed copy, which would turn a semantic RED into timeout.
            if observed.helps.contains(where: { $0.contains("subscription quota") }) {
                try check(observed)
                return
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw AdmissionFailure.noPublishedQuotaHelp
    }

    private func usage(session: Double, weekly: Double?, stale: Bool = false) throws -> CommandemUsage.Report {
        var exact: [String: Any] = ["captured_at": stale ? "2000-01-01T00:00:00Z" : "2099-01-01T00:00:00Z",
                                    "five_hour": ["used_percentage": session]]
        if let weekly { exact["seven_day"] = ["used_percentage": weekly] }
        let wire: [String: Any] = [
            "total": ["sessions": 0, "user_messages": 0, "assistant_messages": 0,
                      "input_tokens": 0, "output_tokens": 0],
            "projects": [], "claude": exact,
        ]
        return try JSONDecoder().decode(CommandemUsage.Report.self,
                                        from: JSONSerialization.data(withJSONObject: wire))
    }

    private func assertHeadline(_ expected: String, in observed: Observation,
                                file: StaticString = #filePath, line: UInt = #line) {
        let quotaHelp = observed.helps.filter { $0.contains("subscription quota") }
        XCTAssertFalse(quotaHelp.isEmpty, file: file, line: line)
        XCTAssertTrue(quotaHelp.contains { $0.components(separatedBy: "\n").first == expected },
                      "VISIBLE_METRIC_HEADLINE: \(quotaHelp)", file: file, line: line)
    }

    func testContextEightyIsNamedAndExplainedBeforeSessionThreeAt360Points() throws {
        let chat = CommandemChat()
        chat.promptTokens = 160_000
        chat.contextWindow = 200_000
        chat.costUSD = 9.99 // Context remains the visible metric when both exist.
        let report = try usage(session: 3, weekly: 61)
        try withObservation(ChatHeaderTelemetry(chat: chat, compact: true, claudeUsage: report)) { observed in
            assertHeadline("Context 80%: 160000 of 200000 tokens.", in: observed)
            XCTAssertTrue(observed.helps.contains { $0.contains("Session (5h): 3% used") })
            XCTAssertTrue(observed.helps.contains { $0.contains("Weekly (7d): 61% used") })
        }
    }

    func testWeeklyEightyAndSessionThreeStayDistinctAndSwapTruthfully() throws {
        for (session, weekly) in [(3.0, 80.0), (80.0, 3.0)] {
            let report = try usage(session: session, weekly: weekly)
            try withObservation(ComposerWeeklyQuotaMeter(chat: CommandemChat(), agent: "claude",
                                                          claudeUsage: report, codexQuota: nil)) { observed in
                assertHeadline("Weekly \(Int(weekly))% used.", in: observed)
                XCTAssertTrue(observed.helps.contains { $0.contains("Session (5h): \(Int(session))% used") })
            }
        }
    }

    func testTurnSpendIsNamedWithoutPretendingToBeQuotaOrOccupancy() throws {
        let chat = CommandemChat()
        chat.promptTokens = 250_000
        chat.contextWindow = 200_000
        try withObservation(ChatHeaderTelemetry(chat: chat, compact: true)) { observed in
            assertHeadline("Turn spend: 250000 cumulative input tokens.", in: observed)
            XCTAssertTrue(observed.helps.contains { $0.contains("turn SPEND") })
            XCTAssertFalse(observed.helps.contains { $0.hasPrefix("Context 125%") })
        }
    }

    func testEstimatedCostIsNamedAndExplainedBeforeQuota() throws {
        let chat = CommandemChat()
        chat.costUSD = 1.25
        try withObservation(ChatHeaderTelemetry(chat: chat, compact: true)) { observed in
            assertHeadline("Cost $1.25: estimated session cost.", in: observed)
            XCTAssertTrue(observed.helps.contains { $0.contains("flat-rate") && $0.contains("not as a billed amount") })
        }
    }

    func testMissingWeeklyNeverBecomesSessionValueOrZero() throws {
        let report = try usage(session: 80, weekly: nil)
        try withObservation(ComposerWeeklyQuotaMeter(chat: CommandemChat(), agent: "claude",
                                                      claudeUsage: report, codexQuota: nil)) { observed in
            assertHeadline("Weekly quota: exact percentage unavailable.", in: observed)
            XCTAssertTrue(observed.helps.contains { $0.contains("Session (5h): 80% used") })
            XCTAssertFalse(observed.helps.contains { $0.hasPrefix("Weekly 80%") })
        }
    }

    func testStaleWeeklyValueIsDisclosedOnTheFirstLine() throws {
        let report = try usage(session: 3, weekly: 80, stale: true)
        try withObservation(ComposerWeeklyQuotaMeter(chat: CommandemChat(), agent: "claude",
                                                      claudeUsage: report, codexQuota: nil)) { observed in
            assertHeadline("Weekly 80% used (stale).", in: observed)
            XCTAssertTrue(observed.helps.contains { $0.contains("Session (5h): 3% used") })
        }
    }

    func testDefaultConnectionHasNoInventedPercentage() throws {
        for connected in [false, true] {
            let chat = CommandemChat()
            chat.connected = connected
            try withObservation(ChatHeaderTelemetry(chat: chat, compact: true)) { observed in
                assertHeadline(connected ? "Connected" : "Disconnected", in: observed)
                XCTAssertFalse(observed.helps.contains { $0.hasPrefix("Context 0%") })
                XCTAssertFalse(observed.helps.contains { $0.hasPrefix("Cost $0.00") })
            }
        }
    }
}
