import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PrivacyPreviewTests: XCTestCase {
    private func header(_ status: PrivacyPreflight, mode: PrivacyMode = .standard,
                        agent: String = "codex", busy: Bool = false) -> PrivacyPreflightHeader {
        PrivacyPreflightHeader(status: status, mode: mode, agent: agent, busy: busy,
                               onSelect: { _ in }, onSettings: {})
    }

    func testHealthyAllowHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.allow)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "healthy")
        XCTAssertEqual(shown.title, "Internal", "PREVIEW_EXPECTATION: healthy allow must stay visible")
        XCTAssertEqual(status.availability, .checked)
        XCTAssertTrue(status.allowsLaunch)
        XCTAssertFalse(status.showsWarning(for: .standard))
        XCTAssertEqual(shown.tint, ComposerChip.foreground)
    }

    func testBlockedHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.block)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "blocked")
        XCTAssertEqual(shown.title, "Privacy: Blocked", "PREVIEW_EXPECTATION: blocked must stay visible")
        XCTAssertFalse(status.allowsLaunch)
        XCTAssertTrue(status.showsWarning(for: .standard))
        XCTAssertEqual(shown.tint, NSColor.systemOrange)
        XCTAssertTrue(header(status).modeItems.allSatisfy { $0.disabled })
    }

    func testCommandFailureHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.failure)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status), imageName: "failed")
        XCTAssertEqual(shown.title, "Privacy: Check failed", "PREVIEW_EXPECTATION: command failure must stay visible")
        XCTAssertEqual(status.availability, .failed)
        XCTAssertEqual(shown.tint, NSColor.systemOrange)
        assertNotPermission(status)
        XCTAssertTrue(status.explanation(for: .standard).contains("still checks"))
        XCTAssertFalse((status.reason + status.compactLabel + shown.title).contains("CANARY"))
    }

    func testMalformedReplyHeader() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.invalid)
        let status = try XCTUnwrap(fetched)
        let shown = try PrivacyPreviewFixture.observe(header(status))
        XCTAssertEqual(shown.title, "Privacy: Check failed")
        XCTAssertEqual(status.availability, .failed)
        assertNotPermission(status)
        XCTAssertFalse((status.reason + status.compactLabel + shown.title).contains("CANARY"))
    }

    func testUnknownDecisionIsCheckFailedRatherThanKnownBlock() async throws {
        let fetched = try await PrivacyPreviewFixture.fetch(.unknownDecision)
        let status = try XCTUnwrap(fetched)
        XCTAssertEqual(try PrivacyPreviewFixture.observe(header(status)).title, "Privacy: Check failed")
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
            XCTAssertEqual(shown.title, "Privacy: Unavailable")
            XCTAssertEqual(status.availability, .unavailable)
            XCTAssertEqual(shown.tint, NSColor.systemOrange)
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
        XCTAssertEqual(try PrivacyPreviewFixture.observe(header(checking)).title, "Privacy: Checking…")
        assertNotPermission(checking)
        state.finish(allowed, for: first, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checked)
        for next in [request(project: "another-project"), request(agent: "claude"),
                     request(account: "another-profile"), request(mode: .strict), request(path: "/another/cli")] {
            XCTAssertEqual(state.presentation(for: next).availability, .checking)
        }
    }

    func testHeldOldCompletionAndRepeatedSameRouteCannotPublish() {
        var state = PrivacyPreviewState()
        let first = request(), second = request(account: "another-profile")
        let old = state.begin(first)
        let current = state.begin(second)
        state.finish(allowed, for: first, ticket: old, cancelled: false)
        XCTAssertEqual(state.presentation(for: second).availability, .checking)
        state.finish(PrivacyPreflight.failed(account: "another-profile"), for: second,
                     ticket: current, cancelled: false)
        XCTAssertEqual(state.presentation(for: second).availability, .failed)
        let repeated = state.begin(first)
        state.finish(allowed, for: first, ticket: old, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checking)
        state.finish(allowed, for: first, ticket: repeated, cancelled: false)
        XCTAssertEqual(state.presentation(for: first).availability, .checked)
    }

    func testCancelledCompletionIsNotSuccessfulAndNilIsFailure() {
        var state = PrivacyPreviewState()
        let target = request(), ticket = state.begin(target)
        state.finish(allowed, for: target, ticket: ticket, cancelled: true)
        XCTAssertEqual(state.presentation(for: target).availability, .checking)
        state.finish(nil, for: target, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: target).availability, .failed)
    }

    func testRequestIdentityUsesLiteralBytes() {
        let composed = request(project: "caf\u{e9}"), decomposed = request(project: "cafe\u{301}")
        XCTAssertNotEqual(composed, decomposed, "Go project identities need not normalize Unicode")
        var state = PrivacyPreviewState()
        let ticket = state.begin(composed)
        state.finish(allowed, for: composed, ticket: ticket, cancelled: false)
        XCTAssertEqual(state.presentation(for: decomposed).availability, .checking)
    }

    func testUnavailableMenuPreservesCapabilityFallbackWithoutAcknowledgement() {
        for status in [PrivacyPreflight.checking(account: "fixture"),
                       PrivacyPreflight.failed(account: "fixture"), PrivacyPreflight.unavailable(account: "fixture")] {
            assertNotPermission(status)
            XCTAssertEqual(header(status).modeItems.map(\.disabled), [false, true, true])
            XCTAssertTrue(header(status, agent: "claude").modeItems.allSatisfy { !$0.disabled })
            XCTAssertTrue(header(status, busy: true).modeItems.allSatisfy { $0.disabled })
        }
    }
}
