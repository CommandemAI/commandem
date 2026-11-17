import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class GeminiIntegrationTests: XCTestCase {
    func testProvisionalSessionIsSavedOnlyAfterSuccessfulTurn() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"] else {
            throw XCTSkip("Set COMMANDEM_TEST_CHAT_CLI to the built CLI")
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let project = "gemini-provisional-" + UUID().uuidString
        let registry = root.appendingPathComponent("state/projects")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        defer {
            ChatLiveSessionPrefs.clear(for: project, agent: "gemini")
            try? FileManager.default.removeItem(at: root)
        }
        let pathJSON = String(data: try JSONSerialization.data(
            withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(
            to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
        let vendor = root.appendingPathComponent("gemini-fixture")
        let shim = root.appendingPathComponent("commandem-fixture")
        let q: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        func writeVendor(result: String) throws {
            try """
            #!/bin/sh
            printf '%s\\n' '{"type":"init","session_id":"provisional-gemini"}'
            printf '%s\\n' '\(result)'
            """.write(to: vendor, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: vendor.path)
        }
        try writeVendor(result: #"{"type":"result","status":"error","error":{"message":"unsupported client"}}"#)
        try """
        #!/bin/sh
        export HOME=\(q(root.path))
        export GEMINI_CLI_HOME=\(q(root.path))
        export COMMANDEM_HOME=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_SUPPORT_DIR=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_GEMINI_BIN=\(q(vendor.path))
        exec \(q(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)

        let chat = CommandemChat()
        defer { chat.stop() }
        chat.start(commandemPath: shim.path, project: project, mode: "plan",
                   resume: nil, model: "", agent: "gemini")
        try await wait { chat.connected && !chat.loading }
        chat.send("rejected turn")
        try await wait { !chat.busy && chat.lastError != nil }
        XCTAssertEqual(chat.sessionID, "provisional-gemini")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: project, agent: "gemini"))

        try writeVendor(result: #"{"type":"result","status":"success","stats":{"input_tokens":2,"output_tokens":1}}"#)
        chat.send("successful turn")
        try await wait { !chat.busy && chat.outputTokens == 1 }
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "gemini"), "provisional-gemini")
    }

    func testSwitchToGeminiUsesOwnSavedSessionDespiteAnotherProviderPin() {
        let project = "gemini-switch-" + UUID().uuidString
        defer { ChatLiveSessionPrefs.clear(for: project, agent: "gemini") }
        let foreignPicks: [SessionPick] = [.resume("claude-history"), .providerResume("codex", "codex-history")]
        for pick in foreignPicks {
            XCTAssertNil(CommandemChat.resumeID(agent: "gemini", pick: pick, project: project))
        }
        ChatLiveSessionPrefs.set("gemini-owned", for: project, agent: "gemini")
        for pick in foreignPicks {
            let resume = CommandemChat.resumeID(agent: "gemini", pick: pick, project: project)
            XCTAssertEqual(resume, "gemini-owned")
            let args = CommandemChat.launchArguments(project: project, mode: "plan", resume: resume,
                                                     fork: false, model: "", effort: "", agent: "gemini")
            XCTAssertTrue(args.contains("gemini-owned"))
            XCTAssertTrue(args.contains("--resume"))
        }
        XCTAssertNil(CommandemChat.resumeID(agent: "gemini", pick: .fresh, project: project))
        XCTAssertEqual(CommandemChat.resumeID(agent: "gemini", pick: .providerResume("gemini", "explicit"), project: project), "explicit")
    }

    func testProviderHistoryModelSwitchAndExactResume() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"] else {
            throw XCTSkip("Set COMMANDEM_TEST_CHAT_CLI to the built CLI")
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let project = "gemini-fixture-" + UUID().uuidString
        let registry = root.appendingPathComponent("state/projects")
        let history = root.appendingPathComponent(".gemini/tmp/fixture")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: history.appendingPathComponent("chats"), withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let pathJSON = String(data: try JSONSerialization.data(withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
        try root.path.write(to: history.appendingPathComponent(".project_root"), atomically: true, encoding: .utf8)
        try """
        {"sessionId":"owned-gemini"}
        {"id":"u","type":"user","content":"saved Gemini prompt"}
        {"id":"a","type":"gemini","content":[{"text":"saved Gemini reply"}]}
        """.write(to: history.appendingPathComponent("chats/session-owned.jsonl"), atomically: true, encoding: .utf8)
        let log = root.appendingPathComponent("argv")
        let vendor = root.appendingPathComponent("gemini-fixture")
        let shim = root.appendingPathComponent("commandem-fixture")
        let q: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/bin/sh
        printf '%s\\n' "$@" >> \(q(log.path))
        printf '%s\\n' '{"type":"init","session_id":"owned-gemini"}'
        for arg in "$@"; do last="$arg"; done
        if [ "$last" = 'wait for interruption' ]; then
          printf '%s\\n' '{"type":"message","role":"assistant","delta":true,"content":"waiting"}'
          sleep 30 &
          wait
          exit 0
        fi
        printf '%s\\n' '{"type":"message","role":"assistant","delta":true,"content":"Gemini fixture reply"}'
        printf '%s\\n' '{"type":"result","status":"success","stats":{"input_tokens":11,"output_tokens":7}}'
        """.write(to: vendor, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        export HOME=\(q(root.path))
        export GEMINI_CLI_HOME=\(q(root.path))
        export COMMANDEM_HOME=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_SUPPORT_DIR=\(q(root.appendingPathComponent("state").path))
        export COMMANDEM_GEMINI_BIN=\(q(vendor.path))
        unset GEMINI_API_KEY GOOGLE_AI_STUDIO_API_KEY
        exec \(q(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        for executable in [shim, vendor] { try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path) }
        let listed = await CommandemSessions.list(commandemPath: shim.path, project: project, agent: "gemini")
        let rows = try XCTUnwrap(listed)
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?.provider, "gemini")
        XCTAssertEqual(rows.first?.resumePick, .providerResume("gemini", "owned-gemini"))
        ChatPickPrefs.setPick(.providerResume("gemini", "owned-gemini"), for: project)
        XCTAssertEqual(ChatPickPrefs.pick(for: project), .providerResume("gemini", "owned-gemini"))
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: ChatPickPrefs.pick(for: project), project: project))
        let chat = CommandemChat()
        defer { chat.stop() }
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: "owned-gemini", model: "first-gemini-model", agent: "gemini")
        try await wait { chat.connected && !chat.loading }
        XCTAssertEqual(chat.messages.filter { $0.historical }.map { $0.text }, ["saved Gemini prompt", "saved Gemini reply"])
        chat.send("first Gemini prompt")
        try await wait { !chat.busy && chat.outputTokens == 7 }
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "gemini"), "owned-gemini")
        XCTAssertTrue(chat.messages.contains { $0.text == "Gemini fixture reply" })
        chat.stop()
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: CommandemChat.resumeID(agent: "gemini", pick: .auto, project: project), model: "second-gemini-model", agent: "gemini")
        try await wait { chat.connected && !chat.loading }
        chat.send("second Gemini prompt")
        try await wait { !chat.busy && chat.outputTokens == 7 }
        chat.send("wait for interruption")
        try await wait { chat.busy }
        try await Task.sleep(nanoseconds: 200_000_000)
        chat.interrupt()
        try await wait { !chat.busy }
        XCTAssertEqual(chat.sessionID, "owned-gemini")
        chat.send("after interruption")
        try await wait { !chat.busy && chat.outputTokens == 7 }
        let args = try String(contentsOf: log, encoding: .utf8)
        XCTAssertTrue(args.contains("--resume\nowned-gemini"))
        XCTAssertFalse(args.contains("latest"))
        XCTAssertTrue(args.contains("-m\nsecond-gemini-model"))
        XCTAssertEqual(args.components(separatedBy: "first Gemini prompt").count - 1, 1)
        XCTAssertEqual(args.components(separatedBy: "second Gemini prompt").count - 1, 1)
    }

    private func wait(_ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(10)
        while !condition() && Date() < deadline { try await Task.sleep(nanoseconds: 20_000_000) }
        XCTAssertTrue(condition(), "Gemini transport timed out")
        if !condition() { throw NSError(domain: "GeminiIntegrationTests", code: 1) }
    }
}
