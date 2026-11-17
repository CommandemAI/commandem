import Foundation
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Desktop -> real commandem CLI -> local TurnAgent. The model subprocess is
/// deterministic, while session storage, provider ownership, history replay,
/// NDJSON transport, and the desktop state machine are all production code.
@MainActor
final class LocalIntegrationTests: XCTestCase {
    func testLocalHistoryAndDesktopRoundTrip() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"],
              FileManager.default.isExecutableFile(atPath: cli) else {
            throw XCTSkip("Build commandem and set COMMANDEM_TEST_CHAT_CLI to test the desktop/Go boundary")
        }

        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("local-integration-" + UUID().uuidString)
        let state = root.appendingPathComponent("state")
        let registry = state.appendingPathComponent("projects")
        let project = "local-integration-" + UUID().uuidString
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        // ISOLATION: ChatAutoContinuePrefs has no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-local-integration-test-\(UUID().uuidString)"
        let isolatedDefaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = isolatedDefaults
        ChatAutoContinuePrefs.setArmed(false, for: project)
        defer {
            try? FileManager.default.removeItem(at: root)
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: suiteName)
        }

        let pathJSON = String(data: try JSONSerialization.data(
            withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]),
            encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(
            to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)

        // Mirror localchat.encodeDir's filepath.EvalSymlinks. Foundation's
        // resolvingSymlinksInPath intentionally leaves /var untouched on this
        // host, while Go resolves it to /private/var, so use POSIX realpath.
        let canonical = root.path.withCString { raw -> String in
            guard let resolved = realpath(raw, nil) else { return root.path }
            defer { free(resolved) }
            return String(cString: resolved)
        }
        let encoded = canonical.replacingOccurrences(of: "/", with: "-")
        let historyDir = state.appendingPathComponent("localchat/" + encoded)
        try FileManager.default.createDirectory(at: historyDir, withIntermediateDirectories: true)
        let history = [
            #"{"role":"user","text":"saved local prompt","ts":"2026-09-14T12:00:00Z"}"#,
            #"{"role":"thinking","text":"saved local reasoning","ts":"2026-09-14T12:00:01Z"}"#,
            #"{"role":"assistant","text":"saved local reply","ts":"2026-09-14T12:00:02Z"}"#,
        ].joined(separator: "\n") + "\n"
        try history.write(to: historyDir.appendingPathComponent("owned-local.jsonl"),
                          atomically: true, encoding: .utf8)

        let argvLog = root.appendingPathComponent("local-turn-argv.txt")
        let turnFixture = root.appendingPathComponent("fixture-local-turn")
        let shim = root.appendingPathComponent("fixture-commandem")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/bin/sh
        printf '%s\\n' "$@" >> \(quote(argvLog.path))
        sid='fixture-local-new'
        previous=''
        for arg in "$@"; do
          if [ "$previous" = '--resume' ]; then sid="$arg"; fi
          previous="$arg"
        done
        printf '%s\\n' "{\"event\":\"session\",\"session_id\":\"$sid\"}"
        printf '%s\\n' '{"event":"thinking","text":"fixture local reasoning"}'
        printf '%s\\n' '{"event":"delta","text":"fixture "}'
        printf '%s\\n' '{"event":"message","role":"assistant","text":"fixture local reply"}'
        printf '%s\\n' '{"event":"result","usage_reported":true,"prompt_tokens":13,"output_tokens":5}'
        """.write(to: turnFixture, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        export COMMANDEM_HOME=\(quote(state.path))
        export COMMANDEM_SUPPORT_DIR=\(quote(state.path))
        export COMMANDEM_SELF_BIN=\(quote(turnFixture.path))
        exec \(quote(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        for executable in [turnFixture, shim] {
            try FileManager.default.setAttributes([.posixPermissions: 0o700],
                                                  ofItemAtPath: executable.path)
        }

        let fetched = await CommandemSessions.list(
            commandemPath: shim.path, project: project, agent: "local")
        let listed = try XCTUnwrap(fetched)
        XCTAssertEqual(listed.map(\.id), ["owned-local"])
        XCTAssertEqual(listed.first?.provider, "local")
        XCTAssertEqual(listed.first?.displayTitle, "saved local prompt")
        XCTAssertEqual(listed.first?.resumePick, .providerResume("local", "owned-local"))
        let preview = await CommandemSessions.turns(commandemPath: shim.path, project: project,
                                                     session: "owned-local", n: 20, agent: "local")
        XCTAssertEqual(preview.map(\.role), ["user", "thinking", "assistant"])

        ChatPickPrefs.setPick(.providerResume("local", "owned-local"), for: project)
        let resume = CommandemChat.resumeID(agent: "local", pick: ChatPickPrefs.pick(for: project),
                                            project: project)
        XCTAssertEqual(resume, "owned-local")
        let chat = CommandemChat()
        defer { chat.stop() }
        chat.start(commandemPath: shim.path, project: project, mode: "plan", resume: resume,
                   model: "fixture-model", agent: "local")
        try await waitFor("local history replay", chat: chat) { chat.connected && !chat.loading }
        XCTAssertEqual(chat.messages.filter { $0.historical }.map(\.text),
                       ["saved local prompt", "saved local reasoning", "saved local reply"])

        chat.send("continue local thread")
        try await waitFor("local turn result", chat: chat) { !chat.busy && chat.outputTokens == 5 }
        XCTAssertEqual(chat.sessionID, "owned-local")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "local"), "owned-local")
        XCTAssertTrue(chat.messages.contains { $0.role == "thinking" && $0.text == "fixture local reasoning" })
        XCTAssertTrue(chat.messages.contains { $0.text == "fixture local reply" })
        XCTAssertNil(chat.lastError)

        let args = try String(contentsOf: argvLog, encoding: .utf8).components(separatedBy: "\n")
        XCTAssertEqual(args.filter { $0 == "owned-local" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "fixture-model" }.count, 1)
        XCTAssertEqual(args.filter { $0 == "continue local thread" }.count, 1)
    }

    private func waitFor(_ description: String, chat: CommandemChat,
                         condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(8)
        while !condition() && Date() < deadline {
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        guard condition() else {
            XCTFail("Timed out waiting for \(description). Chat error: \(chat.lastError ?? "none")")
            throw NSError(domain: "LocalIntegrationTests", code: 1)
        }
    }
}
