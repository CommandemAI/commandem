import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner request, 2026-10-22: "what happened to the usage info in the chat
/// input areas? i want the info on mouseover". The composer redesign
/// (d895330c) moved the quota chips out of the always-visible strip into
/// the ONE telemetry glyph's click popover, but the glyph's own doc comment
/// always promised "details on hover/click" and only click ever shipped --
/// this file pins the hover half (`ChatHeaderTelemetry.compactHoverHelp`,
/// surfaced via its pure sibling `quotaOrTokensHoverText`) for Claude, Codex,
/// and every other agent, plus a BEHAVIORAL proof that the real `.help()`
/// text actually reaches a mounted view (tooltips never render in the
/// off-screen snapshot harness, so a pixel check could not catch a
/// regression here).
@MainActor
final class ChatHeaderUsageHoverTests: XCTestCase {

    // MARK: pure text -- Claude

    private func claudeUsageFixture(fiveHour: Double, sevenDay: Double, stale: Bool = false) throws -> CommandemUsage.Report {
        let capturedAt = stale
            ? ISO8601DateFormatter().string(from: Date().addingTimeInterval(-25 * 3600))
            : ISO8601DateFormatter().string(from: Date())
        let raw = """
        {"total":{},"projects":[],"claude":{"captured_at":"\(capturedAt)",
         "five_hour":{"used_percentage":\(fiveHour)},"seven_day":{"used_percentage":\(sevenDay)}}}
        """
        return try JSONDecoder().decode(CommandemUsage.Report.self, from: Data(raw.utf8))
    }

    /// Weekly-only plan: no five_hour window is reported, so there must be no
    /// "Session (5h)" row at all (not an "unavailable" phantom). Both-window
    /// and zero/full values keep their rows.
    func testWeeklyOnlyClaudeReportHasNoPhantomSessionRow() throws {
        let capturedAt = ISO8601DateFormatter().string(from: Date())
        let weeklyOnly = try JSONDecoder().decode(CommandemUsage.Report.self, from: Data("""
        {"total":{},"projects":[],"claude":{"captured_at":"\(capturedAt)","seven_day":{"used_percentage":0}}}
        """.utf8))
        let tags = ClaudeQuotaPresentation.windows(usage: weeklyOnly, rateLimit: nil).map(\.tag)
        XCTAssertEqual(tags, ["7d"])
        let help = ClaudeQuotaPresentation.help(usage: weeklyOnly, rateLimit: nil, promptTokens: 0,
                                                outputTokens: 0, tokenUsageReported: false)
        XCTAssertFalse(help.contains("Session (5h)"), help)
        XCTAssertTrue(help.contains("Weekly (7d): 0% used"), help)

        XCTAssertEqual(ClaudeQuotaPresentation.windows(usage: nil, rateLimit: nil).map(\.tag), ["7d"])
        let both = try claudeUsageFixture(fiveHour: 0, sevenDay: 100)
        XCTAssertEqual(ClaudeQuotaPresentation.windows(usage: both, rateLimit: nil).map(\.tag), ["5h", "7d"])
        // A live five_hour limit event is 5h evidence even with no exact percentage.
        let live = CommandemChat.RateLimit(status: "allowed", type: "five_hour", resetsAt: nil, overage: false)
        XCTAssertEqual(ClaudeQuotaPresentation.windows(usage: weeklyOnly, rateLimit: live).map(\.tag), ["5h", "7d"])
    }

    func testClaudeHoverTextCarriesBothQuotaWindows() throws {
        let usage = try claudeUsageFixture(fiveHour: 42, sevenDay: 10)
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "claude", claudeUsage: usage, codexQuota: nil, rateLimit: nil,
            promptTokens: 1234, outputTokens: 56, tokenUsageReported: true,
            contextLabel: "1.2k/200.0k · 1%", hasContext: true)
        XCTAssertTrue(text.contains("Claude subscription quota"))
        XCTAssertTrue(text.contains("Session (5h): 42% used"), text)
        XCTAssertTrue(text.contains("Weekly (7d): 10% used"), text)
        XCTAssertTrue(text.contains("1,234 input · 56 output"))
    }

    func testClaudeHoverTextMatchesExistingClickPopoverHelp() throws {
        // ClaudeQuotaPresentation.help is the SAME function the click
        // popover (ChatPaneView.usageHelp, ChatComposerViews.swift) calls --
        // this proves the refactor did not fork the logic into two texts.
        let usage = try claudeUsageFixture(fiveHour: 5, sevenDay: 1)
        let rateLimit = CommandemChat.RateLimit(status: "allowed_warning", type: "five_hour",
                                                resetsAt: nil, overage: false)
        let viaHelper = ClaudeQuotaPresentation.help(usage: usage, rateLimit: rateLimit,
                                                     promptTokens: 10, outputTokens: 20,
                                                     tokenUsageReported: true)
        let viaHover = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "claude", claudeUsage: usage, codexQuota: nil, rateLimit: rateLimit,
            promptTokens: 10, outputTokens: 20, tokenUsageReported: true,
            contextLabel: "", hasContext: false)
        XCTAssertEqual(viaHelper, viaHover)
        XCTAssertTrue(viaHover.contains("Live limit: allowed_warning"))
    }

    func testClaudeHoverTextNotesStaleExactPercentages() throws {
        let usage = try claudeUsageFixture(fiveHour: 80, sevenDay: 50, stale: true)
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "claude", claudeUsage: usage, codexQuota: nil, rateLimit: nil,
            promptTokens: 0, outputTokens: 0, tokenUsageReported: false,
            contextLabel: "", hasContext: false)
        XCTAssertTrue(text.contains("may be stale"), text)
    }

    // MARK: pure text -- Codex

    private func codexReportFixture() throws -> CodexQuotaReport {
        let raw = #"{"checkedAt":"2026-10-22T12:00:00Z","rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":33,"windowDurationMins":300},"secondary":{"usedPercent":77,"windowDurationMins":10080}}}}"#
        return try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
    }

    func testCodexHoverTextCarriesBothQuotaWindowsAndTokens() throws {
        let report = try codexReportFixture()
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "codex", claudeUsage: nil, codexQuota: report, rateLimit: nil,
            promptTokens: 777, outputTokens: 88, tokenUsageReported: true,
            contextLabel: "ignored for codex", hasContext: true)
        XCTAssertTrue(text.contains("Codex subscription quota"))
        XCTAssertTrue(text.contains("Session (5h): 33% used"), text)
        XCTAssertTrue(text.contains("Weekly (7d): 77% used"), text)
        XCTAssertTrue(text.contains("777 input · 88 output"))
    }

    func testCodexHoverTextMatchesIndicatorsOwnHelper() throws {
        // CodexQuotaIndicator.help is the SAME static function the click
        // popover's indicator view already calls -- reused, not forked.
        let report = try codexReportFixture()
        let windows = report.presentationWindows(now: Date(timeIntervalSince1970: 1_900_000_000))
        let viaHelper = CodexQuotaIndicator.help(report: report, windows: windows,
                                                 now: Date(timeIntervalSince1970: 1_900_000_000),
                                                 inputTokens: 1, outputTokens: 2, tokensReported: true)
        let viaHover = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "codex", claudeUsage: nil, codexQuota: report, rateLimit: nil,
            promptTokens: 1, outputTokens: 2, tokenUsageReported: true,
            contextLabel: "", hasContext: false, now: Date(timeIntervalSince1970: 1_900_000_000))
        XCTAssertEqual(viaHelper, viaHover)
    }

    func testCodexHoverTextBeforeAnyFetchIsHonestNotBlank() {
        // Before the lightweight mount-time fetch resolves (codexQuota ==
        // nil), the hover must still say SOMETHING useful rather than empty
        // text -- CodexQuotaIndicator.help already degrades gracefully to
        // "Quota unavailable" wording in this shape.
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "codex", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 0, outputTokens: 0, tokenUsageReported: false,
            contextLabel: "", hasContext: false)
        XCTAssertFalse(text.isEmpty)
        XCTAssertTrue(text.contains("Codex subscription quota"))
        XCTAssertTrue(text.contains("Quota unavailable"), text)
    }

    // MARK: pure text -- every other agent (gemini, antigravity, goose, local, ...)

    func testOtherAgentHoverTextShowsTokensAndContextPercent() {
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "gemini", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 4200, outputTokens: 310, tokenUsageReported: true,
            contextLabel: "4.2k/200.0k · 2%", hasContext: true)
        XCTAssertEqual(text, "Gemini CLI: 4200 in \u{00B7} 310 out\n4.2k/200.0k · 2%")
    }

    func testOtherAgentHoverTextOmitsContextLineWhenNoContextWindowIsKnown() {
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "local", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 10, outputTokens: 3, tokenUsageReported: true,
            contextLabel: "unused", hasContext: false)
        XCTAssertEqual(text, "Local: 10 in \u{00B7} 3 out")
    }

    // MARK: behavioral proof -- the REAL mounted view's .help() / toolTip
    //
    // Plain NSView.subviews traversal under-counts SwiftUI content (most of
    // it has no 1:1 NSView), so this walks the ACCESSIBILITY tree too --
    // the same traversal SidebarProjectTooltipHostedTests uses to observe a
    // SwiftUI `.help()` from outside the view.

    private func nodes(_ root: NSView) -> [AnyObject] {
        var queue: [Any] = [root]
        var seen: Set<ObjectIdentifier> = []
        var result: [AnyObject] = []
        while !queue.isEmpty && result.count < 4096 {
            let object = queue.removeFirst() as AnyObject
            guard seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                queue += object.accessibilityChildren?() ?? []
                queue += object.accessibilityChildrenInNavigationOrder?() ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func helpStrings(_ root: NSView) -> [String] {
        nodes(root).flatMap { node -> [String] in
            var values: [String] = []
            if let accessible = node as? any NSAccessibilityProtocol,
               let value = accessible.accessibilityHelp(), !value.isEmpty {
                values.append(value)
            } else if let value = node.accessibilityHelp?(), !value.isEmpty {
                values.append(value)
            }
            if let view = node as? NSView, let value = view.toolTip, !value.isEmpty {
                values.append(value)
            }
            return values
        }
    }

    private struct Mounted {
        let window: NSWindow
        let host: NSHostingView<AnyView>
        @MainActor func close() {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
    }

    /// `.help()` on a plain-styled SwiftUI Button (no backing NSButton) only
    /// surfaces through the ACCESSIBILITY tree, which SwiftUI only builds
    /// when accessibility is actually forced on -- in a headless XCTest run
    /// with no VoiceOver/AX client listening, nothing requests it by
    /// default. `SidebarProjectTooltipHostedTests` (whose "legacy" arm is
    /// the SAME plain `.help(legacyText)` modifier) forces it via
    /// `.environment(\.accessibilityEnabled, true)` on the mounted root --
    /// mirrored here, plus `.accessibilityElement(children: .contain)` so
    /// the container itself doesn't swallow the button's own AX node. Also
    /// `orderFront` (not `orderOut`) without `makeKey`/`makeMain`, which
    /// shows the window in z-order without taking keyboard focus from
    /// whatever app is active, matching that same test's AX-only case.
    private func mount<V: View>(_ view: V) -> Mounted {
        _ = NSApplication.shared
        let wrapped = AnyView(
            view.environment(\.accessibilityEnabled, true)
                .accessibilityElement(children: .contain))
        let host = NSHostingView(rootView: wrapped)
        host.frame = NSRect(x: 0, y: 0, width: 240, height: 40)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.hasShadow = false
        window.animationBehavior = .none
        window.contentView = host
        window.setFrameOrigin(NSPoint(x: 80, y: 80))
        window.orderFront(nil)
        host.layoutSubtreeIfNeeded()
        return Mounted(window: window, host: host)
    }

    private enum FixtureFailure: Error { case helpTextNeverPublished }

    /// SwiftUI publishes its accessibility tree (what `.help()` surfaces
    /// through) a tick after layout, not synchronously inside
    /// `layoutSubtreeIfNeeded()`. Poll briefly instead of asserting on the
    /// very first traversal. Pumps the run loop synchronously (the
    /// `ChatTabRootCloseAffordanceTests` pattern) rather than `async`
    /// `Task.sleep` -- an async XCTestCase method mounting/tearing down an
    /// NSWindow on this toolchain surfaced an unrelated async-lifecycle
    /// "InvalidTransition...failed(deinit)" runtime error with no connection
    /// to this file's own logic; the synchronous form sidesteps it.
    private func waitForHelp(containing needle: String, in host: NSView) throws {
        let deadline = Date().addingTimeInterval(3)
        while Date() < deadline {
            if helpStrings(host).contains(where: { $0.contains(needle) }) { return }
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        throw FixtureFailure.helpTextNeverPublished
    }

    func testMountedCompactGlyphExposesClaudeQuotaOnHover() throws {
        let usage = try claudeUsageFixture(fiveHour: 61, sevenDay: 9)
        let chat = CommandemChat()
        chat.connected = true
        let mounted = mount(ChatHeaderTelemetry(chat: chat, compact: true,
                                                agent: "claude", claudeUsage: usage))
        defer { mounted.close() }
        try waitForHelp(containing: "Session (5h): 61% used", in: mounted.host)
        let strings = helpStrings(mounted.host).joined(separator: "\n")
        XCTAssertTrue(strings.contains("Click for the full breakdown"), strings)
    }

    func testMountedCompactGlyphExposesCodexQuotaOnHover() throws {
        let report = try codexReportFixture()
        let chat = CommandemChat()
        chat.connected = true
        let mounted = mount(ChatHeaderTelemetry(chat: chat, compact: true,
                                                agent: "codex", codexQuota: report))
        defer { mounted.close() }
        try waitForHelp(containing: "Session (5h): 33% used", in: mounted.host)
        let strings = helpStrings(mounted.host).joined(separator: "\n")
        XCTAssertTrue(strings.contains("Weekly (7d): 77% used"), strings)
    }

    func testMountedCompactGlyphExposesOtherAgentTokensOnHover() throws {
        let chat = CommandemChat()
        chat.connected = true
        chat.promptTokens = 999
        chat.outputTokens = 42
        chat.tokenUsageReported = true  // counts are only shown when the engine reported them
        chat.contextWindow = 200_000
        let mounted = mount(ChatHeaderTelemetry(chat: chat, compact: true, agent: "gemini"))
        defer { mounted.close() }
        try waitForHelp(containing: "Gemini CLI: 999 in", in: mounted.host)
        let strings = helpStrings(mounted.host).joined(separator: "\n")
        XCTAssertTrue(strings.contains("out"), strings)
    }

    func testBareCallSiteDefaultsStayInertAndDoNotCrash() {
        // Every pre-existing bare `ChatHeaderTelemetry(chat:)` call
        // (Snapshot.swift's two fixtures) must keep compiling and rendering
        // with the new parameters all defaulted -- the hover text simply
        // reports the claude-default, no-data state rather than crashing.
        let chat = CommandemChat()
        let mounted = mount(ChatHeaderTelemetry(chat: chat, compact: true))
        defer { mounted.close() }
        XCTAssertNotNil(mounted.host.rootView)
    }
}
