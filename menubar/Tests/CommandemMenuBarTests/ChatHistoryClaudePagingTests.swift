import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryClaudePagingTests: XCTestCase {
    private func scope(_ provider: String) -> HistoryPageStore.Scope {
        .init(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project", workbench: false,
            provider: provider, account: "default", session: "owned-session", chatGeneration: 1, presentationGeneration: 1)
    }
    func testClaudeCapabilityAndEndpointIdentityAreExplicit() {
        XCTAssertEqual(ChatHistoryClientCapability.applying(to: [:], agent: "claude", usesEphemeralRetention: false)[ChatHistoryClientCapability.environmentKey], "pages-v1")
        XCTAssertNil(ChatHistoryClientCapability.applying(to: [ChatHistoryClientCapability.environmentKey: "pages-v1"], agent: "claude", usesEphemeralRetention: true)[ChatHistoryClientCapability.environmentKey])
        let request = HistoryPageStore.Request(id: UUID(), scope: scope("claude"), storeGeneration: 1, before: "owned-before")
        let input = HistoryPageFetch.Input(executable: "/owned/never-run", request: request, representation: "claude_jsonl", limit: 40)
        XCTAssertTrue(input.valid)
        XCTAssertEqual(input.arguments, ["sessions", "--view", "--page", "--json", "--agent", "claude", "--account", "default", "--session", "owned-session", "--limit", "40", "--before", "owned-before", "--", "owned-project"])
        XCTAssertFalse(HistoryPageFetch.Input(executable: "/owned/never-run", request: request, representation: "response_item", limit: 40).valid)
    }
    func testClaudeLocalReplayDoesNotPretendProviderAcceptedASession() throws {
        let suite = "commandem.claude-display." + UUID().uuidString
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
        let project = "claude-display-" + UUID().uuidString
        let chat = CommandemChat(); defer { chat.stop() }
        chat.registryProject = project; chat.registryPreferenceKey = project; chat.registryAgent = "claude"
        chat.setLastStartArgsForTesting(commandemPath: "/owned/never-run", project: project, agent: "claude")
        chat.testPrepareForStart(resume: "owned-session", fork: false, project: project)
        func send(_ event: [String: Any]) throws { chat.handle(try JSONSerialization.data(withJSONObject: event)) }
        try send(["event": "hello", "provider": "claude", "project": project, "account": "default", "resumed": "owned-session"])
        try send(["event": "message", "role": "assistant", "text": "Owned restored Claude answer", "historical": true, "source_id": "owned-source", "record_revision": "owned-revision"])
        try send(["event": "history_page", "history_page": metadata(provider: "claude", representation: "claude_jsonl")])
        try send(["event": "ready"])
        XCTAssertNotNil(chat.savedHistory, "CLAUDE_SOURCE_HISTORY_NOT_ADMITTED")
        XCTAssertEqual(chat.savedHistory?.scope.session, "owned-session")
        XCTAssertNil(chat.sessionID, "Local saved display is not a provider session event")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: project, agent: "claude", preferenceKey: project))
        XCTAssertNil(chat.checkScopeID)
        XCTAssertNil(chat.processIdentifierForTesting)
    }
    private func metadata(provider: String, representation: String) -> [String: Any] {
        ["schema_version": 1, "provider": provider, "account": "default", "session": "owned-session",
         "representation": representation, "source_current": true, "rows": [], "has_more": true,
         "next_cursor": "owned-next", "body_preview_limited": false,
         "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
            "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 1]]
    }
    func testPageDecoderPinsBothProviderAndRepresentation() throws {
        let expected = HistoryPageWire.Expected(account: "default", session: "owned-session", representation: "claude_jsonl", before: "owned-before", provider: "claude")
        func payload(_ provider: String, _ representation: String) throws -> Data {
            try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": metadata(provider: provider, representation: representation)])
        }
        XCTAssertNoThrow(try HistoryPageWire.decode(payload("claude", "claude_jsonl"), exitCode: 0, expected: expected))
        XCTAssertThrowsError(try HistoryPageWire.decode(payload("codex", "claude_jsonl"), exitCode: 0, expected: expected))
        XCTAssertThrowsError(try HistoryPageWire.decode(payload("claude", "response_item"), exitCode: 0, expected: expected))
    }
}
