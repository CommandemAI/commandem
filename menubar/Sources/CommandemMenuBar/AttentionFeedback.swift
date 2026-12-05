import Foundation

/// The owner's verdict on an attention flag. The shell only records it: the
/// Go recorder (`commandem attention-feedback record`) redacts the text, keeps
/// none for private chats, and appends to a local corpus. Recording never
/// changes attention policy, which stays deterministic Go.
enum AttentionFeedbackLabel: String {
    /// "Not for me" on a Needs you pill.
    case falseFlag = "false_flag"
    /// "Should have flagged me" on an unflagged turn.
    case missedAsk = "missed_ask"
}

struct AttentionFeedbackRequest: Equatable {
    var label: AttentionFeedbackLabel
    var turnID: String
    var agent: String
    var project: String
    /// PrivacyMode.rawValue; anything but "standard" stores no text.
    var privacy: String
    var text: String
    var sourceItemKind: String? = nil
    var rule: String? = nil

    /// CLI arguments. The message text goes on stdin, never argv.
    var arguments: [String] {
        var a = ["attention-feedback", "record", "--label", label.rawValue, "--turn", turnID,
                 "--privacy", privacy, "--text-stdin"]
        if !agent.isEmpty { a += ["--agent", agent] }
        if !project.isEmpty { a += ["--chat-project", project] }
        if let sourceItemKind, let rule { a += ["--source-item-kind", sourceItemKind, "--rule", rule] }
        return a
    }

    /// Private chats never send their text to the recorder at all.
    var stdin: String { privacy == PrivacyMode.standard.rawValue ? text : "" }
}

@MainActor
final class AttentionFeedback {
    static let shared = AttentionFeedback()

    /// Runs the recorder. Replaceable so tests never spawn a process.
    var runner: @Sendable ([String], String, String?) async -> Void = { args, stdin, path in
        _ = await CommandemExec.capture(commandemPath: path, args, stdin: stdin, timeout: 15)
    }

    /// Reads the acknowledged turn keys. Replaceable so tests never spawn a process.
    var reader: @Sendable ([String], String?) async -> String = { args, path in
        await CommandemExec.capture(commandemPath: path, args, timeout: 15).output
    }

    /// Load the persisted "Not for me" keys once (at launch), off the main
    /// thread; the render path never reads a file or spawns a process.
    func loadAcknowledged(commandemPath: String?, markers: NeedsYouChatMarkers = .shared) {
        let read = reader
        Task.detached(priority: .utility) {
            let out = await read(["attention-feedback", "acks", "--json"], commandemPath)
            let keys = Self.parseAcknowledged(out)
            await MainActor.run { markers.loadPersisted(keys) }
        }
    }

    nonisolated static func parseAcknowledged(_ json: String) -> [String] {
        struct Reply: Decodable { let acknowledged: [String]? }
        guard let data = json.data(using: .utf8),
              let r = try? JSONDecoder().decode(Reply.self, from: data) else { return [] }
        return r.acknowledged ?? []
    }

    /// Acknowledge or raise the flag locally (immediately, in memory) and hand
    /// the example to the Go recorder off the main thread.
    func submit(_ request: AttentionFeedbackRequest, messageID: UUID, commandemPath: String?,
                markers: NeedsYouChatMarkers = .shared) {
        switch request.label {
        case .falseFlag: markers.acknowledge(turn: messageID)
        case .missedAsk: markers.raise(turn: messageID, project: request.project)
        }
        let run = runner
        let args = request.arguments, stdin = request.stdin
        Task.detached(priority: .utility) { await run(args, stdin, commandemPath) }
    }
}
