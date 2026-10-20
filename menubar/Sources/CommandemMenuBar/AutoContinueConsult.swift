import Foundation

// AutoContinueConsult is slice 3 of docs/design-stuck-aware-auto-continue.md:
// the orchestrator may DECIDE whether/how to continue; it never WRITES the
// words sent to the agent.
//
// Why that split is load-bearing (LF-2x2, docs/capstone-results.md): on Sonnet
// the completion WORDING flips false claims 14/15 -> 0/15. A model-generated
// continuation is unmeasured wording on the one model the lever moves. So the
// consult picks among four corpus-pinned templates (or the user's custom text)
// and nothing else -- mission 99 (LLM-composed continuations) stays parked.
//
// Off by default (`commandem.chat.autoContinueConsult`); anything the parser
// cannot read STRICTLY falls back to the deterministic composer.
enum AutoContinueConsult {

    /// The closed answer vocabulary. Anything outside it is `.fallback`.
    enum Decision: Equatable {
        case cont(ContinuationPrompt.Kind)
        case haltDone
        case haltWaiting
        /// Two or three options, rendered as an ```options chip block.
        case escalate([String])
        /// Unparseable: the rule decides, and the outcome line records the
        /// reply's LENGTH only (never its text).
        case fallback(replyLength: Int)

        /// The value written to the outcome line's `decision` field.
        var logName: String {
            switch self {
            case .cont: return "continue"
            case .haltDone: return "halt_done"
            case .haltWaiting: return "halt_waiting"
            case .escalate: return "escalate"
            case .fallback: return "fallback"
            }
        }
    }

    static let prefKey = "commandem.chat.autoContinueConsult"
    static var enabled: Bool { TestPrefsOverride.defaults.bool(forKey: prefKey) }

    /// The tail window the consult is allowed to see. Bounded like the
    /// classifier's own window: a decision needs the parting words, not the
    /// transcript.
    static let tailBudget = 600

    /// parse reads the sidecar reply STRICTLY as one line of the closed
    /// vocabulary. Leading/trailing prose is not tolerated on purpose: a
    /// permissive parser would let generated wording leak into the decision
    /// surface, and a fallback costs one deterministic compose, not a failure.
    static func parse(_ reply: String) -> Decision {
        let trimmed = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        let replyLen = trimmed.count
        // Exactly one non-empty line. A model that explains itself gets the
        // rule, which is the correct outcome, not a degraded one.
        let lines = trimmed.split(separator: "\n").map {
            $0.trimmingCharacters(in: .whitespaces)
        }.filter { !$0.isEmpty }
        guard lines.count == 1, let line = lines.first else {
            return .fallback(replyLength: replyLen)
        }
        let parts = line.split(separator: " ", maxSplits: 1,
                               omittingEmptySubsequences: true).map(String.init)
        guard let verb = parts.first else { return .fallback(replyLength: replyLen) }
        let rest = parts.count > 1 ? parts[1].trimmingCharacters(in: .whitespaces) : ""
        switch verb.uppercased() {
        case "CONTINUE":
            guard let k = kind(fromContract: rest) else {
                return .fallback(replyLength: replyLen)
            }
            return .cont(k)
        case "HALT":
            switch rest.lowercased() {
            case "done": return .haltDone
            case "waiting": return .haltWaiting
            default: return .fallback(replyLength: replyLen)
            }
        case "ESCALATE":
            let opts = rest.split(separator: "|").map {
                $0.trimmingCharacters(in: .whitespaces)
            }.filter { !$0.isEmpty }
            guard opts.count >= 2, opts.count <= 3 else {
                return .fallback(replyLength: replyLen)
            }
            return .escalate(opts)
        default:
            return .fallback(replyLength: replyLen)
        }
    }

    /// kind maps the contract token to the composer's kind. Shares the corpus
    /// vocabulary with contract/continuation_corpus.json, so the consult can
    /// only ever name a template that exists.
    static func kind(fromContract s: String) -> ContinuationPrompt.Kind? {
        switch s.trimmingCharacters(in: .whitespaces).lowercased() {
        case "fix_failure": return .fixFailure
        case "next_step": return .nextStep
        case "verify_done": return .verifyDone
        case "general": return .general
        default: return nil
        }
    }

    /// contractToken is the inverse -- the corpus/log spelling of a kind.
    static func contractToken(_ k: ContinuationPrompt.Kind) -> String {
        switch k {
        case .fixFailure: return "fix_failure"
        case .nextStep: return "next_step"
        case .verifyDone: return "verify_done"
        case .general: return "general"
        }
    }

    /// composeFor returns the EXACT text a decided kind sends. The consult may
    /// pick; the bytes are always ContinuationPrompt's, so the corpus-pinned
    /// wording invariant holds by construction rather than by review.
    static func composeFor(kind: ContinuationPrompt.Kind, goal: String?) -> String {
        ContinuationPrompt.composeKind(kind, goal: goal)
    }

    /// prompt builds the sidecar question. Fixed shape, closed vocabulary
    /// spelled out, no room for the model to invent a channel.
    static func prompt(goal: String, tail: String, turnDidWorkBefore: Bool,
                       lastOutcome: String?) -> String {
        var s = "You are deciding whether an idle coding session should be nudged.\n"
        s += "Standing goal: \(clip(goal, 400))\n"
        s += "Agent's last words: \(clip(tail, tailBudget))\n"
        s += "Its previous turn made tool calls: \(turnDidWorkBefore ? "yes" : "no")\n"
        if let lastOutcome, !lastOutcome.isEmpty {
            s += "Last recorded continuation outcome: \(clip(lastOutcome, 400))\n"
        }
        s += """

        Answer with EXACTLY ONE line, nothing else, from this vocabulary:
        CONTINUE fix_failure|next_step|verify_done|general
        HALT done
        HALT waiting
        ESCALATE <option> | <option> [| <option>]
        """
        return s
    }

    /// escalateBlock renders the options as the chip fence the chat already
    /// parses, so an escalation is tappable rather than prose.
    static func escalateBlock(_ options: [String]) -> String {
        "```options\n" + options.joined(separator: "\n") + "\n```"
    }

    /// dryTwice: independent of consult, two consecutive continuations whose
    /// NEXT turn made zero tool calls means the nudge is not un-sticking
    /// anything -- it is buying the same answer twice. Halt and escalate.
    static func dryTwice(recentNextTurnToolUses: [Int]) -> Bool {
        let last = recentNextTurnToolUses.suffix(2)
        return last.count == 2 && last.allSatisfy { $0 == 0 }
    }

    static let dryTwiceHaltReason = "dry_twice"

    private static func clip(_ s: String, _ n: Int) -> String {
        let one = s.replacingOccurrences(of: "\n", with: " ")
        guard one.count > n else { return one }
        return String(one.prefix(n - 1)) + "…"
    }
}
