import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class CodexQuotaTests: XCTestCase {
    func testIndicatorRendersWithoutReportedUsage() throws {
        let view = NSHostingView(rootView: CodexQuotaIndicator(commandemPath: nil, inputTokens: 0, outputTokens: 0, tokensReported: false))
        view.frame = NSRect(x: 0, y: 0, width: 600, height: 40)
        view.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        XCTAssertGreaterThan(try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).count, 100)
    }
    func testQuotaWindowsResetAndTooltip() throws {
        let raw = #"{"checkedAt":"2026-09-13T12:00:00Z","rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":25,"windowDurationMins":300,"resetsAt":2000000000},"secondary":{"usedPercent":40,"windowDurationMins":10080,"resetsAt":2000100000}}}}"#
        let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
        let now = Date(timeIntervalSince1970: 1900000000)
        let windows = report.presentationWindows(now: now)
        XCTAssertEqual(windows.map(\.usedPercentage), [25, 40])
        XCTAssertTrue(ProviderQuotaPresentation.windowLine(windows[0], now: now).contains("resets"))
        XCTAssertTrue(report.presentationWindows(now: Date(timeIntervalSince1970: 2_100_000_000))[0].stale)
        XCTAssertEqual(CodexQuotaIndicator.tokenDetail(input: 1234, output: 56, reported: true), "Latest-turn tokens: 1,234 input · 56 output")
        XCTAssertTrue(CodexQuotaIndicator.tokenDetail(input: 0, output: 0, reported: false).contains("unavailable"))
        XCTAssertTrue(CodexQuotaIndicator.tokenDetail(input: 0, output: 0, reported: true).contains("0 input · 0 output"))
    }
    func testMissingAndDifferentBucketDoNotBecomeZeroQuota() throws {
        for raw in [#"{"checkedAt":"x"}"#, #"{"checkedAt":"x","rateLimits":{"limitId":"other","primary":{"usedPercent":0}}}"#] {
            let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
            XCTAssertTrue(report.presentationWindows(now: Date()).isEmpty)
        }
    }
    func testQuotaChangesReplaceSnapshot() throws {
        func report(_ pct: Int) throws -> CodexQuotaReport {
            try JSONDecoder().decode(CodexQuotaReport.self, from: Data("{\"checkedAt\":\"x\",\"rateLimits\":{\"primary\":{\"usedPercent\":\(pct),\"windowDurationMins\":15}}}".utf8))
        }
        XCTAssertEqual(try report(0).presentationWindows(now: Date()).first?.usedPercentage, 0)
        XCTAssertEqual(try report(61).presentationWindows(now: Date()).first?.usedPercentage, 61)
    }

    func testSharedQuotaThresholdsAndHelp() {
        func window(_ percentage: Double?, status: String = "allowed",
                    overage: Bool = false, stale: Bool = false) -> ProviderQuotaWindow {
            ProviderQuotaWindow(tag: "5h", title: "Session (5h)", usedPercentage: percentage,
                                status: status, overage: overage, stale: stale, resetsAt: nil)
        }
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(59)), .healthy)
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(60)), .caution)
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(85)), .warning)
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(100)), .critical)
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(10, status: "rejected")), .critical)
        XCTAssertEqual(ProviderQuotaPresentation.tone(for: window(100, stale: true)), .unavailable)

        let help = ProviderQuotaPresentation.help(provider: "Codex", windows: [window(85)],
                                                  now: Date(), inputTokens: 1234,
                                                  outputTokens: 56, tokensReported: true)
        XCTAssertTrue(help.contains("Codex subscription quota"))
        XCTAssertTrue(help.contains("Session (5h): 85% used"))
        XCTAssertTrue(help.contains("1,234 input · 56 output"))
    }

    func testCodexMapsProviderWindowsIntoSharedPresentation() throws {
        let raw = #"{"checkedAt":"2026-09-13T12:00:00Z","rateLimits":{"primary":{"usedPercent":25,"windowDurationMins":300,"resetsAt":2000000000},"secondary":{"usedPercent":40,"windowDurationMins":10080,"resetsAt":2000100000}}}"#
        let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
        let windows = report.presentationWindows(now: Date(timeIntervalSince1970: 1_900_000_000))
        XCTAssertEqual(windows.map(\.tag), ["5h", "7d"])
        XCTAssertEqual(windows.map(\.title), ["Session (5h)", "Weekly (7d)"])
        XCTAssertEqual(windows.map(\.usedPercentage), [25, 40])
    }

    func testHeaderUsageProviderSelectionAndUnavailableCopy() {
        for provider in ChatAgentPrefs.all {
            XCTAssertEqual(UsageView.normalizedProvider(provider), provider)
        }
        XCTAssertEqual(UsageView.normalizedProvider("unknown"), "claude")
        XCTAssertEqual(UsageView.preferredProvider(selected: "codex", configuredDefault: "gemini"), "codex")
        XCTAssertEqual(UsageView.preferredProvider(selected: nil, configuredDefault: "antigravity"), "antigravity")
        XCTAssertTrue(ProviderUsageUnavailable.description(for: "gemini").contains("does not expose"))
        XCTAssertTrue(ProviderUsageUnavailable.description(for: "antigravity").contains("does not currently expose"))
        XCTAssertTrue(ProviderUsageUnavailable.description(for: "local").contains("no subscription quota"))
        XCTAssertEqual(CommandemUsage.arguments(account: "work"),
                       ["usage", "--agent", "claude", "--account", "work", "--json"])
        XCTAssertEqual(CommandemUsage.arguments(account: "work", refresh: true),
                       ["usage", "--agent", "claude", "--account", "work", "--refresh", "--json"])
    }

    func testHeaderCodexUsagePaneRenders() throws {
        let raw = #"{"checkedAt":"2026-09-15T06:00:00Z","rateLimits":{"primary":{"usedPercent":42,"windowDurationMins":300,"resetsAt":1789466400},"secondary":{"usedPercent":68,"windowDurationMins":10080,"resetsAt":1789905600}}}"#
        let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
        let view = NSHostingView(rootView: UsageView(model: CommandemModel(), initialProvider: "codex", codexPreview: report))
        view.frame = NSRect(x: 0, y: 0, width: 960, height: 720)
        view.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        XCTAssertGreaterThan(try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).count, 1_000)
    }

    func testNamedProfileUsagePaneRendersSelectedIdentity() throws {
        let view = NSHostingView(rootView: ProviderUsageUnavailable(provider: "gemini", account: "team"))
        view.frame = NSRect(x: 0, y: 0, width: 640, height: 360)
        view.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        XCTAssertGreaterThan(try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).count,
                             1_000)
    }

    func testAntigravityActivityComesFromThatAccountsFleetRow() {
        func row(_ account: String, _ source: String) -> FleetUsageRow {
            FleetUsageRow(provider: "antigravity", account: account, kind: "subscription", window: "plan",
                          evidence: "unreported", source: source)
        }
        let rows = [row("default", "today: 12 model steps in 2 conversations, 4,000 input, 9,000 cached, 700 output tokens (read from Antigravity's own step log); quota percentage and reset are not reported by Antigravity"),
                    row("work", "no Antigravity transcripts found for this account; quota percentage and reset are not reported by Antigravity")]
        XCTAssertEqual(ProviderUsageUnavailable.activity(rows: rows, provider: "antigravity", account: "default"),
                       "today: 12 model steps in 2 conversations, 4,000 input, 9,000 cached, 700 output tokens (read from Antigravity's own step log)")
        XCTAssertEqual(ProviderUsageUnavailable.activity(rows: rows, provider: "antigravity", account: "work"),
                       "no Antigravity transcripts found for this account")
        XCTAssertNil(ProviderUsageUnavailable.activity(rows: rows, provider: "antigravity", account: "other"))
        XCTAssertNil(ProviderUsageUnavailable.activity(rows: nil, provider: "antigravity", account: "default"))
        XCTAssertNil(ProviderUsageUnavailable.activity(rows: rows, provider: "gemini", account: "default"))
    }
}
