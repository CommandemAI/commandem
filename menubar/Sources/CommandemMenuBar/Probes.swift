import Foundation

// Probes (Mission 1142): Commandem's name for the things it does on its own to keep a chat moving. One
// instance is "a probe". Existing behaviors (continue after a restart, stuck-turn recovery, the limit-reset
// resume) are branded here and joined by two new kinds (idle nudge, transient-error retry). This file is
// pure: kinds, vocabulary, settings resolution, the transient-error classifier, backoff, the per-chat cap
// ledger and the one policy every probe passes before it acts. No chat, no UI, no sends.
//
// Design for the last kind, scheduled check-ins (not built yet): a cron-style prompt into a live chat.
// Data: `commandem.probes.schedules` = [{id, chat storage key, cron or "every Nm", prompt, enabled,
// lastFiredAt}] in the app preferences, one record per check-in. Verb: `commandem probe add|ls|rm
// <pattern> --every 30m --prompt "..."` (dispatch-shaped: acts on invocation, takes --dry-run). A check-in
// is a probe like the others: it passes ProbePolicy (never into a pending approval, an owner Stop, a busy
// turn, or past the hourly cap), is logged to chat_events.log and shows one line with Undo.

enum ProbeKind: String, CaseIterable, Equatable {
    case restartContinue = "restart_continue"
    case stuckTurn = "stuck_turn"
    case idleNudge = "idle_nudge"
    case limitReset = "limit_reset"
    case transientRetry = "transient_retry"

    /// A short noun phrase for lines and settings ("idle nudge").
    var label: String {
        switch self {
        case .restartContinue: return "restart continue"
        case .stuckTurn: return "stuck-turn recovery"
        case .idleNudge: return "idle nudge"
        case .limitReset: return "limit-reset continue"
        case .transientRetry: return "error retry"
        }
    }
}

/// The feature word and its counted forms. The forms come from contract/vocab.json (`probe_noun`), asserted by
/// tests on both sides, so no client prints "1 probes".
enum ProbeVocab {
    static let feature = "Probes"
    static let singular = "probe"
    static let plural = "probes"
    static func count(_ n: Int) -> String { "\(n) " + (n == 1 ? singular : plural) }
}

enum ProbePrefs {
    static let enabledKey = "commandem.probes.enabled"
    static let maxPerHourKey = "commandem.probes.maxPerHour"
    static let defaultMaxPerHour = 6

    /// Restart-continue and the idle nudge are the existing settings, presented here (state files evolve
    /// additively, so their keys are unchanged); the other kinds are new keys.
    static func kindKey(_ kind: ProbeKind) -> String {
        switch kind {
        case .restartContinue: return RelaunchResumePrefs.key
        case .idleNudge: return ChatAutoContinuePrefs.defaultOnKey
        default: return "commandem.probes.kind.\(kind.rawValue)"
        }
    }
    private static func chatKey(_ key: String) -> String { "commandem.probes.chat.\(key)" }

    /// Probes are on by default (owner: autonomy first).
    static func masterEnabled(_ d: UserDefaults) -> Bool { d.object(forKey: enabledKey) as? Bool ?? true }
    static func kindEnabled(_ kind: ProbeKind, _ d: UserDefaults) -> Bool { d.object(forKey: kindKey(kind)) as? Bool ?? true }

    enum ChatOverride: String { case on, off }
    static func chatOverride(_ key: String?, _ d: UserDefaults) -> ChatOverride? {
        guard let key, !key.isEmpty else { return nil }
        return d.string(forKey: chatKey(key)).flatMap(ChatOverride.init(rawValue:))
    }
    static func setChatOverride(_ value: ChatOverride?, for key: String, _ d: UserDefaults) {
        if let value { d.set(value.rawValue, forKey: chatKey(key)) } else { d.removeObject(forKey: chatKey(key)) }
    }

    /// A per-chat override wins in both directions. `kindBase` lets a caller that already holds the older
    /// restart setting pass it in.
    static func enabled(_ kind: ProbeKind, chatKey: String?, _ d: UserDefaults, kindBase: Bool? = nil) -> Bool {
        switch chatOverride(chatKey, d) {
        case .off: return false
        case .on: return true
        case nil: return masterEnabled(d) && (kindBase ?? kindEnabled(kind, d))
        }
    }
    /// Whether any kind is on for this chat (the badge).
    static func anyEnabled(chatKey: String?, _ d: UserDefaults) -> Bool {
        ProbeKind.allCases.contains { enabled($0, chatKey: chatKey, d) }
    }

    static func maxPerHour(_ d: UserDefaults) -> Int {
        let v = d.object(forKey: maxPerHourKey) as? Int ?? defaultMaxPerHour
        return v > 0 ? v : defaultMaxPerHour
    }
}

/// Which provider or network errors are worth one more try. Deliberately narrow: auth, policy, context and
/// limit errors have their own handling and retrying them cannot help.
enum ProbeTransient {
    private static let never = ["unauthorized", "401", "403", "invalid api key", "invalid_api_key", "login", "permission",
                                "usage policy", "prompt is too long", "not recognized", "invalid model"]
    private static let transient = ["overloaded", "529", "503", "502", "504", "internal server error", "api_error",
                                    "service unavailable", "bad gateway", "gateway timeout", "temporarily unavailable",
                                    "timed out", "timeout", "econnreset", "connection reset", "connection lost",
                                    "network connection", "network error", "could not connect", "try again"]
    static func isTransient(_ raw: String) -> Bool {
        if ChatCapacityError.kind(raw) != nil || ChatCapacityError.isContextOverflow(raw)
            || ChatCapacityError.isModelCapacity(raw) { return false }
        let lower = raw.lowercased()
        if never.contains(where: lower.contains) { return false }
        return transient.contains(where: lower.contains)
    }
}

enum ProbeBackoff {
    static let maxAttempts = 3
    /// Seconds to wait before attempt 1, 2, 3. The wait is also the undo window.
    static let delays: [TimeInterval] = [15, 45, 120]
    static func delay(attempt: Int) -> TimeInterval { delays[min(max(attempt, 1), delays.count) - 1] }
}

/// What a probe saw about its chat when it asked to act.
struct ProbeFacts: Equatable {
    var enabled = true
    var busy = false
    /// The turn it would continue already finished (the agent said it was done, or it ended cleanly).
    var turnFinished = false
    var approvalPending = false
    /// The owner pressed Stop on this turn.
    var ownerStopped = false
    var quotaHold = false
    var privacyReview = false
    var killSwitch = false
    /// The owner sent something after the condition began.
    var ownerSentSince = false
    var probesInLastHour = 0
    var maxPerHour = ProbePrefs.defaultMaxPerHour
    /// For retries: the attempt this would be (1-based).
    var attempt = 1
}

enum ProbeSkip: String, Equatable {
    case disabled, busy, turnFinished = "turn_finished", approvalPending = "approval_pending",
         ownerStopped = "owner_stopped", quotaHold = "quota_hold", privacyReview = "privacy_review",
         killSwitch = "kill_switch", ownerSent = "owner_sent", capReached = "cap_reached",
         retriesExhausted = "retries_exhausted"
}

enum ProbeDecision: Equatable {
    case fire
    case skip(ProbeSkip)
}

enum ProbePolicy {
    /// First "never" wins. Every probe kind passes the same rules.
    static func decide(_ kind: ProbeKind, _ f: ProbeFacts) -> ProbeDecision {
        if !f.enabled { return .skip(.disabled) }
        if f.killSwitch { return .skip(.killSwitch) }
        if f.ownerStopped { return .skip(.ownerStopped) }
        if f.approvalPending { return .skip(.approvalPending) }
        if f.turnFinished { return .skip(.turnFinished) }
        if f.busy { return .skip(.busy) }
        if f.ownerSentSince { return .skip(.ownerSent) }
        if f.quotaHold { return .skip(.quotaHold) }
        if f.privacyReview { return .skip(.privacyReview) }
        if kind == .transientRetry, f.attempt > ProbeBackoff.maxAttempts { return .skip(.retriesExhausted) }
        if f.probesInLastHour >= f.maxPerHour { return .skip(.capReached) }
        return .fire
    }
}

/// Per-chat memory of what probes did lately: the hourly cap and the retry episode.
struct ProbeLedger: Equatable {
    private(set) var sentAt: [Date] = []
    private(set) var retryAttempts = 0

    func inLastHour(now: Date) -> Int { sentAt.filter { now.timeIntervalSince($0) < 3600 }.count }
    mutating func recordSent(now: Date) {
        sentAt = sentAt.filter { now.timeIntervalSince($0) < 3600 } + [now]
    }
    mutating func nextRetryAttempt() -> Int { retryAttempts += 1; return retryAttempts }
    mutating func resetRetryEpisode() { retryAttempts = 0 }
}

/// What the chat shows for the probe in flight: one line, with Undo while it can still be undone.
struct ProbeNotice: Equatable {
    enum State: Equatable {
        case pending(deadline: Date)
        case sent
        /// Informational: no send happened (a recovery, or a probe that stopped).
        case done
        case gaveUp
    }
    let id = UUID()
    var kind: ProbeKind
    var state: State
    var attempt = 1

    var canUndo: Bool {
        switch state {
        case .pending, .sent: return kind != .stuckTurn
        case .done, .gaveUp: return false
        }
    }

    /// Plain words, no em-dashes. `now` is only used for the countdown.
    func line(now: Date) -> String {
        switch (kind, state) {
        case (_, .pending(let deadline)):
            let left = max(0, Int(deadline.timeIntervalSince(now).rounded(.up)))
            switch kind {
            case .idleNudge: return "Probe: nudging this quiet chat to continue in \(left) s."
            case .transientRetry: return "Probe: the last reply hit a temporary error. Retrying in \(left) s (try \(attempt) of \(ProbeBackoff.maxAttempts))."
            case .limitReset: return "Probe: the limit reset. Continuing in \(left) s."
            case .restartContinue: return "Probe: continuing where it left off in \(left) s."
            case .stuckTurn: return "Probe: checking a turn that looks stuck."
            }
        case (.idleNudge, .sent): return "Probe: nudged this quiet chat to continue."
        case (.transientRetry, .sent): return "Probe: retried after a temporary error (try \(attempt) of \(ProbeBackoff.maxAttempts))."
        case (.limitReset, .sent): return "Probe: continued after the limit reset."
        case (.restartContinue, .sent): return "Probe: continued after the app restarted."
        case (.stuckTurn, _): return "Probe: recovered a finished turn that looked stuck."
        case (_, .done): return "Probe: done."
        case (_, .gaveUp):
            return kind == .transientRetry
                ? "Probe: gave up after \(ProbeVocab.count(ProbeBackoff.maxAttempts)) at an error that keeps coming back. This chat needs you."
                : "Probe: gave up. This chat needs you."
        }
    }
}
