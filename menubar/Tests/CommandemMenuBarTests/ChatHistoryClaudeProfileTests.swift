import Foundation
import XCTest
@testable import CommandemMenuBar

/// A Claude tab on a named profile (not "default") must admit its saved history
/// under that profile's account, and a chat with no session to show must not
/// report a history FAILURE.
@MainActor
final class ChatHistoryClaudeProfileTests: XCTestCase {
    private func metadata(account: String, session: String) -> [String: Any] {
        ["schema_version": 1, "provider": "claude", "account": account, "session": session,
         "representation": "claude_jsonl", "source_current": true, "rows": [], "has_more": true,
         "next_cursor": "owned-next", "body_preview_limited": false,
         "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
            "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 1]]
    }
    private func withPrivateEnv(_ body: @MainActor (String) throws -> Void) throws {
        let suite = "commandem.claude-profile." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active, journal = InteractionEventJournal.pathOverride
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let env = ProcessInfo.processInfo.environment
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("journal")
        setenv("COMMANDEM_HOME", root.path, 1); setenv("COMMANDEM_SUPPORT_DIR", root.path, 1)
        defer {
            InteractionEventJournal.flushForTesting(); InteractionEventJournal.pathOverride = journal
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            for key in ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"] { if let value = env[key] { setenv(key, value, 1) } else { unsetenv(key) } }
            try? FileManager.default.removeItem(at: root)
        }
        try body("claude-profile-" + UUID().uuidString)
    }
    private func run(account: String, resume: String?, helloResumed: String?, helloAccount: String?,
                     rows: Bool) throws -> (CommandemChat, [String]) {
        var traces: [String] = []
        var chat: CommandemChat!
        try withPrivateEnv { project in
            chat = CommandemChat()
            chat.registryProject = project; chat.registryPreferenceKey = project; chat.registryAgent = "claude"
            chat.initialHistoryTraceForTesting = { traces.append($0) }
            chat.setLastStartArgsForTesting(commandemPath: "/owned/never-run", project: project, agent: "claude", account: account)
            chat.testPrepareForStart(resume: resume ?? "", fork: false, project: project)
            if let resume { chat.setRequestedResumeForTesting(resume) }
            @MainActor func send(_ event: [String: Any]) throws { chat.handle(try JSONSerialization.data(withJSONObject: event)) }
            var hello: [String: Any] = ["event": "hello", "provider": "claude", "project": project]
            if let helloAccount { hello["account"] = helloAccount }
            if let helloResumed { hello["resumed"] = helloResumed }
            try send(hello)
            if rows {
                let session = helloResumed ?? ""
                try send(["event": "message", "role": "assistant", "text": "Owned profile answer", "historical": true,
                          "source_id": "owned-source", "record_revision": "owned-revision"])
                try send(["event": "history_page", "history_page": metadata(account: account, session: session)])
            }
            try send(["event": "ready"])
        }
        return (chat, traces)
    }

    func testNamedProfileSessionAdmitsUnderItsOwnAccount() throws {
        let (chat, traces) = try run(account: "console", resume: "console-session", helloResumed: "console-session",
                                     helloAccount: "console", rows: true)
        defer { chat.stop() }
        XCTAssertNotNil(chat.savedHistory, "named profile history not admitted: \(traces)")
        XCTAssertEqual(chat.savedHistory?.scope.context.account, "console")
        XCTAssertFalse(traces.contains { $0.contains("FAILED") }, "\(traces)")
    }

    func testDefaultProfileSessionStillAdmits() throws {
        let (chat, traces) = try run(account: "default", resume: "default-session", helloResumed: "default-session",
                                     helloAccount: "default", rows: true)
        defer { chat.stop() }
        XCTAssertNotNil(chat.savedHistory, "\(traces)")
        XCTAssertFalse(traces.contains { $0.contains("FAILED") }, "\(traces)")
    }

    /// A brand-new Claude conversation has no saved session. That is not a
    /// history failure and must not be traced as one.
    func testFreshClaudeChatWithNoSessionIsNotAHistoryFailure() throws {
        let (chat, traces) = try run(account: "console", resume: nil, helloResumed: nil,
                                     helloAccount: "console", rows: false)
        defer { chat.stop() }
        XCTAssertNil(chat.savedHistory)
        XCTAssertFalse(traces.contains { $0.contains("FAILED reason=source_scope_unavailable") },
                       "fresh chat reported as a history failure: \(traces)")
        XCTAssertTrue(traces.contains { $0.contains("SKIPPED reason=no_session_to_show") }, "\(traces)")
    }

    /// A requested session whose hello names another account stays a failure,
    /// and the trace says why.
    func testRequestedSessionWithMismatchedHelloStillFailsAndExplains() throws {
        let (chat, traces) = try run(account: "console", resume: "console-session", helloResumed: "console-session",
                                     helloAccount: "default", rows: false)
        defer { chat.stop() }
        XCTAssertNil(chat.savedHistory)
        XCTAssertTrue(traces.contains { $0.contains("FAILED reason=source_scope_unavailable hello_matched=false session_requested=true account=\"console\"") }, "\(traces)")
        XCTAssertFalse(traces.contains { $0.contains("SKIPPED") }, "\(traces)")
    }
}
