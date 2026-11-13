import Foundation
import XCTest
@testable import CommandemMenuBar

/// Decision + real preference/pin controls with source wiring checks. These do
/// not mount a ChatPane or claim that its private SwiftUI State was exercised.
@MainActor
final class ProfileAccountPrivatePinCommitTests: XCTestCase {
    private func withPrivatePin(_ body: (String, String) throws -> Void) throws {
        let project = "profile-commit-" + UUID().uuidString
        let key = project + "\u{1}tab:0"
        let suite = "profile-commit-defaults-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let lease = OpenChatTabMounts.Lease()
        defer {
            ProfileDefaultAccountSwitch.clearPrivatePin(agent: "claude", project: project, preferenceKey: key)
            OpenChatTabMounts.shared.remove(lease)
            TestPrefsOverride.active = old
            defaults.removePersistentDomain(forName: suite)
        }
        AgentAccountPrefs.setGlobal("default", agent: "claude")
        OpenChatTabMounts.shared.update(lease, tabs: [.init(project: project, preferenceKey: key,
            agent: "claude", chatStarted: false, ephemeral: true, fileTab: false)])
        _ = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "default")
        try body(project, key)
    }

    func testUnchangedDecisionLeavesTheRealVolatilePinIntact() throws {
        try withPrivatePin { project, key in
            XCTAssertEqual(ChatPaneView.profileSwitchDecision(current: "default", requested: "default",
                                                               busy: false, clearOverride: false), .unchanged)
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "default")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: project, preferenceKey: key))
        }
    }

    func testDeferredDecisionRetainsPinUntilTheExplicitCommit() throws {
        try withPrivatePin { project, key in
            XCTAssertEqual(ChatPaneView.profileSwitchDecision(current: "default", requested: "spare",
                                                               busy: true, clearOverride: false), .deferUntilIdle)
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "default")
            ProfileDefaultAccountSwitch.commitExplicitAccount("spare", agent: "claude", project: project, preferenceKey: key)
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: project, preferenceKey: key), "spare")
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "spare", "a completed choice must not remain shadowed by the old volatile pin")
        }
    }

    func testWorkModeCommitCannotLeaveAStalePinAndClearOverrideInherits() throws {
        try withPrivatePin { project, key in
            ProfileDefaultAccountSwitch.commitExplicitAccount("spare", agent: "claude", project: project, preferenceKey: key)
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "spare")
            ProfileDefaultAccountSwitch.commitExplicitAccount("work", agent: "claude", project: project,
                                                              preferenceKey: key, clearOverride: true)
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: project, preferenceKey: key))
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "work")
        }
    }

    func testPaneRequestDoesNotRetirePinsAndBothCommitCallersUseTheAuthority() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/CommandemChatPane.swift"), encoding: .utf8)
        func section(_ begin: String, _ end: String) throws -> String {
            let start = try XCTUnwrap(source.range(of: begin)).lowerBound
            let finish = try XCTUnwrap(source.range(of: end, range: start..<source.endIndex)).lowerBound
            return String(source[start..<finish])
        }
        let request = try section("private func requestAgentAccount(", "private func applyAgentAccount(")
        XCTAssertFalse(request.contains("clearPrivatePin("), "a no-op or deferred request must retain its pin")
        XCTAssertFalse(request.contains("commitExplicitAccount("), "the request must not pre-commit a busy switch")
        let apply = try section("private func applyAgentAccount(", "/// One target picker")
        let mode = try section("private func applyWorkModeToPane(", "private func setPrivacyMode(")
        for body in [apply, mode] {
            XCTAssertTrue(body.contains("ProfileDefaultAccountSwitch.commitExplicitAccount("), "both explicit write routes retire the old volatile pin at commit")
            XCTAssertFalse(body.contains("AgentAccountPrefs.set("), "the caller must not bypass pin retirement")
        }
    }
}
