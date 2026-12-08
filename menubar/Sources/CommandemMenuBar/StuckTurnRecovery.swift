import Foundation

/// App-side safety net for a "turn in progress" that never ends: the provider's own transcript says the turn
/// finished while the stream went silent. Pure, read-only: it never sends anything and never touches a proxy.
enum StuckTurnVerdict: Equatable {
    /// The last turn ended after the last human input; `texts` are its final assistant text blocks.
    case ended(texts: [String], endedAt: Date?)
    case running
    case unknown
}

struct StuckTurnObservation: Equatable {
    let session: String
    let generation: Int
    let startedAt: Date
    let lastEventAt: Date

    static func == (lhs: Self, rhs: Self) -> Bool {
        Data(lhs.session.utf8) == Data(rhs.session.utf8)
            && lhs.generation == rhs.generation
            && lhs.startedAt == rhs.startedAt
            && lhs.lastEventAt == rhs.lastEventAt
    }
}

enum StuckTurnPolicy {
    static let silenceSeconds: TimeInterval = 30
    /// A selection-time check uses a short silence floor so a turn that is genuinely finishing is not raced.
    static let selectionSilenceSeconds: TimeInterval = 5
    static func shouldProbe(busy: Bool, lastEventAt: Date, now: Date, probeInFlight: Bool,
                            alreadyRecovered: Bool, silence: TimeInterval = silenceSeconds) -> Bool {
        busy && !probeInFlight && !alreadyRecovered && now.timeIntervalSince(lastEventAt) >= silence
    }
}

enum StuckTurnProbe {
    private static let stamp: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter(); f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]; return f
    }()

    private static let wholeSecondStamp = ISO8601DateFormatter()

    private static func timestamp(_ object: [String: Any]) -> Date? {
        guard let value = object["timestamp"] as? String else { return nil }
        return stamp.date(from: value) ?? wholeSecondStamp.date(from: value)
    }

    private static func object(_ line: String) -> [String: Any]? {
        guard line.hasPrefix("{"), let data = line.data(using: .utf8) else { return nil }
        return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    }

    /// `lines` are the transcript's trailing JSONL lines, oldest first.
    static func claude(lines: [String]) -> StuckTurnVerdict {
        struct Entry { let human: Bool; let assistant: Bool; let stop: String?; let texts: [String]; let at: Date? }
        var entries: [Entry] = []
        for line in lines {
            guard let o = object(line), let type = o["type"] as? String, type == "user" || type == "assistant",
                  let message = o["message"] as? [String: Any] else { continue }
            let at = timestamp(o)
            let blocks = message["content"] as? [[String: Any]] ?? []
            let texts = blocks.compactMap { $0["type"] as? String == "text" ? $0["text"] as? String : nil }
                .filter { !$0.isEmpty }
            if type == "user" {
                let isText = (message["content"] as? String).map { !$0.isEmpty } ?? !texts.isEmpty
                entries.append(Entry(human: isText, assistant: false, stop: nil, texts: [], at: at))
            } else {
                entries.append(Entry(human: false, assistant: true, stop: message["stop_reason"] as? String,
                                     texts: texts, at: at))
            }
        }
        guard let lastHuman = entries.lastIndex(where: \.human) else { return .unknown }
        let after = entries[(lastHuman + 1)...]
        // Every stop reason that ends a turn is an end event; only tool_use, max_tokens or no assistant record
        // after the last human message mean work was cut off.
        guard let last = after.last, last.assistant, let stop = last.stop,
              ["end_turn", "stop_sequence", "refusal"].contains(stop) else { return .running }
        return .ended(texts: after.flatMap(\.texts), endedAt: last.at)
    }

    static func codex(lines: [String]) -> StuckTurnVerdict {
        var lastStarted: Int?
        var lastComplete: (index: Int, at: Date?)?
        var texts: [(Int, String)] = []
        for (index, line) in lines.enumerated() {
            guard let o = object(line), let payload = o["payload"] as? [String: Any] else { continue }
            let kind = payload["type"] as? String
            if o["type"] as? String == "event_msg" {
                if kind == "task_started" { lastStarted = index }
                if kind == "task_complete" { lastComplete = (index, timestamp(o)) }
            } else if o["type"] as? String == "response_item", kind == "message", payload["role"] as? String == "assistant" {
                let blocks = payload["content"] as? [[String: Any]] ?? []
                for block in blocks { if let text = block["text"] as? String, !text.isEmpty { texts.append((index, text)) } }
            }
        }
        guard let started = lastStarted else { return .unknown }
        guard let complete = lastComplete, complete.index > started else { return .running }
        return .ended(texts: texts.filter { $0.0 > started && $0.0 < complete.index }.map(\.1), endedAt: complete.at)
    }

    /// The last `maxBytes` of a file as complete lines. Off the main thread only.
    static func tail(of url: URL, maxBytes: Int = 512 * 1024) -> [String] {
        guard let handle = try? FileHandle(forReadingFrom: url) else { return [] }
        defer { try? handle.close() }
        guard let size = try? handle.seekToEnd() else { return [] }
        let start = size > UInt64(maxBytes) ? size - UInt64(maxBytes) : 0
        guard (try? handle.seek(toOffset: start)) != nil, let data = try? handle.readToEnd() else { return [] }
        var lines = String(decoding: data, as: UTF8.self).split(separator: "\n", omittingEmptySubsequences: true).map(String.init)
        if start > 0, !lines.isEmpty { lines.removeFirst() } // a partial first line
        return lines
    }

    /// Finds the provider's transcript for `sessionID` and classifies its tail. Off the main thread only.
    static func verdict(agent: String, sessionID: String, home: URL, account: String? = nil,
                        support: URL = ThemeStore.supportDir,
                        environment: [String: String] = ProcessInfo.processInfo.environment) -> StuckTurnVerdict {
        switch agent {
        case "claude":
            guard let config = claudeConfig(account: account, home: home, support: support, environment: environment),
                  let url = StuckTurnLocator.claudeTranscript(sessionID: sessionID, config: config) else { return .unknown }
            return claude(lines: tail(of: url))
        case "codex":
            // The lane's own account home (a named account keeps its rollouts there); an unavailable named root
            // reads unknown and never falls back to another account's files.
            guard case .root(let sessions) = CodexSessionsRoot.resolve(account: account, support: support, home: home,
                                                                       environment: environment),
                  let url = StuckTurnLocator.codexRollout(sessionID: sessionID, sessionsRoot: sessions) else { return .unknown }
            return codex(lines: tail(of: url))
        default: return .unknown
        }
    }
    private static func claudeConfig(account: String?, home: URL, support: URL,
                                     environment: [String: String]) -> URL? {
        let account = (account ?? "").trimmingCharacters(in: .whitespaces)
        if account.isEmpty || account.caseInsensitiveCompare("default") == .orderedSame {
            let custom = (environment["CLAUDE_CONFIG_DIR"] ?? "").trimmingCharacters(in: .whitespaces)
            if custom.isEmpty { return home.appendingPathComponent(".claude", isDirectory: true) }
            return custom.hasPrefix("/") ? URL(fileURLWithPath: custom, isDirectory: true) : nil
        }
        struct Registry: Decodable {
            struct Profile: Decodable { let name: String; let home: String }
            let profiles: [Profile]
        }
        let registryURL = support.appendingPathComponent("agent-accounts/claude/accounts.json")
        guard let data = try? Data(contentsOf: registryURL),
              let registry = try? JSONDecoder().decode(Registry.self, from: data),
              let profile = registry.profiles.first(where: { $0.name == account }),
              profile.home.hasPrefix("/") else { return nil }
        return URL(fileURLWithPath: profile.home, isDirectory: true)
    }
}

enum StuckTurnLocator {
    /// Claude keeps `<home>/.claude/projects/<encoded cwd>/<session>.jsonl`; the encoded directory is found by
    /// session id so the chat does not need its working directory.
    static func claudeTranscript(sessionID: String, home: URL) -> URL? {
        claudeTranscript(sessionID: sessionID, config: home.appendingPathComponent(".claude", isDirectory: true))
    }

    static func claudeTranscript(sessionID: String, config: URL) -> URL? {
        guard !sessionID.isEmpty, !sessionID.contains("/") else { return nil }
        let root = config.appendingPathComponent("projects", isDirectory: true)
        let dirs = (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)) ?? []
        let matches = dirs.map { $0.appendingPathComponent(sessionID + ".jsonl") }
            .filter { FileManager.default.fileExists(atPath: $0.path) }
        return matches.count == 1 ? matches.first : nil
    }

    /// Antigravity (agy) keeps `<home>/.gemini/antigravity-cli/brain/<session>/.system_generated/logs/transcript.jsonl`.
    /// Read-only; nil unless the id is a plain identifier and the file exists.
    static func antigravityTranscript(sessionID: String, home: URL) -> URL? {
        guard sessionID.range(of: #"^[A-Za-z0-9][A-Za-z0-9-]{7,63}$"#, options: .regularExpression) != nil else { return nil }
        let url = home.appendingPathComponent(".gemini/antigravity-cli/brain/\(sessionID)/.system_generated/logs/transcript.jsonl")
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }

    /// Grok keeps `<GROK_HOME or ~/.grok>/sessions/<percent-encoded cwd>/<id>/chat_history.jsonl`. Read-only;
    /// nil unless the id is a plain identifier and exactly one saved session claims it.
    static func grokTranscript(sessionID: String, home: URL, environment: [String: String] = [:]) -> URL? {
        guard sessionID.range(of: #"^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$"#, options: .regularExpression) != nil else { return nil }
        let custom = (environment["GROK_HOME"] ?? "").trimmingCharacters(in: .whitespaces)
        let base = custom.hasPrefix("/") ? URL(fileURLWithPath: custom, isDirectory: true)
            : home.appendingPathComponent(".grok", isDirectory: true)
        let root = base.appendingPathComponent("sessions", isDirectory: true)
        let dirs = (try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil)) ?? []
        let matches = dirs.map { $0.appendingPathComponent(sessionID, isDirectory: true).appendingPathComponent("chat_history.jsonl") }
            .filter { FileManager.default.fileExists(atPath: $0.path) }
        return matches.count == 1 ? matches.first : nil
    }

    /// Gemini keeps `<home>/.gemini/tmp/<project>/chats/session-<time>-<first 8 of id>.jsonl`; its first line
    /// carries the full `sessionId`, which must match exactly (the 8-character filename suffix can collide).
    /// Read-only; nil unless the id is a plain identifier and exactly one file claims it.
    static func geminiSession(sessionID: String, home: URL) -> URL? {
        guard sessionID.range(of: #"^[A-Za-z0-9][A-Za-z0-9-]{7,63}$"#, options: .regularExpression) != nil else { return nil }
        let suffix = "-" + String(sessionID.prefix(8)) + ".jsonl"
        let tmp = home.appendingPathComponent(".gemini/tmp", isDirectory: true)
        let fm = FileManager.default
        for project in (try? fm.contentsOfDirectory(at: tmp, includingPropertiesForKeys: nil)) ?? [] {
            let chats = project.appendingPathComponent("chats", isDirectory: true)
            for file in (try? fm.contentsOfDirectory(at: chats, includingPropertiesForKeys: nil)) ?? []
            where file.lastPathComponent.hasPrefix("session-") && file.lastPathComponent.hasSuffix(suffix) {
                guard let handle = try? FileHandle(forReadingFrom: file) else { continue }
                let head = (try? handle.read(upToCount: 4096)) ?? Data()
                try? handle.close()
                let first = String(decoding: head, as: UTF8.self).split(separator: "\n", maxSplits: 1).first.map(String.init) ?? ""
                // Tolerate JSON spacing: the CLI's own writer and other writers differ in whitespace.
                if first.replacingOccurrences(of: " ", with: "").contains("\"sessionId\":\"\(sessionID)\"") { return file }
            }
        }
        return nil
    }

    /// Codex keeps `<home>/.codex/sessions/YYYY/MM/DD/rollout-<timestamp>-<session>.jsonl`.
    static func codexRollout(sessionID: String, home: URL) -> URL? {
        codexRollout(sessionID: sessionID, sessionsRoot: home.appendingPathComponent(".codex/sessions", isDirectory: true))
    }

    /// The same search under an explicit `<CODEX_HOME>/sessions` (a named account keeps its own).
    static func codexRollout(sessionID: String, sessionsRoot root: URL) -> URL? {
        guard !sessionID.isEmpty, !sessionID.contains("/") else { return nil }
        func children(_ url: URL) -> [URL] {
            ((try? FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil)) ?? [])
                .sorted { $0.lastPathComponent > $1.lastPathComponent } // newest dates first
        }
        for year in children(root) { for month in children(year) { for day in children(month) {
            if let hit = children(day).first(where: { $0.lastPathComponent.hasSuffix("-" + sessionID + ".jsonl") }) { return hit }
        } } }
        return nil
    }
}
