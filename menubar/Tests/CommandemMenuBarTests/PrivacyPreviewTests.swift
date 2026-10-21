import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrivacyPreviewTests: XCTestCase {
    private func header(_ status: PrivacyPreflight, mode: PrivacyMode = .standard,
                        agent: String = "codex", busy: Bool = false, compact: Bool = false) -> PrivacyPreflightHeader {
        PrivacyPreflightHeader(status: status, mode: mode, agent: agent, busy: busy,
                               compact: compact, onSelect: { _ in }, onSettings: {})
    }

    func testHealthyAllowHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.allow)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "healthy")
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Internal")
        XCTAssertEqual(status.availability, .checked)
        XCTAssertTrue(status.allowsLaunch)
        XCTAssertFalse(status.showsWarning(for: .standard))
        XCTAssertEqual(shown.tint, ComposerChip.foreground)
    }

    func testBlockedHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.block)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "blocked")
        assertHeaderContract(shown, title: "Blocked", accessibilityLabel: "Privacy: Privacy: Blocked")
        XCTAssertFalse(status.allowsLaunch)
        XCTAssertTrue(status.showsWarning(for: .standard))
        XCTAssertEqual(shown.tint, NSColor.systemOrange)
        XCTAssertTrue(header(status).modeItems.allSatisfy { $0.disabled })
    }

    func testCommandFailureHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.failure)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "failed")
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Privacy: Check failed")
        XCTAssertEqual(status.availability, .failed)
        XCTAssertEqual(shown.tint, ComposerChip.foreground)
        assertNotPermission(status)
        XCTAssertTrue(status.explanation(for: .standard).contains("still checks"))
        XCTAssertFalse((status.reason + status.compactLabel + shown.title + (shown.accessibilityLabel ?? "")).contains("CANARY"))
    }

    func testMalformedReplyHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.invalid)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status))
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Privacy: Check failed")
        XCTAssertEqual(status.availability, .failed)
        assertNotPermission(status)
        XCTAssertFalse((status.reason + status.compactLabel + shown.title + (shown.accessibilityLabel ?? "")).contains("CANARY"))
    }

    func testUnknownDecisionIsCheckFailedRatherThanKnownBlock() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.unknownDecision)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status))
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Privacy: Check failed")
        XCTAssertEqual(status.availability, .failed)
        assertNotPermission(status)
    }

    func testMissingCLIIsUnavailableRatherThanCheckingOrAllowed() async throws {
        let paths: [String?] = [nil, ""]
        for path in paths {
            let fetched = await PrivacyPreflight.fetch(commandemPath: path, project: "preview-fixture",
                agent: "codex", account: "fixture", privacyMode: .standard)
            let status = try XCTUnwrap(fetched)
            let shown = try PrivacyPreviewFixture.observe(header(status))
            assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Privacy: Unavailable")
            XCTAssertEqual(status.availability, .unavailable)
            XCTAssertEqual(shown.tint, ComposerChip.foreground)
            assertNotPermission(status)
        }
    }

    private func assertNotPermission(_ status: PrivacyPreflight, file: StaticString = #filePath,
                                     line: UInt = #line) {
        XCTAssertFalse(status.allowsLaunch, file: file, line: line)
        for mode in PrivacyMode.allCases { XCTAssertFalse(status.allows(mode), file: file, line: line) }
    }

    private func request(project: String = "preview-fixture", agent: String = "codex",
                         account: String = "fixture", mode: PrivacyMode = .standard,
                         path: String? = "/synthetic/cli") -> PrivacyPreviewRequest {
        PrivacyPreviewRequest(commandemPath: path, project: project, agent: agent,
                              account: account, privacyMode: mode)
    }

    private var allowed: PrivacyPreflight {
        PrivacyPreflight(classification: "internal", account: "fixture", posture: "unknown",
                         decision: "allow", reason: "synthetic")
    }

    func testCheckingAndEveryChangedSelectionHideTheOldPreview() throws {
        var state = PrivacyPreviewState()
        let first = request()
        let ticket = state.begin(first)
        let checking = state.presentation(for: first)
        let shown = try PrivacyPreviewFixture.observe(header(checking))
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: "Privacy: Privacy: Checking…")
        XCTAssertEqual(shown.tint, ComposerChip.foreground)
        assertNotPermission(checking)
        state.finish(allowed, for: first, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checked)
        try assertStateHeader(state.presentation(for: first), accessibilityLabel: "Privacy: Internal")
        for next in [request(project: "another-project"), request(agent: "claude"),
                     request(account: "another-profile"), request(mode: .strict), request(path: "/another/cli")] {
            XCTAssertEqual(state.presentation(for: next).availability, .checking)
            try assertStateHeader(state.presentation(for: next), accessibilityLabel: "Privacy: Privacy: Checking…")
        }
    }

    func testHeldOldCompletionAndRepeatedSameRouteCannotPublish() throws {
        var state = PrivacyPreviewState()
        let first = request(), second = request(account: "another-profile")
        let old = state.begin(first)
        let current = state.begin(second)
        state.finish(allowed, for: first, ticket: old, cancelled: false)
        XCTAssertEqual(state.presentation(for: second).availability, .checking)
        try assertStateHeader(state.presentation(for: second), accessibilityLabel: "Privacy: Privacy: Checking…")
        state.finish(PrivacyPreflight.failed(account: "another-profile"), for: second,
                     ticket: current, cancelled: false)
        XCTAssertEqual(state.presentation(for: second).availability, .failed)
        try assertStateHeader(state.presentation(for: second), accessibilityLabel: "Privacy: Privacy: Check failed")
        let repeated = state.begin(first)
        state.finish(allowed, for: first, ticket: old, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checking)
        try assertStateHeader(state.presentation(for: first), accessibilityLabel: "Privacy: Privacy: Checking…")
        state.finish(allowed, for: first, ticket: repeated, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checked)
        try assertStateHeader(state.presentation(for: first), accessibilityLabel: "Privacy: Internal")
    }

    func testCancelledCompletionIsNotSuccessfulAndNilIsFailure() throws {
        var state = PrivacyPreviewState()
        let target = request(), ticket = state.begin(target)
        state.finish(allowed, for: target, ticket: ticket, cancelled: true)
        XCTAssertEqual(state.presentation(for: target).availability, .checking)
        try assertStateHeader(state.presentation(for: target), accessibilityLabel: "Privacy: Privacy: Checking…")
        state.finish(nil, for: target, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: target).availability, .failed)
        try assertStateHeader(state.presentation(for: target), accessibilityLabel: "Privacy: Privacy: Check failed")
    }

    func testRequestIdentityUsesLiteralBytes() throws {
        let composed = request(project: "caf\u{e9}"), decomposed = request(project: "cafe\u{301}")
        XCTAssertNotEqual(composed, decomposed, "Go project identities need not normalize Unicode")
        var state = PrivacyPreviewState()
        let ticket = state.begin(composed)
        state.finish(allowed, for: composed, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: decomposed).availability, .checking)
        try assertStateHeader(state.presentation(for: decomposed), accessibilityLabel: "Privacy: Privacy: Checking…")
    }

    func testUnavailableMenuPreservesCapabilityFallbackWithoutAcknowledgement() throws {
        for (status, label) in [(PrivacyPreflight.checking(account: "fixture"), "Privacy: Privacy: Checking…"),
                                (PrivacyPreflight.failed(account: "fixture"), "Privacy: Privacy: Check failed"),
                                (PrivacyPreflight.unavailable(account: "fixture"), "Privacy: Privacy: Unavailable")] {
            try assertStateHeader(status, accessibilityLabel: label)
            assertNotPermission(status)
            XCTAssertEqual(header(status).modeItems.map(\.disabled), [false, true, true])
            XCTAssertTrue(header(status, agent: "claude").modeItems.allSatisfy { !$0.disabled })
            XCTAssertTrue(header(status, busy: true).modeItems.allSatisfy { $0.disabled })
        }
    }

    /// Unchecked states are hidden by ChatPaneView. These isolated-header
    /// controls pin its neutral short title and full status accessibility label;
    /// they do not assert that the caller displays an unchecked preview.
    private func assertHeaderContract(_ shown: PrivacyPreviewFixture.Observation,
                                      title: String, accessibilityLabel: String,
                                      file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(shown.title, title, file: file, line: line)
        XCTAssertEqual(shown.accessibilityLabel, accessibilityLabel, file: file, line: line)
        XCTAssertLessThanOrEqual(shown.title.count, 14, file: file, line: line)
    }

    private func assertStateHeader(_ status: PrivacyPreflight, accessibilityLabel: String,
                                   file: StaticString = #filePath, line: UInt = #line) throws {
        let shown = try PrivacyPreviewFixture.observe(header(status))
        assertHeaderContract(shown, title: "Standard", accessibilityLabel: accessibilityLabel,
                             file: file, line: line)
        XCTAssertEqual(shown.tint, ComposerChip.foreground, file: file, line: line)
    }

    func testEveryModeAndCompactHeaderPreserveFullAccessibleStatus() throws {
        let allow = PrivacyPreflight(classification: "internal", account: "fixture", posture: "local",
            decision: "allow", reason: "synthetic", retentionLevel: "supported")
        let block = PrivacyPreflight(classification: "internal", account: "fixture", posture: "local",
            decision: "block", reason: "synthetic", retentionLevel: "supported")
        for (mode, expectedTitle) in [(PrivacyMode.standard, "Standard"), (.incognito, "Incognito"),
                                      (.strict, "Strict Privacy")] {
            let allowed = try PrivacyPreviewFixture.observe(header(allow, mode: mode, agent: "claude"))
            let blocked = try PrivacyPreviewFixture.observe(header(block, mode: mode, agent: "claude"))
            assertHeaderContract(allowed, title: expectedTitle, accessibilityLabel: "Privacy: Internal · Local")
            assertHeaderContract(blocked, title: "Blocked", accessibilityLabel: "Privacy: Privacy: Blocked")
            XCTAssertNotEqual(allowed.title, blocked.title, "blocked must remain distinguishable from each mode")
            XCTAssertEqual(allowed.tint, ComposerChip.foreground)
            XCTAssertEqual(blocked.tint, NSColor.systemOrange)
            for (status, expectedLabel) in [(allow, "Privacy: Internal · Local"),
                                             (block, "Privacy: Privacy: Blocked")] {
                let compact = try PrivacyPreviewFixture.observe(header(status, mode: mode,
                    agent: "claude", compact: true))
                assertHeaderContract(compact, title: "", accessibilityLabel: expectedLabel)
            }
        }
    }
}
