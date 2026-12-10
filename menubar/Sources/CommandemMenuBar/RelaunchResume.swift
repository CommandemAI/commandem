import Foundation

/// "Resume interrupted chats after relaunch" (owner decision 2026-11-17): default on. Stored additively;
/// the older `commandem.fullAutoRestartMode` is not read for this decision.
enum RelaunchResumePrefs {
    static let key = "commandem.resumeInterruptedAfterRelaunch"
    /// Tests shorten the window; production is always 10 seconds.
    nonisolated(unsafe) static var undoSecondsForTesting: TimeInterval?
    static var undoSeconds: TimeInterval { undoSecondsForTesting ?? 10 }
    static func enabled(_ defaults: UserDefaults) -> Bool {
        defaults.object(forKey: key) as? Bool ?? true
    }
}

/// What is known about one chat whose turn may have been cut off by a relaunch.
struct RelaunchResumeFacts: Equatable {
    /// A turn was running when the relaunch was admitted (recorded then, not guessed after).
    var interrupted = false
    var enabled = true
    var quotaHold = false
    var privacyReview = false
    var pendingApproval = false
    /// The owner sent something after the app came back.
    var ownerSentSinceRestart = false
    /// This interrupted turn was already resumed (or offered and answered) once.
    var alreadyResumed = false
}

enum RelaunchResumeSkip: String, Equatable {
    case notInterrupted, alreadyResumed, ownerSent, quotaHold, privacyReview, pendingApproval
}

enum RelaunchResumeDecision: Equatable {
    case none(RelaunchResumeSkip)
    /// Send the automatic note after the undo window.
    case autoSend
    /// The setting is off: show a one-tap Continue instead.
    case offerContinue
}

enum RelaunchResumePolicy {
    /// First match wins; every "never" applies to the manual offer as well as the automatic send.
    static func decide(_ facts: RelaunchResumeFacts) -> RelaunchResumeDecision {
        if !facts.interrupted { return .none(.notInterrupted) }
        if facts.alreadyResumed { return .none(.alreadyResumed) }
        if facts.ownerSentSinceRestart { return .none(.ownerSent) }
        if facts.quotaHold { return .none(.quotaHold) }
        if facts.privacyReview { return .none(.privacyReview) }
        if facts.pendingApproval { return .none(.pendingApproval) }
        return facts.enabled ? .autoSend : .offerContinue
    }
}

/// The ~10 second undo window for the automatic note.
struct RelaunchResumeCountdown: Equatable {
    enum State: Equatable { case pending, cancelled, sent }
    enum UndoOutcome: Equatable { case cancelled, offerStop, nothingToUndo }
    enum FireOutcome: Equatable { case send, skip, notYet }
    let startedAt: Date
    let window: TimeInterval
    private(set) var state: State = .pending
    var deadline: Date { startedAt.addingTimeInterval(window) }

    init(startedAt: Date, window: TimeInterval = RelaunchResumePrefs.undoSeconds) {
        self.startedAt = startedAt
        self.window = window
    }

    mutating func undo(now: Date) -> UndoOutcome {
        switch state {
        case .pending:
            state = .cancelled
            return .cancelled
        case .sent: return .offerStop
        case .cancelled: return .nothingToUndo
        }
    }

    /// Called when the window ends: rechecks every rule against the facts as they are now.
    mutating func fire(now: Date, facts: RelaunchResumeFacts) -> FireOutcome {
        guard state == .pending, now >= deadline else { return state == .cancelled ? .skip : .notYet }
        var current = facts
        current.enabled = true // the setting was honored when the window opened
        if RelaunchResumePolicy.decide(current) == .autoSend {
            state = .sent
            return .send
        }
        state = .cancelled
        return .skip
    }
}

/// A plain line for a tab that could not reattach, instead of an empty tab.
enum RelaunchReattachFailure {
    struct Line: Equatable { let text: String; let offersReopen: Bool }
    static func line(forSkipReason reason: String) -> Line? {
        switch reason {
        case "project_or_tab_closed", "existing_process_preserved", "global_stop_pending_discarded",
             "attempt_cancelled_teardown_owns_disposition", "readiness_wait_cancelled":
            return nil // closed on purpose, already running, or a teardown that owns what happens next
        case "settings_privacy_or_account_changed":
            return line("could not reconnect because its privacy, account or settings changed since the last run.")
        case "account_changed":
            return line("was last used on a different account. Continue to start it on the new account.")
        case "agent_changed":
            return line("could not reconnect because its agent changed since the last run.")
        case "pick_changed":
            return line("could not reconnect because a new conversation is selected.")
        case "profile_missing":
            return line("could not reconnect because its account is no longer set up.")
        case "privacy_changed":
            return line("could not reconnect because its privacy setting changed since the last run.")
        case "chat_state_missing", "chat_missing":
            return line("could not reconnect because its saved tab state is gone.")
        case "policy_or_ambiguous_identity_refused_record_retired":
            return line("could not reconnect because its saved record was ambiguous or no longer allowed.")
        case "prestart_state_changed":
            return line("changed while the app was starting, so it was not reconnected.")
        case "exact_saved_session_missing":
            return line("has no exact saved conversation to reconnect to.")
        case "saved_session_selection_mismatch":
            return line("has a different conversation selected than the one that was running.")
        case "saved_history_scope_refused_record_retired":
            return line("could not confirm its saved history belongs to this chat.")
        case "process_exited_before_ready":
            return line("stopped before it finished reconnecting.")
        case "exact_session_not_confirmed", "native_session_unconfirmed_no_message":
            return line("reconnected, but the provider did not confirm the previous conversation.")
        case "started_state_changed":
            return line("changed while it was reconnecting.")
        case "readiness_timeout":
            return line("took too long to reconnect.")
        default:
            return line("could not be reconnected after the restart.")
        }
    }
    private static func line(_ tail: String) -> Line {
        Line(text: "This chat " + tail, offersReopen: true)
    }
}

/// What the chat's notice strip shows about a relaunch (one at a time).
enum RelaunchResumeBanner: Equatable {
    /// The automatic note will be sent at `deadline` unless undone.
    case pending(deadline: Date)
    /// The automatic note was sent; the only action is Stop.
    case sent
    /// The setting is off: one-tap Continue for a cut-off turn.
    case manualOffer
    /// The tab could not reattach: a plain line and a Reopen button.
    case reattachFailed(String)
    /// The tab is waiting its turn to reconnect (or reconnecting): shown instead of any setup card.
    case reconnecting(since: Date)
}
