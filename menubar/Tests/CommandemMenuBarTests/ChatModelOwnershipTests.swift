import XCTest
@testable import CommandemMenuBar

final class ChatModelOwnershipTests: XCTestCase {
    func testClaudeAcceptsItsOwnAliasesAndCustomIDs() {
        for id in ["default", "opus", "sonnet", "haiku", "fable", "claude-fable-5", "opus[1m]",
                   "claude-enterprise-custom", "my-private-deployment"] {
            XCTAssertTrue(ChatModelOwnership.accepts(id, agent: "claude"), id)
        }
    }

    func testClaudeRejectsOtherVendors() {
        for id in ["gemini-4-neon-low", "Gemini-3.8-flash", "gpt-6.1-sol", "o3-mini", "grok-4", "codex-max"] {
            XCTAssertFalse(ChatModelOwnership.accepts(id, agent: "claude"), id)
            XCTAssertEqual(ChatModelOwnership.sanitized(id, agent: "claude"), "default")
        }
    }

    func testOtherAgentsRejectForeignFamiliesToo() {
        XCTAssertFalse(ChatModelOwnership.accepts("opus", agent: "codex"))
        XCTAssertFalse(ChatModelOwnership.accepts("gemini-3.8-flash", agent: "codex"))
        XCTAssertTrue(ChatModelOwnership.accepts("gpt-6.1-sol", agent: "codex"))
        XCTAssertFalse(ChatModelOwnership.accepts("claude-opus", agent: "gemini"))
        XCTAssertTrue(ChatModelOwnership.accepts("gemini-3.8-flash", agent: "gemini"))
    }

    func testMultiVendorAndOwnerDefinedAgentsAreNotRestricted() {
        XCTAssertTrue(ChatModelOwnership.accepts("gemini-4-neon-low", agent: "antigravity"))
        XCTAssertTrue(ChatModelOwnership.accepts("claude-sonnet", agent: "antigravity"))
        XCTAssertTrue(ChatModelOwnership.accepts("granite3.3:8b", agent: "local"))
        XCTAssertTrue(ChatModelOwnership.accepts("claude-sonnet", agent: "api:openrouter"))
    }

    func testNoticeIsOneLineWithoutEmDash() {
        let text = ChatModelOwnership.notice(rejected: "gemini-4-neon-low", agent: "claude")
        XCTAssertFalse(text.contains("\n"))
        XCTAssertFalse(text.contains("\u{2014}"))
    }
}

@MainActor
final class ChatModelOwnershipTraceTests: XCTestCase {
    func testARejectionProducesExactlyOneContentFreeTraceLine() {
        let previousSink = ChatModelOwnership.traceSink
        var lines: [String] = []
        ChatModelOwnership.traceSink = { lines.append($0) }
        ChatModelOwnership.resetTraceForTesting()
        defer { ChatModelOwnership.traceSink = previousSink; ChatModelOwnership.resetTraceForTesting() }

        XCTAssertFalse(ChatModelOwnership.check("gemini-4-neon-low", agent: "claude", site: "state-set", key: "tab-4"))
        XCTAssertEqual(lines.count, 1)
        let line = lines.first ?? ""
        XCTAssertTrue(line.contains("site=state-set"))
        XCTAssertTrue(line.contains("agent=claude"))
        XCTAssertTrue(line.contains("family=google"))
        XCTAssertTrue(line.contains("tab-4"))
        XCTAssertTrue(line.contains("ChatModelOwnershipTests.swift"), "names the caller")
        XCTAssertFalse(line.contains("neon"), "the model id itself is never written")

        // The same refusal again (a render re-reading a stored value) adds nothing.
        XCTAssertFalse(ChatModelOwnership.check("gemini-4-neon-low", agent: "claude", site: "state-set", key: "tab-4"))
        XCTAssertEqual(lines.count, 1)
        // An accepted model traces nothing.
        XCTAssertTrue(ChatModelOwnership.check("opus", agent: "claude", site: "state-set", key: "tab-4"))
        XCTAssertEqual(lines.count, 1)
    }
}
