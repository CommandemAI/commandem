import Foundation

// CommanderSummon: address the fleet super-agent (Commander, the unified
// identity + orchestrator -- .claude/agents/commander.md) from the composer by
// NAME, either typed as `@Commander ...` or spoken as "Commander, ..." (voice
// dictation lands in the same draft, so both paths flow through here).
//
// On a summon the composer keeps showing what the human typed/said, but the
// WIRE prompt is rewritten to delegate to the orchestrator subagent via claude's
// documented natural-language delegation ("Use the <name> subagent to ..."):
// the chat proxy is a raw claude session with no subagent awareness of its own,
// so delegation is claude's contract (the same trust the proxy already places in
// claude's stream-json), not something Commandem enforces. This type is the
// PURE, deterministic core -- detection + the prompt transform -- unit-tested so
// the routing behavior is convicted without a live model call.
enum CommanderSummon {
    /// The subagent slug for a display name: lowercase, non-alphanumerics -> a
    /// single dash, trimmed. Mirrors the Go normalizeAgentName so "Commander"
    /// resolves to the `commander` subagent's `name:` field.
    static func slug(_ name: String) -> String {
        var out = ""
        var lastDash = true // leading dashes are trimmed
        for ch in name.lowercased() {
            if ch.isLetter || ch.isNumber {
                out.append(ch); lastDash = false
            } else if !lastDash {
                out.append("-"); lastDash = true
            }
        }
        while out.hasSuffix("-") { out.removeLast() }
        return out
    }

    /// If `raw` ADDRESSES the agent by name at the very start, return the task
    /// (the remainder), else nil. Two forms, both leading-only so a mere mid-
    /// sentence mention of the name is never a summon:
    ///   - typed:  "@Commander <task>"   (case-insensitive, the @ is required)
    ///   - spoken: "Commander, <task>" / "Commander: <task>" / "Commander <task>"
    /// A bare address with no task (e.g. "@Commander") returns nil -- there is
    /// nothing to delegate, so it sends as an ordinary message.
    static func parse(_ raw: String, agentName: String) -> String? {
        if let task = parseExact(raw, agentName: agentName) { return task }
        // The owner-facing name is Admiral; `@admiral` and the older `@commander` are aliases for the
        // same super-agent whatever name is configured.
        for alias in aliases where alias.lowercased() != agentName.lowercased() {
            if let task = parseExact(raw, agentName: alias) { return task }
        }
        return nil
    }

    /// Extra names that summon the same agent (the configured name, Commander by default, always works too; the
    /// delegation target stays the `commander` subagent).
    static let aliases = ["Admiral", "Commander"]

    /// The ONE persona definition behind the Admiral chat, an in-place summon and the `commander`
    /// sub-agent alias (.claude/agents/admiral.md).
    static let personaSlug = "admiral"

    /// True for the two names of the fleet orchestrator: Admiral, and its older name Commander.
    static func isOrchestratorName(_ name: String) -> Bool {
        let n = slug(name)
        return n == "admiral" || n == "commander"
    }

    /// The sub-agent a name delegates to: Admiral and Commander share the one persona; a name the
    /// owner chose keeps its own slug (the renamed agent file).
    static func target(forName name: String) -> String {
        isOrchestratorName(name) ? personaSlug : slug(name)
    }

    private static func parseExact(_ raw: String, agentName: String) -> String? {
        let name = agentName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty else { return nil }
        let text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }

        // Typed form: a literal leading "@name" (case-insensitive).
        if text.hasPrefix("@") {
            let afterAt = String(text.dropFirst())
            if let task = strippedTask(afterAt, name: name) { return task }
            return nil
        }
        // Spoken form: leading "name" only when followed by a separator, so
        // "Commander status" summons but "Commanders are great" does not.
        return strippedTask(text, name: name, spoken: true)
    }

    /// If `s` starts with `name` (case-insensitive) followed by an acceptable
    /// separator, return the trimmed remainder if non-empty. In spoken mode the
    /// separator must be a comma/colon/whitespace (never end-of-string, so a
    /// bare name isn't a task); in typed mode a following space is enough.
    private static func strippedTask(_ s: String, name: String, spoken: Bool = false) -> String? {
        guard s.lowercased().hasPrefix(name.lowercased()) else { return nil }
        let rest = String(s.dropFirst(name.count))
        guard let first = rest.first else { return nil } // bare name -> no task
        // The character right after the name must be a boundary, else this is a
        // longer word that merely starts with the name ("Commanders"). `spoken`
        // is accepted for call-site symmetry; the boundary rule is the same.
        _ = spoken
        guard first == "," || first == ":" || first.isWhitespace else { return nil }
        let task = rest.drop(while: { $0 == "," || $0 == ":" || $0.isWhitespace })
        let trimmed = task.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }

    /// The wire prompt that delegates a task to the orchestrator subagent, using
    /// claude's documented delegation trigger. The displayed user bubble keeps
    /// the raw text; only the bytes sent to claude carry this.
    static func delegationPrompt(task: String, agentName: String) -> String {
        // A slash command ("/compact") is the provider's own command: bare, never wrapped.
        if task.hasPrefix("/") { return task }
        return "Use the \(target(forName: agentName)) subagent to handle this request:\n\n\(task)"
    }

    /// The bytes sent to claude for a message the composer is sending: the
    /// summon delegation when `typed` names the agent, else `typed` itself.
    /// One path for the composer and the Admiral relay, so a rule here holds
    /// for both.
    /// In the Admiral's own chat (`inAdmiralTab`) the session already runs as
    /// the Admiral persona, so the task goes bare: a delegation lead there
    /// made the model address the Admiral as a third party.
    static func outgoing(typed: String, agentName: String, inAdmiralTab: Bool = false) -> String {
        if let task = parse(typed, agentName: agentName) {
            return inAdmiralTab ? task : delegationPrompt(task: task, agentName: agentName)
        }
        return typed
    }
}
