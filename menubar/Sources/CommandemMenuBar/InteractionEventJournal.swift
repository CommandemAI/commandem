import Foundation
import CryptoKit
import Darwin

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
    var suggestion_id: String?
    var impression_id: String?
    var evidence_id: String?
    var note_id: String?
    var provider: String?
    var account_id: String?
    var account_id_kind: String? = nil
    var model: String?
    var requested_model: String?
    var requested_effort: String?
    var surface: String?
    var source: String?
    var scope: String?
    var action_class: String?
    var privacy_mode: String?
    /// "alert" | "passive" for notification events (additive).
    var interruption: String?
    var suggestion_family: String?
    var generation_path: String?
    var cache_state: String?
    var scorer: String?
    var scorer_version: String?
    var edit_distance_bucket: String?
    var rating: String?
    var app_version: String?
    var app_build: String?
    var app_revision: String?
    var producer: String = "macos_app"
    var size_bucket: String?
    var output_bucket: String?
    var resets_at: String?
    var turns: Int?
    var preload_count: Int?
    var replay_count: Int?
    var kept_count: Int?
    var rank: Int?
    var candidate_count: Int?
    var input_tokens: Int64?
    var output_tokens: Int64?
    var cost_micros: Int64?
    var tokens_known: Bool?
    var cost_known: Bool?
    var redaction: String = "content-free"

    init(eventID: String, family: String = "chat", stage: String, attempt: Int = 1,
         observedAt: Date = Date(), outcome: String? = nil,
         failureClass: String? = nil, reason: String? = nil,
         elapsedMS: Int64? = nil, parentEventID: String? = nil,
         runID: String? = nil, projectID: String? = nil, sessionID: String? = nil,
         turnID: String? = nil, transitionID: String? = nil,
         notificationID: String? = nil,
         provider: String? = nil, accountID: String? = nil,
         model: String? = nil, requestedModel: String? = nil,
         requestedEffort: String? = nil, surface: String? = nil,
         source: String? = nil, scope: String? = nil,
         actionClass: String? = nil, outputBucket: String? = nil,
         resetsAt: Date? = nil, turns: Int? = nil,
         preloadCount: Int? = nil, replayCount: Int? = nil,
         keptCount: Int? = nil, suggestionID: String? = nil,
         impressionID: String? = nil, evidenceID: String? = nil,
         noteID: String? = nil,
         privacyMode: String? = nil, interruption: String? = nil,
         suggestionFamily: String? = nil,
         generationPath: String? = nil, cacheState: String? = nil,
         scorer: String? = nil, scorerVersion: String? = nil,
         editDistanceBucket: String? = nil, rating: String? = nil,
         appVersion: String? = nil, appBuild: String? = nil,
         appRevision: String? = nil,
         rank: Int? = nil, candidateCount: Int? = nil,
         inputTokens: Int64? = nil, outputTokens: Int64? = nil,
         costMicros: Int64? = nil, tokensKnown: Bool? = nil,
         costKnown: Bool? = nil) {
        self.event_id = eventID
        self.family = family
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
        self.notification_id = notificationID
        self.provider = provider
        self.account_id = accountID
        self.model = model
        self.requested_model = requestedModel
        self.requested_effort = requestedEffort
        self.surface = surface
        self.source = source
        self.scope = scope
        self.action_class = actionClass
        self.output_bucket = outputBucket
        self.resets_at = resetsAt.map(Self.stamp)
        self.turns = turns
        self.preload_count = preloadCount
        self.replay_count = replayCount
        self.kept_count = keptCount
        self.suggestion_id = suggestionID
        self.impression_id = impressionID
        self.evidence_id = evidenceID
        self.note_id = noteID
        self.privacy_mode = privacyMode
        self.interruption = interruption
        self.suggestion_family = suggestionFamily
        self.generation_path = generationPath
        self.cache_state = cacheState
        self.scorer = scorer
        self.scorer_version = scorerVersion
        self.edit_distance_bucket = editDistanceBucket
        self.rating = rating
        self.app_version = appVersion
        self.app_build = appBuild
        self.app_revision = appRevision
        self.rank = rank
        self.candidate_count = candidateCount
        self.input_tokens = inputTokens
        self.output_tokens = outputTokens
        self.cost_micros = costMicros
        self.tokens_known = tokensKnown
        self.cost_known = costKnown
    }

    var idempotenceKey: String {
        "\(event_id)\u{0}\(suggestion_id ?? "")\u{0}\(stage)\u{0}\(attempt)"
    }

    func line() -> String? {
        guard isValid else { return nil }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let data = try? encoder.encode(self) else { return nil }
        guard var text = String(data: data, encoding: .utf8) else { return nil }
        // Match Go omitempty: a turn with no announce note omits the key.
        text = text.replacingOccurrences(of: ",\"note_id\":null", with: "")
        return text
    }

    private var isValid: Bool {
        guard schema_version == 1, ["app", "chat", "notification", "suggestion", "voice"].contains(family),
              redaction == "content-free",
              attempt >= 0, !event_id.isEmpty, !stage.isEmpty,
              elapsed_ms.map({ $0 >= 0 }) ?? true,
              rank.map({ $0 >= 0 }) ?? true,
              candidate_count.map({ $0 >= 0 }) ?? true,
              input_tokens.map({ $0 >= 0 }) ?? true,
              output_tokens.map({ $0 >= 0 }) ?? true,
              cost_micros.map({ $0 >= 0 }) ?? true else { return false }
        let tokens = [event_id, family, stage, outcome, failure_class, reason,
                      parent_event_id, run_id, project_id, session_id, turn_id,
                      transition_id, approval_id, device_id, notification_id,
                      mission_ref, provider, account_id, account_id_kind, model,
                      requested_model, requested_effort, surface, source,
                      scope, action_class, privacy_mode, interruption, suggestion_id,
                      impression_id, evidence_id, note_id, suggestion_family,
                      generation_path, cache_state, scorer, scorer_version,
                      edit_distance_bucket, rating,
                      app_version, app_build, app_revision,
                      producer, size_bucket, output_bucket].compactMap { $0 }
        guard tokens.allSatisfy({ !$0.isEmpty && $0.utf8.count <= 256 &&
            $0.rangeOfCharacter(from: .whitespacesAndNewlines) == nil }
        ) else { return false }
        if family == "suggestion" {
            let stages = ["eligible", "generated", "impressed", "inserted", "edited",
                          "sent", "dismissed", "abandoned", "rated"]
            let families = ["starter", "generated_prompt", "smart_reply", "model_effort",
                            "prompt_quality", "matrix_context", "transition"]
            let paths = ["history_retrieval", "generated_model", "deterministic", "policy",
                         "matrix", "transition_plan", "unknown"]
            guard stages.contains(stage), impression_id != nil,
                  suggestion_family.map(families.contains) == true,
                  generation_path.map(paths.contains) == true else { return false }
            if stage != "eligible" && stage != "generated" {
                guard suggestion_id != nil, (rank ?? 0) > 0 else { return false }
            }
            if cost_known != true && (cost_micros ?? 0) != 0 { return false }
            if tokens_known != true && ((input_tokens ?? 0) != 0 || (output_tokens ?? 0) != 0) {
                return false
            }
        }
        if family == "notification" {
            let stages = ["requested", "suppressed", "submitted", "presented", "opened", "acted",
                          "cleared", "failed"]
            let sources = ["update", "approval", "plan", "fleet", "attention", "killed",
                           "review", "run", "message", "blocked", "system"]
            let surfaces = ["native", "osascript", "notification_center", "home", "dock", "menu"]
            let actions = ["default", "dismiss", "clear_all", "relaunch", "allow", "deny",
                           "approve", "open", "stop", "allow_here", "allow_global",
                           "mark_read", "settings"]
            guard stages.contains(stage), notification_id != nil,
                  source.map(sources.contains) == true,
                  surface.map(surfaces.contains) == true else { return false }
            if let action_class, !actions.contains(action_class) { return false }
            if stage == "acted" && action_class == nil { return false }
            if stage == "requested" && attempt < 1 { return false }
        }
        if family == "voice" {
            let stages = ["authorization", "capture_started", "recognized", "cancelled",
                          "wake_checked", "mapped", "previewed", "decision", "executed",
                          "playback_started", "playback_completed", "playback_cancelled", "failed"]
            let sources = ["microphone", "speech_recognizer", "deterministic", "apple_model",
                           "preview", "command", "playback", "manual", "spoken"]
            let surfaces = ["composer", "confirmation", "response", "settings"]
            let outcomes = ["requested", "granted", "denied", "unavailable", "started",
                            "completed", "partial", "empty", "cancelled", "matched",
                            "unmatched", "mapped", "missed", "shown", "confirmed",
                            "unrecognized", "succeeded", "failed"]
            let actions = ["attention", "queue", "projectStatus", "openProject",
                           "snoozeProject", "stopEverything", "read_aloud", "auto_read",
                           "spoken_loop", "settings_preview", "confirmation_prompt",
                           "command_result"]
            let failures = ["microphone_denied", "speech_denied", "recognizer_unavailable",
                            "on_device_unavailable", "input_route", "input_format",
                            "engine_start", "recognition", "command"]
            guard stages.contains(stage), source.map(sources.contains) == true,
                  surface.map(surfaces.contains) == true,
                  outcome.map(outcomes.contains) == true else { return false }
            if let action_class, !actions.contains(action_class) { return false }
            if let failure_class, !failures.contains(failure_class) { return false }
            if stage == "failed" && failure_class == nil { return false }
            if stage == "executed" && action_class == nil { return false }
        }
        if family == "app" {
            let stages = ["launched", "launch_ready", "first_usable",
                          "project_switch_started", "pane_load_started", "pane_ready",
                          "pressure_started", "pressure_recovered",
                          "termination_requested", "terminated", "recovered"]
            let sources = ["process", "project_switch", "pane_load",
                           "memory_pressure", "thermal_pressure", "launch_marker"]
            let surfaces = ["app", "chat", "files", "search", "log", "activity",
                            "history", "graph", "diff", "shell", "config", "stats",
                            "actions", "roadmap", "board", "notes", "links"]
            let outcomes = ["started", "ready", "graceful", "abnormal_previous",
                            "warning", "critical", "serious", "nominal", "recovered"]
            guard stages.contains(stage), source.map(sources.contains) == true,
                  surface.map(surfaces.contains) == true,
                  outcome.map(outcomes.contains) == true,
                  app_version?.isEmpty == false, app_build?.isEmpty == false,
                  app_revision?.isEmpty == false else { return false }
        }
        return true
    }

    private static func stamp(_ date: Date) -> String {
        ISODateCache.fractionalString(from: date)
    }
}

/// One serialized, best-effort macOS producer. append never performs file I/O
/// on the caller, so observation cannot delay chat or change its behavior.
enum InteractionEventJournal {
    static let maxBytes = 1024 * 1024
    static let retentionSeconds: TimeInterval = 30 * 24 * 60 * 60
    nonisolated(unsafe) static var pathOverride: URL?
    private static let queue = DispatchQueue(label: "commandem.interaction-events", qos: .utility)
    nonisolated(unsafe) private static var seenByPath: [String: Set<String>] = [:]
    nonisolated(unsafe) private static var saltByPath: [String: Data] = [:]

    // Under XCTest the default is a private per-process file (the
    // ChatProcessLedger/ChatTrace precedent). Chat tests that never set
    // pathOverride were appending fixture rows (project "pause-resume-*",
    // 12-row held bursts with no project) to the owner's real journal,
    // interleaved with genuine events -- the log that reconstructed the
    // 2026-10-09 held-message loss, and had to be filtered by hand to do it.
    static var url: URL {
        if let pathOverride { return pathOverride }
        if NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return FileManager.default.temporaryDirectory
                .appendingPathComponent("commandem-test-\(getpid())-interaction_events.jsonl")
        }
        return ThemeStore.supportDir.appendingPathComponent("interaction_events.jsonl")
    }

    /// Notification evidence is rare (tens a day) beside chat/suggestion rows
    /// (hundreds an hour). Sharing one 1 MiB file with them meant the byte trim
    /// below discarded notification rows within hours, so a "30 day" notification
    /// metric covered about three. Notification rows get their own file and a
    /// larger cap. A path override (tests) is honoured unless it is the default
    /// journal name, so a test that sets its own file still sees every row.
    static let notificationFileName = "interaction_notifications.jsonl"
    static let notificationMaxBytes = 4 * 1024 * 1024

    static func target(forFamily family: String) -> URL {
        let base = url
        guard family == "notification", base.lastPathComponent == "interaction_events.jsonl"
        else { return base }
        return base.deletingLastPathComponent().appendingPathComponent(notificationFileName)
    }

    static func append(_ event: InteractionEventRecord, incognito: Bool) {
        guard !incognito else { return }
        let target = target(forFamily: event.family)
        queue.async {
            var safe = event
            safe.account_id = pseudonym(account: event.account_id, target: target)
            safe.account_id_kind = safe.account_id == nil ? nil : "hmac-sha256-v1"
            guard let line = safe.line() else { return }
            write(line: line, key: safe.idempotenceKey, target: target)
        }
    }

    static func flushForTesting() { queue.sync {} }
    /// Termination is the one lifecycle boundary where best-effort queued
    /// writes would otherwise be lost with the process. Call only after the
    /// final row is enqueued; ordinary interactions never wait on this queue.
    static func flushForTermination() { queue.sync {} }
    static func resetForTesting() { queue.sync { seenByPath = [:]; saltByPath = [:] } }

    private static func pseudonym(account: String?, target: URL) -> String? {
        guard let account, !account.isEmpty else { return nil }
        let saltURL = target.deletingLastPathComponent()
            .appendingPathComponent("interaction_event_salt")
        let path = saltURL.path
        var salt = saltByPath[path] ?? (try? Data(contentsOf: saltURL))
        if salt?.count != 32 {
            salt = createSaltOnce(at: saltURL)
        }
        guard let salt, salt.count == 32 else { return nil }
        saltByPath[path] = salt
        let code = HMAC<SHA256>.authenticationCode(for: Data(account.utf8),
                                                    using: SymmetricKey(data: salt))
        return "acct-" + code.prefix(12).map { String(format: "%02x", $0) }.joined()
    }

    private static func createSaltOnce(at saltURL: URL) -> Data? {
        let fm = FileManager.default
        do {
            try fm.createDirectory(at: saltURL.deletingLastPathComponent(),
                                   withIntermediateDirectories: true)
        } catch {
            return nil
        }
        let created = Data((0..<32).map { _ in UInt8.random(in: 0...255) })
        let fd = Darwin.open(saltURL.path, O_WRONLY | O_CREAT | O_EXCL, S_IRUSR | S_IWUSR)
        if fd >= 0 {
            var wroteAll = false
            defer {
                Darwin.close(fd)
                if !wroteAll { try? fm.removeItem(at: saltURL) }
            }
            let written = created.withUnsafeBytes { raw -> Int in
                guard let base = raw.baseAddress else { return -1 }
                var offset = 0
                while offset < raw.count {
                    let count = Darwin.write(fd, base.advanced(by: offset), raw.count - offset)
                    if count <= 0 { return -1 }
                    offset += count
                }
                return offset
            }
            guard written == created.count, Darwin.fsync(fd) == 0 else { return nil }
            wroteAll = true
            return created
        }
        guard errno == EEXIST else { return nil }
        // Another producer created the inode and may still be finishing its
        // 32-byte write. Never generate/cache a second salt in that window.
        for _ in 0..<100 {
            if let winner = try? Data(contentsOf: saltURL), winner.count == 32 {
                return winner
            }
            Thread.sleep(forTimeInterval: 0.002)
        }
        return nil
    }

    /// Holds the same `<file>.lck` flock Go's store.WithLock takes, so the Go CLI
    /// and this app never interleave an append with the other's prune/trim
    /// rewrite of a shared file (interaction_notifications.jsonl has both
    /// writers). Without it a rewrite from a stale read drops the other
    /// writer's rows. If the lock cannot be taken we proceed unlocked, as Go does.
    private static func write(line: String, key: String, target: URL) {
        try? FileManager.default.createDirectory(
            at: target.deletingLastPathComponent(), withIntermediateDirectories: true)
        let fd = Darwin.open(target.path + ".lck", O_CREAT | O_RDWR, 0o644)
        if fd >= 0, flock(fd, LOCK_EX) == 0 {
            defer { _ = flock(fd, LOCK_UN); Darwin.close(fd) }
            writeLocked(line: line, key: key, target: target)
        } else {
            if fd >= 0 { Darwin.close(fd) }
            writeLocked(line: line, key: key, target: target)
        }
    }

    private static func writeLocked(line: String, key: String, target: URL) {
        let fm = FileManager.default
        try? fm.createDirectory(at: target.deletingLastPathComponent(), withIntermediateDirectories: true)
        if seenByPath[target.path] == nil {
            let existing = (try? String(contentsOf: target, encoding: .utf8)) ?? ""
            var keys = Set<String>()
            var rewritten: [String] = []
            var scrubbed = false
            let cutoff = Date().addingTimeInterval(-retentionSeconds)
            for raw in existing.split(separator: "\n") {
                if var row = try? JSONDecoder().decode(InteractionEventRecord.self, from: Data(raw.utf8)) {
                    if let observed = Self.date(row.observed_at), observed < cutoff {
                        scrubbed = true
                        continue
                    }
                    let prior = row.account_id
                    if row.account_id_kind != "hmac-sha256-v1" {
                        row.account_id = pseudonym(account: prior, target: target)
                        row.account_id_kind = row.account_id == nil ? nil : "hmac-sha256-v1"
                    }
                    scrubbed = scrubbed || prior != row.account_id
                    keys.insert(row.idempotenceKey)
                    // Keep the original bytes unless this pass changed the row:
                    // re-encoding drops fields only the Go writer knows.
                    rewritten.append(prior != row.account_id ? (row.line() ?? String(raw)) : String(raw))
                } else {
                    rewritten.append(String(raw))
                }
            }
            if scrubbed, let data = (rewritten.joined(separator: "\n") + "\n").data(using: .utf8) {
                try? data.write(to: target, options: .atomic)
                try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
            }
            seenByPath[target.path] = keys
        }
        guard seenByPath[target.path]?.insert(key).inserted == true else { return }
        let byteCap = target.lastPathComponent == notificationFileName ? notificationMaxBytes : maxBytes
        if let attrs = try? fm.attributesOfItem(atPath: target.path),
           let size = attrs[.size] as? Int, size > byteCap,
           let data = try? Data(contentsOf: target) {
            let tail = data.suffix(byteCap / 2)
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

    private static func date(_ value: String) -> Date? {
        ISODateCache.parseFractional(value)
    }
}
