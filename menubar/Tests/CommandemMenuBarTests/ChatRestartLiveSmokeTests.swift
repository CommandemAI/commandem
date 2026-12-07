import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Live smoke of the restart executor. The real desktop CommandemChat talks to the real Go proxy (the
/// COMMANDEM_TEST_CHAT_CLI build) through pipes; only `claude` is a fixture script that speaks stream-json,
/// reports a large context, and logs every process start, exit and stdin turn. No window, no account, no network,
/// no real provider. Run with COMMANDEM_TEST_CHAT_CLI pointing to a freshly built Go CLI; the evidence log is
/// copied to COMMANDEM_SMOKE_EVIDENCE when that is set.
@MainActor
final class ChatRestartLiveSmokeTests: XCTestCase {
    func testSecondCompactionRestartsWithTheBriefAsTheFirstTurn() async throws {
        guard let cli = ProcessInfo.processInfo.environment["COMMANDEM_TEST_CHAT_CLI"],
              FileManager.default.isExecutableFile(atPath: cli) else {
            throw XCTSkip("Build commandem and set COMMANDEM_TEST_CHAT_CLI to run the restart smoke")
        }
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("restart-smoke-" + UUID().uuidString)
        let state = root.appendingPathComponent("state")
        let registry = state.appendingPathComponent("projects")
        try FileManager.default.createDirectory(at: registry, withIntermediateDirectories: true)
        let project = "restart-smoke-" + UUID().uuidString
        let suiteName = "commandem-restart-smoke-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        ChatAutoContinuePrefs.setArmed(false, for: project)
        let chat = CommandemChat()
        defer {
            chat.stop()
            try? FileManager.default.removeItem(at: root)
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let pathJSON = String(data: try JSONSerialization.data(withJSONObject: root.path, options: [.fragmentsAllowed, .withoutEscapingSlashes]), encoding: .utf8)!
        try "name = \"\(project)\"\nworking_dir = \(pathJSON)\n".write(
            to: registry.appendingPathComponent("fixture.toml"), atomically: true, encoding: .utf8)
        // Low owner thresholds so the fixture's 20k-token turns decide: compact first, restart second.
        try "compact_boundary_tokens = 10000\ncompact_ceiling_tokens = 10000\n".write(
            to: state.appendingPathComponent("settings.toml"), atomically: true, encoding: .utf8)

        let log = root.appendingPathComponent("claude.log")
        let counter = root.appendingPathComponent("claude.count")
        let fakeClaude = root.appendingPathComponent("fake-claude")
        let shim = root.appendingPathComponent("fixture-commandem")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/bin/sh
        LOG=\(quote(log.path)); CNT=\(quote(counter.path))
        N=$(( $(cat "$CNT" 2>/dev/null || echo 0) + 1 )); echo $N > "$CNT"
        SID="fake-session-$N"
        echo "START n=$N pid=$$ args=$*" >> "$LOG"
        trap 'echo "EXIT n=$N pid=$$" >> "$LOG"' EXIT
        first=1
        while IFS= read -r line; do
          printf 'TURN n=%s %.400s\\n' "$N" "$line" >> "$LOG"
          if [ "$first" = 1 ]; then
            printf '%s\\n' '{"type":"system","subtype":"init","session_id":"'$SID'","model":"fake","cwd":"/","tools":[],"permissionMode":"default"}'
            first=0
          fi
          case "$line" in
            *'"/compact"'*)
              printf '%s\\n' '{"type":"system","subtype":"compact_boundary","session_id":"'$SID'","compact_metadata":{"pre_tokens":20000,"post_tokens":5000,"trigger":"manual"}}'
              ;;
          esac
          printf '%s\\n' '{"type":"assistant","session_id":"'$SID'","message":{"role":"assistant","content":[{"type":"text","text":"fixture reply"}]}}'
          printf '%s\\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"'$SID'","total_cost_usd":0.001,"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":20000,"cache_creation_input_tokens":0},"modelUsage":{"fake":{"contextWindow":1000000}}}'
        done
        """.write(to: fakeClaude, atomically: true, encoding: .utf8)
        try """
        #!/bin/sh
        export HOME=\(quote(root.path))
        export COMMANDEM_HOME=\(quote(state.path))
        export COMMANDEM_SUPPORT_DIR=\(quote(state.path))
        export CLAUDE_CONFIG_DIR=\(quote(root.appendingPathComponent(".claude").path))
        export COMMANDEM_CLAUDE_BIN=\(quote(fakeClaude.path))
        export COMMANDEM_NO_DOTENV=1
        exec \(quote(cli)) "$@"
        """.write(to: shim, atomically: true, encoding: .utf8)
        for executable in [fakeClaude, shim] {
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        }
        func logText() -> String { (try? String(contentsOf: log, encoding: .utf8)) ?? "" }

        chat.controlKey = CommandemChat.controlKey(project: project, resume: nil, mode: "default",
                                                  agent: "claude", autonomy: "guarded")
        chat.start(commandemPath: shim.path, project: project, mode: "default", resume: nil,
                   model: "fake", agent: "claude")
        try await waitFor("proxy ready", chat) { chat.connected && !chat.loading }
        chat.send("first prompt")
        try await waitFor("first turn done", chat) { self.settled(chat) && logText().contains("first prompt") }
        // First decision at this turn end is a plain compaction: the proxy sends a bare /compact, no restart.
        try await waitFor("automatic /compact", chat) { logText().contains("\"/compact\"") || logText().contains("/compact") }
        XCTAssertEqual(chat.sessionID, "fake-session-1")
        XCTAssertTrue(chat.restartedFromSessions.isEmpty, "the first compaction must not restart")
        try await waitFor("compact turn settled", chat) { self.settled(chat) }

        // The second decision since the last restart is a restart.
        chat.send("second prompt")
        try await waitFor("restart: a second proxy process starts", chat) { logText().contains("START n=2") }
        try await waitFor("brief reaches the new process as its first turn", chat) { logText().contains("TURN n=2") }

        let text = logText()
        let lines = text.components(separatedBy: "\n")
        let secondTurn = try XCTUnwrap(lines.first { $0.hasPrefix("TURN n=2") })
        XCTAssertTrue(secondTurn.contains("RESTART BRIEF"), "the first turn of the new session is the brief: \(secondTurn)")
        XCTAssertTrue(secondTurn.contains("restart_brief"), "the brief carries the automatic marker: \(secondTurn)")
        let start2 = try XCTUnwrap(lines.first { $0.hasPrefix("START n=2") })
        XCTAssertFalse(start2.contains("--resume"), "a fresh session, not a resume: \(start2)")
        // The old claude process is gone: its pid (from the START line) no longer exists. (A SIGTERMed sh never
        // runs its EXIT trap, so the fixture log cannot say this; the process table can.)
        let oldPID = try XCTUnwrap(lines.first { $0.hasPrefix("START n=1") }
            .flatMap { $0.components(separatedBy: " ").first { $0.hasPrefix("pid=") } }
            .flatMap { Int32($0.dropFirst(4)) })
        var gone = kill(oldPID, 0) != 0
        for _ in 0..<40 where !gone { try await Task.sleep(nanoseconds: 50_000_000); gone = kill(oldPID, 0) != 0 }
        XCTAssertTrue(gone, "the old proxy's claude process (pid \(oldPID)) stopped")
        XCTAssertEqual(lines.filter { $0.hasPrefix("START") }.count, 2, "exactly one restart")
        XCTAssertEqual(chat.restartedFromSessions, ["fake-session-1"], "the old session id is kept for history")
        XCTAssertTrue(chat.messages.contains { $0.role == "system" && $0.text.hasPrefix("Restarted this chat with a short brief") },
                      "the disclosure line is in the transcript")
        XCTAssertTrue(chat.messages.contains { $0.text.contains("first prompt") }, "the earlier transcript stays on screen")

        if let out = ProcessInfo.processInfo.environment["COMMANDEM_SMOKE_EVIDENCE"] {
            let transcript = chat.messages.map { "[\($0.role)] \($0.text)" }.joined(separator: "\n")
            let doc = "== fake claude log ==\n\(text)\n== transcript ==\n\(transcript)\n== restartedFromSessions ==\n\(chat.restartedFromSessions)\n== sessionID ==\n\(chat.sessionID ?? "nil")\n"
            try doc.write(toFile: out, atomically: true, encoding: .utf8)
        }
    }

    private func settled(_ chat: CommandemChat) -> Bool { !chat.busy && !chat.tierRoutingPending }

    private func waitFor(_ description: String, _ chat: CommandemChat, condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(20)
        while !condition() && Date() < deadline { try await Task.sleep(nanoseconds: 50_000_000) }
        guard condition() else {
            XCTFail("Timed out waiting for \(description). Chat error: \(chat.lastError ?? "none")")
            throw NSError(domain: "ChatRestartLiveSmokeTests", code: 1)
        }
    }
}
