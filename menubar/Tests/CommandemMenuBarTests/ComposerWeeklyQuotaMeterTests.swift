import XCTest
@testable import CommandemMenuBar

/// UNRUN: requires the native macOS host. These pure controls precede the leaf implementation.
@MainActor
final class ComposerWeeklyQuotaMeterTests: XCTestCase {
    typealias Meter = ComposerWeeklyQuotaPresentation

    private func window(_ value: Double?, tag: String = "7d", stale: Bool = false,
                        overage: Bool = false) -> ProviderQuotaWindow {
        .init(tag: tag, title: "Weekly (7d)", usedPercentage: value, status: "allowed",
              overage: overage, stale: stale, resetsAt: nil)
    }

    func testExactThresholdsHaveHealthyOpposites() {
        for (value, tone) in [(0.0, Meter.Tone.good), (69.999, .good), (70, .warn),
                              (89.999, .warn), (90, .bad), (100, .bad), (130, .bad)] {
            XCTAssertEqual(Meter(window: window(value)).tone, tone, "\(value)")
        }
        XCTAssertEqual(Meter(window: window(15, overage: true)).tone, .bad)
        XCTAssertEqual(Meter(window: window(15)).tone, .good)
        let overageWithoutPercent = Meter(window: window(nil, overage: true))
        XCTAssertEqual(overageWithoutPercent.tone, .bad)
        XCTAssertEqual(overageWithoutPercent.percentageText, "?")
        XCTAssertEqual(Meter(window: window(nil, stale: true, overage: true)).tone, .unavailable)
        XCTAssertEqual(Meter(window: window(.nan, overage: true)).tone, .unavailable)
    }

    func testUnknownStaleAndNonfiniteNeverBecomeHealthyZero() {
        let invalidValues: [Double?] = [nil, .nan, .infinity, -.infinity, -1]
        for value in invalidValues {
            let meter = Meter(window: window(value))
            XCTAssertEqual(meter.tone, .unavailable)
            XCTAssertEqual(meter.percentageText, "?")
            XCTAssertEqual(meter.fillFraction, 0)
        }
        let stale = Meter(window: window(95, stale: true, overage: true))
        XCTAssertEqual(stale.tone, .unavailable)
        XCTAssertEqual(stale.percentageText, "95%")
        XCTAssertEqual(Meter(window: window(95)).tone, .bad)
    }

    func testFillAndLabelStayBoundedForExtremeFiniteValues() {
        XCTAssertEqual(Meter(window: window(0)).fillFraction, 0)
        XCTAssertEqual(Meter(window: window(70)).fillFraction, 0.7, accuracy: 0.0001)
        let extreme = Meter(window: window(.greatestFiniteMagnitude))
        XCTAssertEqual(extreme.fillFraction, 1)
        XCTAssertEqual(extreme.percentageText, "999+%")
        XCTAssertEqual(extreme.tone, .bad)
        XCTAssertFalse(Meter.canUseExistingDetails([window(.nan)]))
        XCTAssertFalse(Meter.canUseExistingDetails([window(-1)]))
        XCTAssertFalse(Meter.canUseExistingDetails([window(.greatestFiniteMagnitude)]))
        XCTAssertTrue(Meter.canUseExistingDetails([window(70)]))
    }

    func testSelectsWeeklyInsteadOfSessionAndHidesUnsupportedAgents() {
        let session = window(99, tag: "5h"), weekly = window(12)
        XCTAssertEqual(Meter.select(agent: "claude", claudeWindows: [session, weekly],
                                   codexWindows: [], hasCodexReport: false)?.percentageText, "12%")
        XCTAssertEqual(Meter.select(agent: "codex", claudeWindows: [window(88)],
                                   codexWindows: [session, weekly], hasCodexReport: true)?.percentageText, "12%")
        for agent in ["gemini", "antigravity", "local", "unknown"] {
            XCTAssertNil(Meter.select(agent: agent, claudeWindows: [weekly],
                                      codexWindows: [weekly], hasCodexReport: true))
        }
    }

    func testMalformedDetailsAreRemovedBeforeExistingIntegerFormatting() {
        let valid = window(30)
        let invalidReset = ProviderQuotaWindow(tag: "7d", title: "Weekly (7d)", usedPercentage: 30,
                                              status: "allowed", overage: false, stale: false,
                                              resetsAt: Date(timeIntervalSince1970: .infinity))
        XCTAssertFalse(Meter.canUseExistingDetails([invalidReset]))
        let sanitized = Meter.safeDetailWindows([valid, window(.nan), invalidReset])
        XCTAssertEqual(sanitized[0], valid)
        XCTAssertNil(sanitized[1].usedPercentage)
        XCTAssertNil(sanitized[2].resetsAt)
        XCTAssertTrue(Meter.canUseExistingDetails(sanitized))
    }

    func testClaudeDetailGuardIncludesEveryRawAndPerModelPercentage() {
        func real(_ values: [Double?]) -> CommandemUsage.Real {
            let windows = values.map { value in
                value.map { CommandemUsage.RealWindow(usedPercentage: $0, status: nil) }
            }
            return .init(capturedAt: nil, model: nil, fiveHour: windows[0], sevenDay: windows[1],
                         sevenDayOpus: windows[2], sevenDaySonnet: windows[3])
        }
        let healthy: [Double?] = [10, 20, 30, 40]
        XCTAssertTrue(Meter.canUseClaudeDetails(real: real(healthy), windows: [window(20)]))
        XCTAssertTrue(Meter.canUseClaudeDetails(real: nil, windows: [window(nil)]))
        for index in healthy.indices {
            for invalid in [Double.nan, .infinity, -.infinity, -1, .greatestFiniteMagnitude] {
                var values = healthy
                values[index] = invalid
                XCTAssertFalse(Meter.canUseClaudeDetails(real: real(values), windows: [window(20)]),
                               "raw percentage \(index) must be admitted before callback invocation")
            }
        }
        XCTAssertFalse(Meter.canUseClaudeDetails(real: real(healthy), windows: [window(.nan)]))
    }

    func testMissingReportIsUnknownButActualCodexWithoutWeeklyIsHidden() {
        let missing = Meter.select(agent: "codex", claudeWindows: [], codexWindows: [], hasCodexReport: false)
        XCTAssertEqual(missing?.tone, .unavailable)
        XCTAssertEqual(missing?.percentageText, "?")
        XCTAssertNil(Meter.select(agent: "codex", claudeWindows: [],
                                  codexWindows: [window(10, tag: "5h")], hasCodexReport: true))
        XCTAssertEqual(Meter.select(agent: "claude", claudeWindows: [],
                                   codexWindows: [], hasCodexReport: false)?.tone, .unavailable)
    }

    func testActualCodexWindowsUseWeeklyBucketAndExistingResetStaleness() throws {
        let raw = #"{"checkedAt":"unknown","rateLimits":{"primary":{"usedPercent":95,"windowDurationMins":300},"secondary":{"usedPercent":30,"windowDurationMins":10080,"resetsAt":2000000000}}}"#
        let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
        func selection(now: Double) -> Meter? {
            Meter.select(agent: "codex", claudeWindows: [],
                         codexWindows: report.presentationWindows(now: Date(timeIntervalSince1970: now)),
                         hasCodexReport: true)
        }
        XCTAssertEqual(selection(now: 1_900_000_000)?.percentageText, "30%")
        XCTAssertEqual(selection(now: 1_900_000_000)?.tone, .good)
        XCTAssertEqual(selection(now: 2_100_000_000)?.tone, .unavailable)
        XCTAssertEqual(Meter.select(agent: "claude",
                                   claudeWindows: ClaudeQuotaPresentation.windows(usage: nil, rateLimit: nil),
                                   codexWindows: [], hasCodexReport: false)?.tone, .unavailable)
        XCTAssertLessThanOrEqual(ComposerWeeklyQuotaMeter.maxWidth, 76)
    }

    // Trigger 2026-11-30: "Weekly 11%" in one chat and "Weekly 4%" in another were
    // read as one account. The chip must name whose number it is.
    func testChipNamesTheAccountItBelongsTo() {
        XCTAssertEqual(Meter.accountLabel(""), "default")
        XCTAssertEqual(Meter.accountLabel("default"), "default")
        XCTAssertEqual(Meter.accountLabel("share-scarcrux-com"), "share-scarcrux-com")
        let a = Meter.chipSubtitle(account: "default", stale: false)
        let b = Meter.chipSubtitle(account: "share-scarcrux-com", stale: false)
        XCTAssertNotEqual(a, b, "two panes on different accounts must render distinct labels")
        XCTAssertEqual(a, "default")
    }

    func testStaleReadingIsMarkedInTheChipNotShownAsCurrent() {
        XCTAssertEqual(Meter.chipSubtitle(account: "default", stale: true), "stale \u{B7} default")
        XCTAssertFalse(Meter.chipSubtitle(account: "default", stale: false).contains("stale"))
    }

    func testHoverContextStatesAccountWindowAsOfAndReset() {
        let reset = Date(timeIntervalSince1970: 1_796_554_800)
        let asOf = Date(timeIntervalSince1970: 1_796_000_000)
        let now = Date(timeIntervalSince1970: 1_796_100_000)
        let text = Meter.hoverContext(account: "", asOf: asOf, resetsAt: reset, stale: true, now: now)
        XCTAssertTrue(text.contains("Account: default profile"), text)
        XCTAssertTrue(text.contains("Window: weekly (7 days)"), text)
        XCTAssertTrue(text.contains("As of:"), text)
        XCTAssertTrue(text.contains("Resets:"), text)
        XCTAssertTrue(text.contains("stale"), text)
        let unknown = Meter.hoverContext(account: "x", asOf: nil, resetsAt: nil, stale: false, now: now)
        XCTAssertTrue(unknown.contains("As of: unknown"), unknown)
        XCTAssertTrue(unknown.contains("Resets: unknown"), unknown)
    }

    func testVisibleChipIsGaugeAndPercentWithoutTheClippedWords() {
        let meter = Meter(window: window(48))
        let chip = ComposerWeeklyQuotaMeter.visibleChip(percentageText: meter.percentageText, fillFraction: meter.fillFraction)
        XCTAssertEqual(chip.percentageText, "48%")
        XCTAssertEqual(chip.fillFraction, 0.48, accuracy: 0.001)
        XCTAssertFalse(chip.showsWeeklyWord)
        XCTAssertFalse(chip.showsAccountLine)
        XCTAssertEqual(ComposerWeeklyQuotaMeter.contextTokenLine(promptTokens: 1200, contextWindow: 200000),
                       "Context: 1200 of 200000 tokens.")
        XCTAssertNil(ComposerWeeklyQuotaMeter.contextTokenLine(promptTokens: 1, contextWindow: 0))
    }
}
