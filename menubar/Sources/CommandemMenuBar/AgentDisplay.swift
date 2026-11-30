import Foundation

/// Display names and one-line summaries for the built-in chat agents.
///
/// The Go catalog (`internal/agentspec`) owns these words and publishes them in
/// `commandem clis --catalog --json`; the app needs them synchronously on a
/// render path, so this is a mirror pinned to `contract/agent_display.json`
/// (the same fixture the Go test asserts) by `AgentDisplayTests`. Edit the Go
/// side first, regenerate the fixture, then update this table.
enum AgentDisplay {
    struct Entry: Equatable { let label: String; let summary: String }

    static let table: [String: Entry] = [
        "claude": Entry(label: "Claude",
                        summary: "Anthropic's terminal agent (claude). Claude account or API key."),
        "codex": Entry(label: "Codex",
                       summary: "OpenAI's terminal agent (codex). ChatGPT account or API key."),
        "gemini": Entry(label: "Gemini",
                        summary: "Google's terminal agent (gemini). API key or Google account."),
        "antigravity": Entry(label: "Antigravity",
                             summary: "Google's agent app (agy). Its own sign-in."),
        "grok": Entry(label: "Grok Build (experimental)",
                      summary: "xAI's terminal agent (grok), experimental. Its own sign-in."),
        "local": Entry(label: "Local",
                       summary: "A model on your own machine, such as ollama or LM Studio. No sign-in."),
    ]

    static func label(for agent: String) -> String? { table[agent]?.label }
    static func summary(for agent: String) -> String? { table[agent]?.summary }
}

/// Picker preferences. The toggle is read when a menu OPENS (click time), never
/// subscribed to from a body, so a write cannot invalidate a mounted view.
enum AgentPickerPrefs {
    static let showAllKey = "commandem.showAllAgents"
    static var showAll: Bool { TestPrefsOverride.defaults.bool(forKey: showAllKey) }
    static func setShowAll(_ value: Bool) { TestPrefsOverride.defaults.set(value, forKey: showAllKey) }
}

/// Last-known "is the agent's binary installed" answer, read synchronously by
/// pickers and refreshed off the render path from `commandem setup agents
/// --json`. Unknown (never refreshed, or an agent the report does not cover,
/// such as `local` and API profiles) is treated as installed: a picker must
/// fail open rather than hide an agent on missing evidence.
final class AgentInstallCache: @unchecked Sendable {
    static let shared = AgentInstallCache()
    private let lock = NSLock()
    private var installed: [String: Bool] = [:]
    private var lastRefresh: Date?
    private var refreshing = false

    func isInstalled(_ agent: String) -> Bool? {
        lock.lock(); defer { lock.unlock() }
        return ACPPresetAgents.installed(agent, cache: { installed[$0] })
    }

    /// The Commandem path of the latest refresh, for the picker's actions.
    private var lastPath: String?
    var commandemPath: String? { lock.lock(); defer { lock.unlock() }; return lastPath }

    func replace(_ values: [String: Bool]) {
        lock.lock(); installed = values; lastRefresh = Date(); lock.unlock()
    }

    /// Pure parse of `setup agents --json`; nil when the report is unusable.
    static func parse(_ output: String) -> [String: Bool]? {
        struct Report: Decodable {
            struct Agent: Decodable { let id: String; let installed: Bool }
            let agents: [Agent]
        }
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(output.utf8)),
              !report.agents.isEmpty else { return nil }
        return Dictionary(report.agents.map { ($0.id, $0.installed) }, uniquingKeysWith: { _, last in last })
    }

    /// Single-flight, 5-minute TTL. Runs the CLI, so call it from a `.task`.
    func refreshIfStale(commandemPath: String?, force: Bool = false) async {
        guard let commandemPath, !commandemPath.isEmpty else { return }
        lock.lock()
        lastPath = commandemPath
        if refreshing || (!force && lastRefresh.map({ Date().timeIntervalSince($0) < 300 }) == true) {
            lock.unlock(); return
        }
        refreshing = true
        lock.unlock()
        defer { lock.lock(); refreshing = false; lock.unlock() }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["setup", "agents", "--json"], timeout: 30)
        guard result.ok, let parsed = Self.parse(result.output) else { return }
        replace(parsed)
    }
}

/// Agent-picker filtering and menu rows, shared by every composer agent menu.
enum AgentPickerMenu {
    /// Agents to list. Hides an agent known to be missing unless `showAll`, but
    /// never the one the tab is already using.
    static func visible(_ agents: [String], selected: String, showAll: Bool,
                        installed: (String) -> Bool?) -> [String] {
        agents.filter { showAll || $0 == selected || installed($0) != false }
    }

    static func subtitle(for agent: String, installed: Bool?) -> String? {
        let summary = ACPPresetAgents.summary(for: agent) ?? (agent == "local"
            ? LocalModelTabCache.shared.identity(configured: ChatModelPrefs.globalModel(for: "local")).pickerSubtitle ?? AgentDisplay.summary(for: agent)
            : AgentDisplay.summary(for: agent))
        if installed == false { return ["Not installed.", summary].compactMap { $0 }.joined(separator: " ") }
        return summary
    }

    /// Hidden agents that "Show all agents" would reveal.
    static func hiddenCount(_ agents: [String], selected: String,
                            installed: (String) -> Bool?) -> Int {
        agents.count - visible(agents, selected: selected, showAll: false, installed: installed).count
    }

    /// Menu rows for the agent section: one per visible agent (subtitle, check)
    /// and, when any agent is missing, a "Show all agents" toggle at the bottom.
    /// Agents still in preview: listed under their own header when `grouped`.
    static func isPreview(_ agent: String) -> Bool { agent == "grok" || agent.hasPrefix("acp:") }

    static func items(preferencesRaw: String?, selected: String,
                      showAll: Bool = AgentPickerPrefs.showAll,
                      installed: (String) -> Bool? = { AgentInstallCache.shared.isInstalled($0) },
                      grouped: Bool = false,
                      pick: @escaping (String) -> Void) -> [DeferredMenu.Item] {
        let candidates = AgentModelPreferences.visibleAgents(raw: preferencesRaw, selected: selected)
        let shown = visible(candidates, selected: selected, showAll: showAll, installed: installed)
        func row(_ agent: String) -> DeferredMenu.Item {
            var item = DeferredMenu.Item(title: ChatAgentPrefs.label(agent), checked: agent == selected) {
                // An ACP preset registers itself on first pick (asked once).
                ACPPresetAgents.choose(agent, commandemPath: AgentInstallCache.shared.commandemPath, then: pick)
            }
            item.subtitle = subtitle(for: agent, installed: installed(agent))
            return item
        }
        var rows: [DeferredMenu.Item]
        if grouped {
            rows = shown.filter { !isPreview($0) }.map(row)
            let previews = shown.filter(isPreview)
            if !previews.isEmpty {
                rows.append(.separator)
                rows.append(.init(title: "Previews", isHeader: true))
                rows += previews.map(row)
            }
        } else {
            rows = shown.map(row)
        }
        let anyMissing = candidates.contains { installed($0) == false }
        if anyMissing || showAll {
            rows.append(.separator)
            rows.append(DeferredMenu.Item(title: "Show all agents", checked: showAll) {
                AgentPickerPrefs.setShowAll(!showAll)
            })
        }
        return rows
    }
}
