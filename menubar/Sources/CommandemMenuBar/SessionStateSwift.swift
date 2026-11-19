import Foundation

// The Swift twin of internal/rules.SessionState + internal/continuation.HaltReason.
//
// Trigger (2026-09-23 audit, docs/design-stuck-aware-auto-continue.md): GUI
// auto-continue was a TIMER on turn completion, not a response to a detected
// state, so it nudged sessions that were working, sessions that were done, and
// sessions that needed the user -- and no outcome was recorded, so nobody could
// say which. Mechanism: the classifier that decides what a tail MEANS lived in
// two places (Go's HaltReason, Swift's autoContinueHaltReason) with no shared
// contract. This file is the shared half: one classifier family, pinned by
// contract/continuation_corpus.json, asserted by BOTH languages.

/// Why an auto-continue loop should STOP at this tail, or nil for an ordinary
/// mid-task statement it may continue from. Byte-parity with Go's
/// continuation.HaltReason -- the corpus test asserts they agree case for case.
enum ContinuationHalt: String {
    case options = "options"
    case donePhrase = "done_phrase"
    case awaitingDecision = "awaiting_decision"

    /// donePhrases / decisionPhrases are ported VERBATIM from
    /// internal/continuation/halt.go. Every entry must be a phrase that cannot
    /// plausibly appear mid-task: halting a loop that should have continued is
    /// also a failure, so "complete" alone is deliberately not a trigger.
    private static let donePhrases = [
        "no next action", "no action to take", "nothing further",
        "nothing is outstanding", "nothing outstanding", "nothing to continue",
        "nothing left to do", "further action would be padding",
        "it will keep getting this answer", "there is nothing else to do",
        "no remaining work", "no further work", "nothing remains",
    ]
    private static let decisionPhrases = [
        "let me know", "would you like", "do you want me to",
        "which would you prefer", "your call", "waiting for your",
        "waiting on your", "tell me which", "confirm before i",
        "shall i proceed", "need your decision", "how would you like",
    ]

    /// classify names why the loop should halt at `tail`, or nil.
    ///
    /// Order is Go parity: the options fence outranks a done phrase, which
    /// outranks a bare question. An empty tail is nil -- absence of evidence is
    /// not a halt, and every caller gates on its own inputs before acting.
    static func classify(_ tail: String) -> ContinuationHalt? {
        let raw = tail.trimmingCharacters(in: .whitespacesAndNewlines)
        if raw.isEmpty { return nil }
        if raw.contains("```options") || InferredOptionChips.infer(raw, role: "assistant") != nil { return .options }
        let low = raw.lowercased()
        if donePhrases.contains(where: low.contains) { return .donePhrase }
        if decisionPhrases.contains(where: low.contains) || endsWithQuestion(raw) {
            return .awaitingDecision
        }
        return nil
    }

    /// The LAST non-empty line is the agent's parting move; an earlier
    /// rhetorical "why is this slow?" inside narration is not a hand-back, so
    /// whole-tail matching would false-positive.
    private static func endsWithQuestion(_ raw: String) -> Bool {
        for line in raw.split(separator: "\n", omittingEmptySubsequences: false).reversed() {
            let l = line.trimmingCharacters(in: .whitespaces)
            if l.isEmpty { continue }
            if l == "```" || l == "-" || l == "*" { continue }
            return l.hasSuffix("?")
        }
        return false
    }
}

/// The three session states, mirroring internal/rules' constants. They answer
/// ONE question: does this session need something to happen, and from whom?
enum SessionStateSwift: String {
    case waitingOnAgent = "waiting_on_agent"
    case idleAfterReply = "idle_after_reply"
    case parked = "parked"

    /// The corpus labels a TAIL only (it has no timing or role), so this is the
    /// tail half of the state: what the agent's parting words mean when the
    /// agent spoke last. The GUI adds the timing + liveness gates on top.
    ///
    /// Corpus mapping, pinned by ContinuationPromptTests:
    ///   options / awaiting_decision -> "waiting_on_user"
    ///   done_phrase                 -> "done"
    ///   no halt                     -> "idle_after_reply"
    static func corpusLabel(forTail tail: String) -> String {
        switch ContinuationHalt.classify(tail) {
        case .options, .awaitingDecision: return "waiting_on_user"
        case .donePhrase: return "done"
        case nil: return "idle_after_reply"
        }
    }

    /// state is the pure GUI-side twin of rules.SessionState for the session
    /// this app OWNS. Every input is passed in so the three arms are testable
    /// without a live chat.
    ///
    /// - agentSpokeLast: the proxy finished the agent's turn (nothing in flight).
    /// - idle: seconds since that turn ended.
    /// - window: the idle threshold, max(autoContinueDelaySec, MinStallWindow/2).
    static func state(tail: String, goal: String, agentSpokeLast: Bool,
                      busy: Bool, idle: TimeInterval, window: TimeInterval) -> SessionStateSwift {
        // A live turn is making progress; nothing is stuck.
        if busy { return .parked }
        // The app owns this chat, so "you spoke last and nothing came back" is
        // the proxy still working -- busy covers it. Absent that, the agent must
        // have spoken last for there to be anything to continue FROM.
        if !agentSpokeLast { return .parked }
        // Absent evidence, not weak evidence: nothing to continue toward, or
        // nothing to read.
        if goal.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return .parked }
        if tail.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return .parked }
        // The parting words must be neither a hand-back nor a declaration that
        // nothing remains.
        if ContinuationHalt.classify(tail) != nil { return .parked }
        if idle < window { return .parked }
        return .idleAfterReply
    }

    /// The GUI idle window: never the old fixed timer alone. A fast model's
    /// silence after finishing a step is suspicious sooner than a deep one's,
    /// so the tiered floor (MinStallWindow/2) participates.
    /// MinStallWindow is rules.MinStallWindow() -- stallWindow()/2, i.e. 15
    /// minutes at the 30-minute default (POLARIS_STALL_WINDOW tunes the base).
    static let minStallWindowSec: TimeInterval = 15 * 60
    /// Test seam for the your-day flows only (they cannot wait minutes): when this preference is set the idle
    /// window is exactly that many seconds. Never set in production.
    static let idleWindowTestKey = "commandem.chat.autoContinueIdleWindowTestSec"
    static func idleWindow(autoContinueDelaySec: Double) -> TimeInterval {
        if let t = TestPrefsOverride.defaults.object(forKey: idleWindowTestKey) as? Double, t > 0 { return t }
        return max(autoContinueDelaySec, minStallWindowSec / 2)
    }
}
