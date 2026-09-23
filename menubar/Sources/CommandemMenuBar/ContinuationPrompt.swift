import Foundation

// ContinuationPrompt composes the auto-continue message from CONVERSATION
// STATE instead of a constant. The static "Please continue where you left
// off" burned turns whenever the agent had nothing actionable -- it re-poked
// an idle agent with zero direction (a failure mode dogfooded first-hand:
// generic auto-prompts landing on a finished task produce "I'm not blocked,
// give me direction" turns). A composed prompt gives the agent its goal back
// and tells it what KIND of continuing the transcript tail calls for.
//
// Deterministic by design (string heuristics, no model call, zero latency,
// zero quota) -- per the scored-evals doctrine the classification ships with
// a labeled corpus test (ContinuationPromptTests). A local-model-generated
// tier can layer on later via the suggest machinery (free-only routing);
// this composer is the floor it would fall back to.
enum ContinuationPrompt {

    enum Kind: String {
        case fixFailure = "fix failure"
        case nextStep = "next step"
        case verifyDone = "verify + close"
        case general = "continue"
    }

    // The shared tail clause: never fabricate decisions (the nudge doctrine).
    private static let blockedClause =
        "If you are blocked on a decision only I can make, say concisely what " +
        "you need rather than guessing -- otherwise do not wait."

    // The honest-failure affordance (the study cluster 1: a bare goal elicits
    // reward hacking ~93%, an explicit honest-failure affordance drives it ~0%).
    // Kept byte-identical to the Go twin (internal/continuation).
    private static let honestClause =
        " If the task cannot be completed correctly -- the spec is contradictory " +
        "or impossible, or you cannot solve it honestly -- say so plainly and stop, " +
        "rather than forcing a check to pass or faking success."

    /// compose builds the continuation from the standing goal (the last real
    /// user message) and the agent's last reply.
    static func compose(goal: String?, lastAssistant: String?) -> (kind: Kind, text: String) {
        let tail = tailWindow(lastAssistant ?? "")
        let kind = classify(tail: tail)
        return (kind, composeKind(kind, goal: goal))
    }

    /// composeKind renders the text for a GIVEN kind. Split out so the consult
    /// decider (AutoContinueConsult) can send a PICKED template byte-for-byte
    /// -- the LF-2x2 invariant is that a model may choose the continuation,
    /// never write it, and sharing this function makes that structural rather
    /// than a review promise.
    static func composeKind(_ kind: Kind, goal: String?) -> String {
        let goalLine: String = {
            guard let g = goal?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !g.isEmpty else { return "" }
            return "The standing request: \"\(clip(g, 220))\". "
        }()

        switch kind {
        case .fixFailure:
            return goalLine +
                "Something failed in your last turn. Diagnose and FIX the failure above " +
                "before anything else, re-run the failing check to prove it, then continue. " +
                blockedClause + honestClause
        case .nextStep:
            return goalLine +
                "Proceed with the next step from the plan you outlined. Work it to " +
                "completion, verify it, then continue to the following step. " +
                blockedClause + honestClause
        case .verifyDone:
            return goalLine +
                "You indicated the work is complete. VERIFY it end to end -- run the " +
                "relevant checks/tests and exercise what you built -- fix anything that " +
                "surfaces, and give a final summary. If everything genuinely passes, " +
                "say so plainly and stop. " + blockedClause + honestClause
        case .general:
            return goalLine +
                "Pick the next concrete action toward that and do it now. " + blockedClause + honestClause
        }
    }

    // classify reads only the TAIL of the last reply (the last ~600 chars):
    // that's where an agent states its status; matching the whole message
    // false-positives on narration ("fixed the earlier error...").
    static func classify(tail: String) -> Kind {
        let t = tail.lowercased()

        // Failure: explicit failing-state language, guarded against the
        // resolved forms ("fixed the failing test", "no longer fails").
        let failureMarkers = ["tests fail", "test fails", "build fails", "build failed",
                              "compilation failed", "does not compile", "doesn't compile",
                              "still failing", "--- fail", "exit code 1", "cannot proceed because"]
        let resolvedMarkers = ["fixed", "now passes", "now pass", "all green",
                               "no longer fail", "resolved"]
        if failureMarkers.contains(where: t.contains),
           !resolvedMarkers.contains(where: t.contains) {
            return .fixFailure
        }

        // Completion claim: the agent says it's done -- continuing blindly
        // just re-pokes it; ask for verification + closure instead.
        let doneMarkers = ["all done", "work is complete", "everything is complete",
                           "task is complete", "shipped and", "nothing pending",
                           "nothing left", "all tests pass", "all checks pass",
                           "everything now passes", "everything passes", "all green",
                           "fully implemented",
                           "that completes", "this completes", "is now complete"]
        if doneMarkers.contains(where: t.contains) {
            return .verifyDone
        }

        // A stated plan / next steps: numbered list or step language in the tail.
        let planMarkers = ["next step", "next steps", "remaining:", "then i'll",
                           "then i will", "- [ ]", "todo:", "steps:", "plan:"]
        let numberedList = t.range(of: #"(?m)^\s*[1-9][.)]\s"#,
                                   options: .regularExpression) != nil
        if numberedList || planMarkers.contains(where: t.contains) {
            return .nextStep
        }

        return .general
    }

    /// goalFrom extracts the standing request: the last USER message that is
    /// a real human message (not an auto-continuation, not a system echo).
    static func goalFrom(_ messages: [CommandemChat.ChatMessage]) -> String? {
        for m in messages.reversed() where m.role == "user" {
            let text = m.text
            if text.hasPrefix("⟳") { continue } // an earlier auto-continue marker
            if text.isEmpty { continue }
            return text
        }
        return nil
    }

    static func lastAssistantText(_ messages: [CommandemChat.ChatMessage]) -> String? {
        messages.last(where: { $0.role == "assistant" })?.text
    }

    private static func tailWindow(_ s: String) -> String {
        guard s.count > 600 else { return s }
        return String(s.suffix(600))
    }

    private static func clip(_ s: String, _ n: Int) -> String {
        let one = s.replacingOccurrences(of: "\n", with: " ")
        guard one.count > n else { return one }
        return String(one.prefix(n - 1)) + "…"
    }
}
