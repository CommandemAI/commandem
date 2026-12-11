import Foundation

/// One option block the owner answered: the options in shown order, the
/// indices picked, and whether the block was a multi-select. The shell only
/// reports it; the Go writer (`commandem decision record`) redacts, caps,
/// computes "overrode the recommendation" and skips incognito chats. By the
/// options-block convention the first option is the recommended one.
struct DecisionPick: Equatable {
    var options: [String]
    var chosen: [Int]
    var multi: Bool
}

@MainActor
final class DecisionCapture {
    static let shared = DecisionCapture()

    /// Runs the recorder. Replaceable so tests never spawn a process.
    var runner: @Sendable ([String], String, String?) async -> Void = { args, stdin, path in
        _ = await CommandemExec.capture(commandemPath: path, args, stdin: stdin, timeout: 15)
    }

    /// The JSON row for `commandem decision record -` (on stdin, never argv).
    /// Pure so a test pins the wire shape without a process.
    nonisolated static func rowJSON(_ pick: DecisionPick, project: String, sessionID: String?) -> String {
        var row: [String: Any] = [
            "source": pick.multi ? "chat_option_multi" : "chat_option",
            "shell": "macos",
            "options": pick.options,
            "chosen": pick.chosen,
        ]
        if !pick.options.isEmpty { row["recommended"] = 0 }
        if !project.isEmpty { row["project"] = project }
        if let sessionID, !sessionID.isEmpty { row["session_id"] = sessionID }
        guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
              let s = String(data: data, encoding: .utf8) else { return "{}" }
        return s
    }

    nonisolated static func arguments(privacy: String) -> [String] {
        ["decision", "record", "--privacy", privacy, "--json", "-"]
    }

    /// Fire and forget, off the main thread; a failure is never shown (the
    /// capture never gates the owner's action).
    func record(_ pick: DecisionPick, project: String, sessionID: String?,
                privacy: String, commandemPath: String?) {
        guard !pick.chosen.isEmpty else { return }
        let run = runner
        let args = Self.arguments(privacy: privacy)
        let stdin = Self.rowJSON(pick, project: project, sessionID: sessionID)
        Task.detached(priority: .utility) { await run(args, stdin, commandemPath) }
    }
}
