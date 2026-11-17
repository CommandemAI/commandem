import Foundation
import XCTest
@testable import CommandemMenuBar

/// Run with COMMANDEM_TEST_CHAT_CLI pointing to a freshly built Go CLI.
/// The real desktop transport and real Go proxy talk through pipes; only the
/// vendor executable is a fixture. No account, network, or real registry is used.
@MainActor
final class CodexModelSwitchIntegrationTests: XCTestCase {
    func testQueuedMessageDeliveredOnceAfterCodexModelRestart() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"],
              FileManager.default.isExecutableFile(atPath: cli) else {
            throw XCTSkip("Build commandem and set COMMANDEM_TEST_CHAT_CLI to test the desktop/Go boundary")
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("codex-switch-" + UUID().uuidString)
        let registry = root.appendingPathComponent("state/projects")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        let project = "codex-switch-" + UUID().uuidString
        // ISOLATION: ChatAutoContinuePrefs has no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-codex-model-switch-test-\(UUID().uuidString)"
        let isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolatedDefaults
        ChatAutoContinuePrefs.setArmed(false, for: project)
        var chat = CommandemChat()
        defer {
            chat.stop()
            try? FileManager.default.removeItem(at: root)
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
        }
        let pathJSON = String(data: try JSONSerialization.data(withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(
            to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
        let argvLog = root.appendingPathComponent("argv.txt")
        let vendor = root.appendingPathComponent("fixture-codex")
        let shim = root.appendingPathComponent("fixture-commandem")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let nativeEvents = """
        {"type":"thread.started","thread_id":"fixture-thread"}
        {"type":"item.completed","item":{"type":"agent_message","text":"fixture reply"}}
        {"type":"turn.completed","usage":{"input_tokens":11,"output_tokens":7}}
        """
        try """
        #!/bin/sh
        printf '%s\\n' "$@" >> \(quote(argvLog.path))
        for arg in "$@"; do last="$arg"; done
        if [ "$last" = 'wait for interruption' ]; then
            sleep 30 &
            printf '%s\\n' '{"type":"thread.started","thread_id":"fixture-thread"}'
            printf '%s\\n' '{"type":"item.completed","item":{"type":"agent_message","text":"waiting for interruption"}}'
            wait
            exit 0
        fi
        printf '%s\\n' \(quote(nativeEvents))
        """.write(to: vendor, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        export HOME=\(quote(root.path))
        export COMMANDEM_HOME=\(quote(root.appendingPathComponent("state").path))
        export COMMANDEM_SUPPORT_DIR=\(quote(root.appendingPathComponent("state").path))
        export CODEX_HOME=\(quote(root.appendingPathComponent("codex").path))
        export CLAUDE_CONFIG_DIR=\(quote(root.appendingPathComponent(".claude").path))
        export COMMANDEM_CODEX_BIN=\(quote(vendor.path))
        exec \(quote(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        for executable in [vendor, shim] {
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        }

        chat.controlKey = CommandemChat.controlKey(project: project, resume: nil, mode: "plan",
                                                  agent: "codex", autonomy: "guarded")
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: nil,
                   model: "first-model", agent: "codex")
        try await waitFor("initial proxy ready", chat: chat) { chat.connected && !chat.loading }
        chat.send("first prompt")
        try await waitFor("first turn result", chat: chat) { !chat.busy && chat.outputTokens == 7 }
        XCTAssertEqual(chat.sessionID, "fixture-thread")
        XCTAssertEqual(chat.controlKey, CommandemChat.controlKey(project: project,
            resume: CommandemChat.resumeID(agent: "codex", pick: .auto, project: project),
            mode: "plan", agent: "codex", autonomy: "guarded"),
            "Saving a thread must not cause the pane to tear down its own live conversation")

        // Discard the desktop owner and its display cache. Only persisted
        // provider preferences and the vendor rollout survive this relaunch.
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex"), "fixture-thread")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: project, agent: "claude"))
        let historyDir = root.appendingPathComponent("codex/sessions/2026/09/12")
        try FileManager.default.createDirectory(at: historyDir, withIntermediateDirectories: true)
        let records: [[String: Any]] = [
            ["type": "session_meta", "payload": ["id": "fixture-thread", "cwd": root.path]],
            ["type": "response_item", "payload": ["type": "message", "role": "user", "content": [["type": "input_text", "text": "first prompt"]]]],
            ["type": "response_item", "payload": ["type": "message", "role": "assistant", "content": [["type": "output_text", "text": "fixture reply"]]]]
        ]
        let history = try records.map { String(data: try JSONSerialization.data(withJSONObject: $0), encoding: .utf8)! }.joined(separator: "\n") + "\n"
        try history.write(to: historyDir.appendingPathComponent("rollout-date-fixture-thread.jsonl"), atomically: true, encoding: .utf8)
        chat.stop()
        ChatTranscriptCache.clearForTesting()
        chat = CommandemChat()
        let restored = CommandemChat.resumeID(agent: "codex", pick: .auto, project: project)
        XCTAssertEqual(restored, "fixture-thread")
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: restored,
                   model: "first-model", agent: "codex")
        try await waitFor("relaunch transcript ready", chat: chat) { chat.connected && !chat.loading }
        XCTAssertEqual(chat.sessionID, "fixture-thread")
        XCTAssertEqual(chat.messages.filter { $0.historical }.map { $0.text }, ["first prompt", "fixture reply"])
        // A Claude preference must never inherit this Codex thread, and New
        // must override both the live ID and the saved provider record.
        ChatLiveSessionPrefs.set("claude-thread", for: project)
        XCTAssertEqual(chat.restartResume(agent: "claude", pick: .auto, project: project), "claude-thread")
        ChatPickPrefs.setPick(.fresh, for: project, agent: "codex")
        XCTAssertNil(chat.restartResume(agent: "codex", pick: .fresh, project: project))
        ChatPickPrefs.setPick(.auto, for: project, agent: "codex")

        // The same state/transport sequence used by submit and
        // restartOnCurrentSettings: retain the message through stop/start,
        // then let the proxy's ready event deliver it.
        let session = chat.sessionID
        chat.pendingModelSwitch = true
        chat.pendingResend = "queued after model switch"
        chat.stop()
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: session,
                   model: "next-model", agent: "codex")
        try await waitFor("queued model-switch result", chat: chat) { settled(chat) && argv(argvLog).contains("queued after model switch") }
        XCTAssertNil(chat.pendingResend)
        XCTAssertFalse(chat.pendingModelSwitch)
        XCTAssertEqual(chat.sessionID, session)
        XCTAssertNil(chat.lastError)
        let args = try String(contentsOf: argvLog, encoding: .utf8).components(separatedBy: "\n")
        XCTAssertEqual(args.filter { $0 == "first prompt" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "queued after model switch" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "first-model" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "next-model" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "resume" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "fixture-thread" }.count, 1)

        // Two sends while the first is still awaiting its tier-routing
        // decision: the second used to be silently DISCARDED by routeTierTurn's
        // `guard !tierRoutingPending else { return }` (2026-09-26).
        chat.send("back-to-back one")
        chat.send("back-to-back two")
        try await waitFor("both back-to-back sends delivered", chat: chat) {
            settled(chat) && argv(argvLog).contains("back-to-back two")
        }
        let b2b = argv(argvLog).filter { $0.hasPrefix("back-to-back") }
        XCTAssertEqual(b2b, ["back-to-back one", "back-to-back two"], "delivered once each, in order")

        XCTAssertTrue(chat.supportsAction("interrupt", agent: "codex"))
        XCTAssertFalse(ComposerChatState(chat).supports("images", agent: "codex"))
        chat.send("wait for interruption")
        try await waitFor("active interruptible turn", chat: chat) {
            chat.messages.contains { $0.text == "waiting for interruption" }
        }
        chat.interrupt()
        try await waitFor("Stop terminal event", chat: chat) { !chat.busy }
        XCTAssertTrue(chat.lastError?.contains("interrupted") == true)
        XCTAssertTrue(chat.isRunning)
        XCTAssertEqual(chat.sessionID, "fixture-thread")
        chat.send("continue after Stop")
        try await waitFor("next turn after Stop", chat: chat) { settled(chat) && argv(argvLog).contains("continue after Stop") }
        let finalArgs = try String(contentsOf: argvLog, encoding: .utf8).components(separatedBy: "\n")
        XCTAssertEqual(finalArgs.filter { $0 == "continue after Stop" }.count, 1)
        XCTAssertEqual(finalArgs.filter { $0 == "fixture-thread" }.count, 5)

        // Populate both providers for one project. The same transport cache
        // must not leak the first provider's result into the second menu.
        let encodedProject = root.path.replacingOccurrences(of: "[^A-Za-z0-9]", with: "-", options: .regularExpression)
        let claudeDir = root.appendingPathComponent(".claude/projects/" + encodedProject)
        try FileManager.default.createDirectory(at: claudeDir, withIntermediateDirectories: true)
        let claudeRecord: [String: Any] = ["type": "user", "timestamp": "2026-09-12T20:00:00Z",
            "sessionId": "claude-only", "message": ["role": "user", "content": "Claude-only conversation"]]
        try JSONSerialization.data(withJSONObject: claudeRecord).write(to: claudeDir.appendingPathComponent("claude-only.jsonl"))
        let fetchedClaude = await CommandemSessions.list(commandemPath: shim.path, project: project, agent: "claude")
        let claudeList = try XCTUnwrap(fetchedClaude)
        XCTAssertEqual(claudeList.map(\.id), ["claude-only"])
        let fetchedCodex = await CommandemSessions.list(commandemPath: shim.path, project: project, agent: "codex")
        let codexList = try XCTUnwrap(fetchedCodex)
        XCTAssertEqual(codexList.map(\.id), ["fixture-thread"])
        XCTAssertEqual(codexList.first?.provider, "codex")
        let claudeAgain = await CommandemSessions.list(commandemPath: shim.path, project: project, agent: "claude")
        XCTAssertEqual(claudeAgain?.map(\.id), ["claude-only"])
        let preview = await CommandemSessions.turns(commandemPath: shim.path, project: project,
            session: "fixture-thread", n: 20, agent: "codex")
        XCTAssertEqual(preview.map(\.text), ["first prompt", "fixture reply"])
        let selected = try XCTUnwrap(codexList.first).resumePick
        ChatPickPrefs.setPick(selected, for: project)
        ChatLiveSessionPrefs.set("different-auto-thread", for: project, agent: "codex")
        let explicit = CommandemChat.resumeID(agent: "codex", pick: ChatPickPrefs.pick(for: project), project: project)
        XCTAssertEqual(explicit, "fixture-thread")
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: selected, project: project), "claude-thread")
        chat.stop()
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: explicit,
                   model: "next-model", agent: "codex")
        try await waitFor("explicit history selection", chat: chat) { chat.connected && !chat.loading }
        chat.send("continue selected history")
        try await waitFor("selected history reply", chat: chat) { settled(chat) && argv(argvLog).contains("continue selected history") }
        let selectedArgs = try String(contentsOf: argvLog, encoding: .utf8).components(separatedBy: "\n")
        XCTAssertEqual(selectedArgs.filter { $0 == "continue selected history" }.count, 1)
        XCTAssertEqual(selectedArgs.filter { $0 == "fixture-thread" }.count, 6)
        XCTAssertFalse(selectedArgs.contains("different-auto-thread"))
        XCTAssertFalse(selectedArgs.contains("claude-only"))
    }

    /// A send is async while tier routing awaits `roles --json`, and neither
    /// sets busy nor appends a bubble until it resolves, so `!busy` alone is
    /// VACUOUS right after send(): the old waits returned before delivery
    /// (the 2026-09-26 baseline failure). Wait for routing to settle AND the
    /// vendor argv to show the message.
    private func settled(_ chat: CommandemChat) -> Bool { !chat.busy && !chat.tierRoutingPending }

    private func argv(_ log: URL) -> [String] {
        ((try? String(contentsOf: log, encoding: .utf8)) ?? "").components(separatedBy: "\n")
    }

    private func waitFor(_ description: String, chat: CommandemChat,
                         condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(8)
        while !condition() && Date() < deadline {
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        guard condition() else {
            XCTFail("Timed out waiting for \(description). Chat error: \(chat.lastError ?? "none")")
            throw NSError(domain: "CodexModelSwitchIntegrationTests", code: 1)
        }
    }
}
