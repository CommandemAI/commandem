import Foundation

/// Which vendor family a model id belongs to, and which agents may carry it.
///
/// Trigger (owner 2026-11-27): a Claude tab showed `gemini-4-neon-low` and the
/// banner "is no longer offered". Mechanism class: a tab's model is plain
/// state (`ProjectViewState.chatModel`, a pref, a pane write such as the
/// model-fallback adoption or a Loadout), and nothing checked it against the
/// agent it was about to run under, so an id from another agent's catalogue
/// could be stored, shown and handed to the process.
///
/// This is a pure, catalogue-free check so it is safe in any context (stored
/// reads, a render path, a process spawn). It only rejects ids whose vendor
/// family is unmistakably another agent's; an unrecognized or custom id is
/// kept verbatim, because Claude and local agents accept owner-typed ids.
/// Antigravity serves several vendors' models, so it accepts every family.
enum ChatModelOwnership {
    enum Family: String { case anthropic, google, openai, xai }

    static func family(of model: String) -> Family? {
        let m = model.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !m.isEmpty, m != "default" else { return nil }
        if m.hasPrefix("claude") { return .anthropic }
        for alias in ["opus", "sonnet", "haiku", "fable"] where m == alias || m.hasPrefix(alias + "[")
            || m.hasPrefix(alias + "-") { return .anthropic }
        if m.hasPrefix("gemini") { return .google }
        if m.hasPrefix("grok") { return .xai }
        if m.hasPrefix("gpt") || m.hasPrefix("codex") { return .openai }
        for reasoning in ["o1", "o3", "o4"] where m == reasoning || m.hasPrefix(reasoning + "-") { return .openai }
        return nil
    }

    /// The vendor families an agent's own catalogue can contain, or nil when the
    /// agent is not restricted (multi-vendor and owner-defined agents).
    private static func allowedFamilies(agent: String) -> Set<Family>? {
        switch agent {
        case "claude": return [.anthropic]
        case "codex": return [.openai]
        case "gemini": return [.google]
        case "grok": return [.xai]
        default: return nil
        }
    }

    static func accepts(_ model: String, agent: String) -> Bool {
        guard let allowed = allowedFamilies(agent: agent), let family = family(of: model) else { return true }
        return allowed.contains(family)
    }

    /// The model the agent should actually use: `model` when it belongs, else
    /// the agent's default ("default" means no `--model`).
    static func sanitized(_ model: String, agent: String) -> String {
        accepts(model, agent: agent) ? model : "default"
    }

    // MARK: Diagnostic trace
    //
    // Trigger (coordinator 2026-11-27): the writer that put another agent's
    // model on a Claude tab is unconvicted, so every rejection leaves one
    // content-free line saying which site refused what for whom. The model id
    // itself is never written, only its vendor family. The sink is the app's
    // chat_events.log (ChatTrace), appended on a utility queue so a rejection
    // met while reading prefs for a render never blocks it. Each distinct
    // (site, agent, family, tab) is recorded once per launch, so a render that
    // re-reads the same stored value cannot flood the log.
    private static let traceLock = NSLock()
    private static var traced = Set<String>()
    static var traceSink: (String) -> Void = { line in
        DispatchQueue.global(qos: .utility).async { ChatTrace.note(line) }
    }
    static func resetTraceForTesting() { traceLock.lock(); traced.removeAll(); traceLock.unlock() }

    /// `accepts`, plus the trace line when it refuses. `site` names the writer.
    static func check(_ model: String, agent: String, site: String, key: String,
                      file: String = #fileID, line: Int = #line) -> Bool {
        if accepts(model, agent: agent) { return true }
        let family = family(of: model)?.rawValue ?? "unknown"
        let id = [site, agent, family, key].joined(separator: "|")
        traceLock.lock()
        let first = traced.count < 256 && traced.insert(id).inserted
        traceLock.unlock()
        if first {
            traceSink("MODEL-OWNERSHIP-REJECTED site=\(site) agent=\(agent) family=\(family) "
                      + "key=\(key.debugDescription) caller=\(file):\(line)")
        }
        return false
    }

    /// A pane declined to adopt a fallback model raised by another agent's or
    /// tab's chat. Traced whatever the family, because the refusal itself is the
    /// evidence that the cross-tab path fires.
    static func traceForeignAdoption(model: String, agent: String, key: String,
                                     file: String = #fileID, line: Int = #line) {
        let family = family(of: model)?.rawValue ?? "unknown"
        let id = ["fallback-adoption", agent, family, key].joined(separator: "|")
        traceLock.lock()
        let first = traced.count < 256 && traced.insert(id).inserted
        traceLock.unlock()
        if first {
            traceSink("MODEL-OWNERSHIP-REJECTED site=fallback-adoption agent=\(agent) family=\(family) "
                      + "key=\(key.debugDescription) caller=\(file):\(line)")
        }
    }

    /// One line shown when a stored or requested model was ignored.
    static func notice(rejected model: String, agent: String) -> String {
        "Ignored \(model): it is not a \(ChatAgentPrefs.label(agent)) model. Using \(ChatAgentPrefs.label(agent))'s default."
    }
}
