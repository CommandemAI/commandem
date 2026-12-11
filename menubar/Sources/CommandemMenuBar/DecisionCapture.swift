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

/// Wire vocabulary for a decision row (contract/vocab.json decision_sources,
/// decision_shells); DecisionCaptureTests compares every case to the file.
enum DecisionSourceVocab: String, CaseIterable {
    case chatOption = "chat_option", chatOptionMulti = "chat_option_multi"
    case ownerStep = "owner_step", inbox, approvalCard = "approval_card", correction
}
enum DecisionShellVocab: String, CaseIterable {
    case macos, ios, android, web, cli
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
            "source": (pick.multi ? DecisionSourceVocab.chatOptionMulti : .chatOption).rawValue,
            "shell": DecisionShellVocab.macos.rawValue,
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

    /// The tapped pick waits here, per pane, until the owner SENDS: a tap only
    /// loads the composer, so recording it would log options the owner never
    /// sent. A newer tap in the same pane replaces the older one.
    private var pending: [String: (pick: DecisionPick, session: String?)] = [:]

    /// `session` is the chat session the tap happened in; a send in another
    /// session (a new chat, a resume) drops the pick instead of recording it.
    func stage(_ pick: DecisionPick, pane: String, session: String? = nil) {
        if pick.chosen.isEmpty {
            if pick.multi, let staged = pending[pane], staged.session == session,
               staged.pick.multi, staged.pick.options == pick.options {
                pending.removeValue(forKey: pane)
            }
            return
        }
        if pending.count > 64 { pending.removeAll() }
        pending[pane] = (pick, session)
    }

    /// Pure: the pick is confirmed only if every chosen option still stands as
    /// its own line of the sent text (a substring inside a longer sentence, or
    /// a rewritten option, is a different choice).
    nonisolated static func confirms(_ pick: DecisionPick, sentText: String) -> Bool {
        let picked = pick.chosen.compactMap { pick.options.indices.contains($0) ? pick.options[$0] : nil }
        var lines = Set(sentText.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) })
        // The Admiral tab addresses a turn ("@Admiral Yes"): the owner's own
        // first line is what follows the address.
        if let first = sentText.split(maxSplits: 1, omittingEmptySubsequences: false,
                                      whereSeparator: \.isNewline).first,
           first.hasPrefix("@"), let separator = first.firstIndex(where: \.isWhitespace),
           first.distance(from: first.startIndex, to: separator) > 1 {
            lines.insert(first[first.index(after: separator)...].trimmingCharacters(in: .whitespaces))
        }
        return !picked.isEmpty && picked.allSatisfy { lines.contains($0.trimmingCharacters(in: .whitespaces)) }
    }

    /// Called once a send has actually been accepted (not on a refused or early-returned submit). Always clears the pane's staged pick; records
    /// it only when the sent text confirms it.
    @discardableResult
    func sent(text: String, pane: String, project: String, sessionID: String?,
              privacy: String, commandemPath: String?) -> Bool {
        guard let staged = pending.removeValue(forKey: pane) else { return false }
        let pick = staged.pick
        guard staged.session == sessionID else { return false }
        guard Self.confirms(pick, sentText: text) else { return false }
        record(pick, project: project, sessionID: sessionID, privacy: privacy, commandemPath: commandemPath)
        return true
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
