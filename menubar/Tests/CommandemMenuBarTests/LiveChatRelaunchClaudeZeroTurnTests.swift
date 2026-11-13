import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Explicit owner-authorized real CLI check; never part of hermetic CI.
@MainActor
final class LiveChatRelaunchClaudeZeroTurnTests: XCTestCase {
    func testOwnedClaudeResumeReadyWithoutSendingATurn() async throws {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_CLAUDE_ZERO_TURN_PACKET"] else {
            throw XCTSkip("Requires an explicitly authorized inactive test session")
        }
        let packet = URL(fileURLWithPath: raw)
        let setup = try XCTUnwrap(try JSONSerialization.jsonObject(with: Data(contentsOf: packet.appendingPathComponent("PRECHECK.json"))) as? [String: Any])
        let wrapper = try XCTUnwrap(setup["wrapper"] as? String)
        let original = URL(fileURLWithPath: try XCTUnwrap(setup["original"] as? String))
        let session = original.deletingPathExtension().lastPathComponent
        let suite = "owned-claude-zero-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        let chat = CommandemChat()
        chat.registryProject = "commandem-dragtest-proj"
        chat.registryPreferenceKey = "commandem-dragtest-proj"
        chat.registryAgent = "claude"
        var hello: [String: Any]?
        var ready = false, sessions = 0, liveUserMessages = 0, errorSeen = false
        chat.handshakeForTesting = { data in
            guard let value = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
                  let event = value["event"] as? String else { return }
            if event == "hello" { hello = value }
            if event == "ready" { ready = true }
            if event == "session" { sessions += 1 }
            if event == "error" { errorSeen = true }
            if event == "message", value["role"] as? String == "user", value["historical"] as? Bool != true { liveUserMessages += 1 }
        }
        chat.start(commandemPath: wrapper, project: "commandem-dragtest-proj", mode: "default",
            resume: session, agent: "claude", noSeed: true,
            allowResumeContinuation: false, requireExactResume: true)
        let pid = chat.processIdentifierForTesting
        let end = ProcessInfo.processInfo.systemUptime + 45
        while ProcessInfo.processInfo.systemUptime < end {
            if ready || chat.lastError != nil || chat.interruptedNotice || !chat.isRunning { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        let confirmed = chat.exactResumedSessionReady(session)
        let exactHello = hello?["provider"] as? String == "claude" && hello?["resumed"] as? String == session
        if ready && exactHello { XCTAssertTrue(confirmed, "real exact hello/ready must not require a pre-input init event") }
        XCTAssertFalse(chat.busy)
        XCTAssertEqual(liveUserMessages, 0, "no turn is permitted")
        let result: [String: Any] = ["hello": hello ?? [:], "ready": ready,
            "confirmed_readiness": confirmed, "session_events_before_input": sessions,
            "session_id_present": chat.sessionID != nil, "turns_sent_by_test": 0,
            "live_user_messages": liveUserMessages, "error_seen": errorSeen,
            "outcome": confirmed ? "confirmed" : "refused_or_unavailable", "cli_pid": pid.map(Int.init) ?? 0]
        chat.stop()
        for _ in 0..<100 {
            if let pid, Darwin.kill(pid, 0) == 0 { try await Task.sleep(for: .milliseconds(50)) }
            else { break }
        }
        if let pid { XCTAssertTrue(Darwin.kill(pid, 0) != 0 && errno == ESRCH, "owned CLI must close") }
        try JSONSerialization.data(withJSONObject: result, options: [.prettyPrinted, .sortedKeys])
            .write(to: packet.appendingPathComponent("RESULT.json"), options: .atomic)
    }
}
