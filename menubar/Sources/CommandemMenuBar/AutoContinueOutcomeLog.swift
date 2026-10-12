import Foundation
import Darwin

// AutoContinueOutcome is the GUI half of the outcome instrument -- the same
// field set cmd/commandem/autocontinue_outcome.go writes, with source "gui".
//
// Trigger (2026-09-23 audit): no outcome record existed for GUI continuations,
// so nobody could say whether a nudge un-sticks a session or spends quota for
// nothing. receipts.jsonl covers unattended CLI runs only. Mechanism: the loop
// had no place to write what it decided or what came back, and `turnDidWork`
// was computed and thrown away.
//
// Additive-only, like every state file here: new fields are optional and old
// readers ignore unknown keys.
struct AutoContinueOutcome: Codable, Equatable {
    var ts: String
    var project: String
    var session_id: String?
    /// Which surface sent it. Always "gui" from this file.
    var source: String
    /// Exact continuation identity. Legacy rows lack it and are never guessed.
    var outcome_id: String?
    var agent: String?
    var account: String?
    /// Where the WORDS came from: "custom" (the user's own text), "composed"
    /// (a corpus-pinned template), "consult" (a model PICKED the template; it
    /// never writes one -- the LF-2x2 invariant).
    var composer: String
    /// The continuation template kind, or "custom".
    var kind: String
    /// The session state at the moment of the nudge.
    var state: String
    /// Whether the turn PRECEDING this continuation made any tool calls. This
    /// is the input to the dry_twice escalation -- the dead `turnDidWork`
    /// plumbing the audit found, finally consumed.
    var turn_did_work_before: Bool
    /// Continuation budget left after this one.
    var remaining: Int
    var decision: String
    var decision_source: String
    var consult_cost_usd: Double?
    /// Filled when the FOLLOWING turn completes; nil when the user intervened
    /// first or the turn failed.
    var next_turn: AutoContinueNextTurn?
    var halt_reason: String?
    /// Set on the separate wake record when a paused continuation loop
    /// re-enters its normal gates after a known provider reset.
    var resumed_after: String?
    /// Length ONLY of an unparseable consult reply. Never its text: the reply
    /// is model output and the log is not a transcript.
    var consult_reply_len: Int?
    /// Whether THIS decision was reached only after the idle window elapsed
    /// (true), or was one of the IMMEDIATE backstops -- kill / quota / the
    /// completion-or-waiting check / dry_twice -- decided the instant the
    /// preceding turn's `result` event arrived, before the idle timer was
    /// ever armed (false). Trigger (2026-10-12 field report): an owner saw a
    /// "halt_waiting" line land the moment a turn ended and asked why
    /// auto-continue "fired" when its own idle setting read 10 minutes --
    /// the answer is that this decision never consulted the idle window at
    /// all, which was unreadable from the line itself. nil on rows written
    /// before this field existed (unknown, never guessed).
    var evaluated_after_idle: Bool?
    /// The configured "Nudge after idle for" threshold (seconds) in effect
    /// at decision time, independent of `evaluated_after_idle` -- so a
    /// reader sees both the configured timer AND whether this particular
    /// decision actually waited for it, without reading code.
    var idle_window_s: Double?

    init(ts: String = AutoContinueOutcome.stamp(), project: String, sessionID: String? = nil,
         composer: String, kind: String, state: String, turnDidWorkBefore: Bool,
         remaining: Int, decision: String, decisionSource: String,
         consultCostUSD: Double? = nil, haltReason: String? = nil,
         resumedAfter: String? = nil, consultReplyLen: Int? = nil,
         nextTurn: AutoContinueNextTurn? = nil,
         agent: String? = nil, account: String? = nil,
         evaluatedAfterIdle: Bool? = nil, idleWindowSec: Double? = nil) {
        self.ts = ts
        self.project = project
        self.session_id = sessionID
        self.source = "gui"
        self.outcome_id = UUID().uuidString
        self.agent = agent
        self.account = account
        self.composer = composer
        self.kind = kind
        self.state = state
        self.turn_did_work_before = turnDidWorkBefore
        self.remaining = remaining
        self.decision = decision
        self.decision_source = decisionSource
        self.consult_cost_usd = consultCostUSD
        self.next_turn = nextTurn
        self.halt_reason = haltReason
        self.resumed_after = resumedAfter
        self.consult_reply_len = consultReplyLen
        self.evaluated_after_idle = evaluatedAfterIdle
        self.idle_window_s = idleWindowSec
    }

    static func stamp(_ d: Date = Date()) -> String {
        let f = ISO8601DateFormatter()
        f.timeZone = TimeZone(identifier: "UTC")
        return f.string(from: d)
    }

    /// line renders exactly what goes on disk: one compact JSON object, no
    /// trailing newline (the writer adds it). Pure, so the field set is
    /// asserted without touching the filesystem.
    func line() -> String {
        let enc = JSONEncoder()
        enc.outputFormatting = [.sortedKeys]
        guard let d = try? enc.encode(self), let s = String(data: d, encoding: .utf8) else {
            return ""
        }
        return s
    }
}

/// The measured RESULT of a continuation -- the half that makes the log
/// evidence rather than a record of intent.
struct AutoContinueNextTurn: Codable, Equatable {
    var tool_uses: Int
    var result_kind: String?
    var duration_s: Double?
}

/// AutoContinueOutcomeLog appends one line per continuation to
/// <support>/autocontinue_outcomes.jsonl, size-capped the way
/// render_storms.log is: readers only ever want the recent tail, and an
/// uncapped append-only file makes every reader's scan slower forever.
enum AutoContinueOutcomeLog {
    static let maxBytes = 512 * 1024
    /// Overridable so tests (and the soak's throwaway support dir) never touch
    /// the owner's real log.
    nonisolated(unsafe) static var pathOverride: URL?
    private static let writerLock = NSLock()

    static var url: URL {
        pathOverride ?? ThemeStore.supportDir
            .appendingPathComponent("autocontinue_outcomes.jsonl")
    }

    /// append is best-effort by design: a telemetry write must never fail the
    /// nudge it is measuring, so every error is swallowed.
    static func append(_ o: AutoContinueOutcome) {
        let text = o.line()
        if text.isEmpty { return }
        write(text + "\n")
    }

    /// Bind a result to the exact sent continuation, not the last writer in a
    /// global file. Missing/rotated/duplicate IDs and completed rows are no-ops.
    /// Unknown fields and every unrelated raw line are retained byte-for-byte.
    static func updateNextTurn(_ n: AutoContinueNextTurn, outcomeID: String) {
        guard !outcomeID.isEmpty else { return }
        withWriteLock { target in
            guard let data = try? Data(contentsOf: target),
                  let text = String(data: data, encoding: .utf8),
                  let resultData = try? JSONEncoder().encode(n),
                  let result = try? JSONSerialization.jsonObject(with: resultData) else { return }
            var lines = text.components(separatedBy: "\n")
            let matches = lines.indices.filter { index in
                guard let row = object(lines[index]) else { return false }
                return row["outcome_id"] as? String == outcomeID
            }
            guard matches.count == 1, let index = matches.first,
                  var row = object(lines[index]), row["source"] as? String == "gui",
                  ["continue", "fallback"].contains(row["decision"] as? String ?? ""),
                  row["halt_reason"] == nil, row["next_turn"] == nil else { return }
            row["next_turn"] = result
            guard let encoded = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
                  let updated = String(data: encoded, encoding: .utf8) else { return }
            lines[index] = updated
            writeAtomic(Data(lines.joined(separator: "\n").utf8), to: target)
        }
    }

    /// Consults may see this chat's history only. Native session IDs are scoped
    /// to provider and Profile; old unknown provenance is not inferred.
    static func latest(project: String, sessionID: String?, agent: String?, account: String?) -> AutoContinueOutcome? {
        read().last { row in
            row.project == project && row.session_id == sessionID &&
                row.agent == agent && row.account == account && row.source == "gui"
        }
    }

    /// read returns the parsed lines oldest-first. A torn or unparseable line
    /// is skipped, never fatal -- the discipline every .jsonl reader here uses.
    static func read() -> [AutoContinueOutcome] {
        guard let data = try? Data(contentsOf: url),
              let text = String(data: data, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap {
            try? JSONDecoder().decode(AutoContinueOutcome.self, from: Data($0.utf8))
        }
    }

    private static func write(_ s: String) {
        withWriteLock { target in
            var data: Data
            do { data = try Data(contentsOf: target) }
            catch {
                guard let error = error as? CocoaError, error.code == .fileReadNoSuchFile else { return }
                data = Data()
            }
            // Existing bounded retention: oversized telemetry starts a new tail.
            if data.count > maxBytes { data = Data() }
            if !data.isEmpty && data.last != 10 { data.append(10) }
            data.append(contentsOf: s.utf8)
            writeAtomic(data, to: target)
        }
    }

    private static func object(_ line: String) -> [String: Any]? {
        (try? JSONSerialization.jsonObject(with: Data(line.utf8))) as? [String: Any]
    }

    private static func writeAtomic(_ data: Data, to target: URL) {
        try? data.write(to: target, options: [.atomic])
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
    }

    /// Same .lck/flock convention as Go store.AppendLineCapped. A telemetry
    /// write must never block the GUI or proceed unlocked during contention.
    private static func withWriteLock(_ body: (URL) -> Void) {
        guard writerLock.try() else { return }
        defer { writerLock.unlock() }
        let fm = FileManager.default
        let target = url
        do { try fm.createDirectory(at: target.deletingLastPathComponent(), withIntermediateDirectories: true) }
        catch { return }
        let fd = Darwin.open(target.path + ".lck", O_CREAT | O_RDWR, 0o600)
        guard fd >= 0 else { return }
        defer { Darwin.close(fd) }
        guard flock(fd, LOCK_EX | LOCK_NB) == 0 else { return }
        defer { _ = flock(fd, LOCK_UN) }
        body(target)
    }
}
