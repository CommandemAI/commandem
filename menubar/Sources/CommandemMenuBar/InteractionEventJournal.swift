import Foundation

/// Content-free lifecycle evidence shared with internal/interactionevents.Event.
/// Fixed fields are deliberate: there is no text/details dictionary where a
/// prompt, transcript, tool input, path, or notification body can leak.
struct InteractionEventRecord: Codable, Equatable, Sendable {
    var schema_version = 1
    var event_id: String
    var family: String = "chat"
    var stage: String
    var outcome: String?
    var failure_class: String?
    var reason: String?
    var observed_at: String
    var elapsed_ms: Int64?
    var attempt: Int
    var parent_event_id: String?
    var run_id: String?
    var project_id: String?
    var session_id: String?
    var turn_id: String?
    var transition_id: String?
    var approval_id: String?
    var device_id: String?
    var notification_id: String?
    var mission_ref: String?
    var provider: String?
    var account_id: String?
    var model: String?
    var requested_model: String?
    var requested_effort: String?
    var surface: String?
    var source: String?
    var producer: String = "macos_app"
    var size_bucket: String?
    var output_bucket: String?
    var resets_at: String?
    var turns: Int?
    var preload_count: Int?
    var replay_count: Int?
    var kept_count: Int?
    var redaction: String = "content-free"

    init(eventID: String, stage: String, attempt: Int = 1,
         observedAt: Date = Date(), outcome: String? = nil,
         failureClass: String? = nil, reason: String? = nil,
         elapsedMS: Int64? = nil, parentEventID: String? = nil,
         runID: String? = nil, projectID: String? = nil, sessionID: String? = nil,
         turnID: String? = nil, transitionID: String? = nil,
         provider: String? = nil, accountID: String? = nil,
         model: String? = nil, requestedModel: String? = nil,
         requestedEffort: String? = nil, surface: String? = nil,
         source: String? = nil, outputBucket: String? = nil,
         resetsAt: Date? = nil, turns: Int? = nil,
         preloadCount: Int? = nil, replayCount: Int? = nil,
         keptCount: Int? = nil) {
        self.event_id = eventID
        self.stage = stage
        self.attempt = attempt
        self.observed_at = Self.stamp(observedAt)
        self.outcome = outcome
        self.failure_class = failureClass
        self.reason = reason
        self.elapsed_ms = elapsedMS
        self.parent_event_id = parentEventID
        self.run_id = runID
        self.project_id = projectID
        self.session_id = sessionID
        self.turn_id = turnID
        self.transition_id = transitionID
        self.provider = provider
        self.account_id = accountID
        self.model = model
        self.requested_model = requestedModel
        self.requested_effort = requestedEffort
        self.surface = surface
        self.source = source
        self.output_bucket = outputBucket
        self.resets_at = resetsAt.map(Self.stamp)
        self.turns = turns
        self.preload_count = preloadCount
        self.replay_count = replayCount
        self.kept_count = keptCount
    }

    var idempotenceKey: String { "\(event_id)\u{0}\(stage)\u{0}\(attempt)" }

    func line() -> String? {
        guard isValid else { return nil }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let data = try? encoder.encode(self) else { return nil }
        return String(data: data, encoding: .utf8)
    }

    private var isValid: Bool {
        guard schema_version == 1, family == "chat", redaction == "content-free",
              attempt >= 0, !event_id.isEmpty, !stage.isEmpty,
              elapsed_ms.map({ $0 >= 0 }) ?? true else { return false }
        let tokens = [event_id, family, stage, outcome, failure_class, reason,
                      parent_event_id, run_id, project_id, session_id, turn_id,
                      transition_id, provider, account_id, model,
                      requested_model, requested_effort, surface, source,
                      producer, size_bucket, output_bucket].compactMap { $0 }
        return tokens.allSatisfy { !$0.isEmpty && $0.utf8.count <= 256 &&
            $0.rangeOfCharacter(from: .whitespacesAndNewlines) == nil }
    }

    private static func stamp(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }
}

/// One serialized, best-effort macOS producer. append never performs file I/O
/// on the caller, so observation cannot delay chat or change its behavior.
enum InteractionEventJournal {
    static let maxBytes = 1024 * 1024
    nonisolated(unsafe) static var pathOverride: URL?
    private static let queue = DispatchQueue(label: "commandem.interaction-events", qos: .utility)
    nonisolated(unsafe) private static var seenByPath: [String: Set<String>] = [:]

    static var url: URL {
        pathOverride ?? ThemeStore.supportDir.appendingPathComponent("interaction_events.jsonl")
    }

    static func append(_ event: InteractionEventRecord, incognito: Bool) {
        guard !incognito, let line = event.line() else { return }
        let target = url
        queue.async { write(line: line, key: event.idempotenceKey, target: target) }
    }

    static func flushForTesting() { queue.sync {} }
    static func resetForTesting() { queue.sync { seenByPath = [:] } }

    private static func write(line: String, key: String, target: URL) {
        let fm = FileManager.default
        try? fm.createDirectory(at: target.deletingLastPathComponent(), withIntermediateDirectories: true)
        if seenByPath[target.path] == nil {
            let existing = (try? String(contentsOf: target, encoding: .utf8)) ?? ""
            var keys = Set<String>()
            for raw in existing.split(separator: "\n") {
                if let row = try? JSONDecoder().decode(InteractionEventRecord.self, from: Data(raw.utf8)) {
                    keys.insert(row.idempotenceKey)
                }
            }
            seenByPath[target.path] = keys
        }
        guard seenByPath[target.path]?.insert(key).inserted == true else { return }
        if let attrs = try? fm.attributesOfItem(atPath: target.path),
           let size = attrs[.size] as? Int, size > maxBytes,
           let data = try? Data(contentsOf: target) {
            let tail = data.suffix(maxBytes / 2)
            if let newline = tail.firstIndex(of: 0x0A) {
                try? Data(tail[tail.index(after: newline)...]).write(to: target, options: .atomic)
            }
        }
        guard let data = (line + "\n").data(using: .utf8) else { return }
        if let handle = try? FileHandle(forWritingTo: target) {
            defer { try? handle.close() }
            handle.seekToEndOfFile()
            handle.write(data)
        } else {
            try? data.write(to: target)
        }
        try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
    }
}
