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
        XCTAssertTrue(report.label(now: now).contains("5h: 25% used"))
        XCTAssertTrue(report.label(now: now).contains("7d: 40% used"))
        XCTAssertTrue(report.detail(now: now).contains("resets"))
        XCTAssertTrue(report.label(now: Date(timeIntervalSince1970: 2100000000)).contains("refreshing"))
        XCTAssertEqual(CodexQuotaIndicator.tokenDetail(input: 1234, output: 56, reported: true), "Latest reported tokens: 1234 in · 56 out")
        XCTAssertTrue(CodexQuotaIndicator.tokenDetail(input: 0, output: 0, reported: false).contains("unavailable"))
        XCTAssertTrue(CodexQuotaIndicator.tokenDetail(input: 0, output: 0, reported: true).contains("0 in · 0 out"))
    }
    func testMissingAndDifferentBucketDoNotBecomeZeroQuota() throws {
        for raw in [#"{"checkedAt":"x"}"#, #"{"checkedAt":"x","rateLimits":{"limitId":"other","primary":{"usedPercent":0}}}"#] {
            let report = try JSONDecoder().decode(CodexQuotaReport.self, from: Data(raw.utf8))
            XCTAssertEqual(report.label(now: Date()), "Codex: quota unavailable")
        }
    }
    func testQuotaChangesReplaceSnapshot() throws {
        func report(_ pct: Int) throws -> CodexQuotaReport {
            try JSONDecoder().decode(CodexQuotaReport.self, from: Data("{\"checkedAt\":\"x\",\"rateLimits\":{\"primary\":{\"usedPercent\":\(pct),\"windowDurationMins\":15}}}".utf8))
        }
        XCTAssertTrue(try report(0).label(now: Date()).contains("15m: 0% used"))
        XCTAssertTrue(try report(61).label(now: Date()).contains("15m: 61% used"))
    }
}
