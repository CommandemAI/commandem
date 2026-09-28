import Foundation

// CommandemSessions is the read-only History feed: one-shot calls to
// `commandem sessions` for the window's History pane. Pure transport —
// it shells the Go CLI and decodes the stable JSON it emits; it owns
// no session logic. The session id it surfaces is exactly what
// `commandem chat --resume <id>` takes, which is the History -> Chat
// bridge (click a past session, continue it live).
enum CommandemSessions {
    static let historyProviders = ["claude", "codex", "gemini", "local"]
    // Providers whose archives are readable through this transport. This is
    // also the evidence set used to repair old cross-provider live-session
    // pointers: an ID is foreign only when another archive positively owns it.
    private static let archivedProviders = ["codex", "gemini", "local"]
    // SessionInfo decodes one element of `sessions --json` (a JSON
    // listing of provider-qualified sessions for the project, newest first).
    struct SessionInfo: Decodable, Identifiable, Hashable {
        let id: String
        var provider: String? = nil
        var account: String? = nil
        var messagesTruncated: Bool? = nil

        var effectiveAccount: String {
            guard let account, !account.isEmpty else { return "default" }
            return account
        }

        var effectiveProvider: String {
            guard let provider, !provider.isEmpty else { return "claude" }
            return provider
        }

        var resumePick: SessionPick {
            if let provider, provider != "claude" {
                return .providerResume(provider, id)
            }
            return .resume(id)
        }
        var messageCountLabel: String { "\(messages)\(messagesTruncated == true ? "+" : "") msgs" }
        let title: String?  // ai-title from claude, OR first user-msg snippet
        let lastActivity: String
        let messages: Int
        let path: String

        enum CodingKeys: String, CodingKey {
            case id, title, messages, path, provider, account
            case messagesTruncated = "messages_truncated"
            case lastActivity = "last_activity"
        }

        // displayTitle: human-meaningful label for the picker/list.
        // Title first; id-prefix last as the always-available fallback.
        var displayTitle: String {
            if let t = title, !t.isEmpty { return t }
            return "Session " + String(id.prefix(8))
        }
    }

    // Turn decodes one line of `sessions --view --json` (NDJSON, one
    // turn per line — NOT a JSON array, unlike the list above).
    struct Turn: Decodable, Identifiable, Hashable {
        var id: String { ts + role + String(text.prefix(24)) }
        let role: String
        let text: String
        let ts: String
    }

    struct HistoryInventory: Equatable {
        let sessions: [SessionInfo]
        let failedProviders: [String]
    }

    // Per-project TTL cache. The list is loaded EAGERLY on every project switch
    // (the chat pane's .task(id: project)) but is only ever SHOWN in the session
    // picker menu. `commandem sessions --json` measured ~1s under load (0.00s
    // idle -- it's the saturation tax, not the scan), so re-spawning it on every
    // switch back to an already-opened project was a direct switch-lag cost.
    // 60s freshness: a just-created session appearing in the picker a minute
    // late is invisible; a 1s subprocess per switch is not.
    private static let cache = CommandemCache<[SessionInfo]>(freshWindow: 60)

    // nil = the command failed (vs an empty array for "no sessions yet").
    static func cacheKey(commandemPath: String?, project: String, agent: String,
                         account: String = "default", workbench: Bool = false,
                         allAccounts: Bool = false) -> String {
        let accountScope = AgentAccountPrefs.supports(agent) && !allAccounts ? account : ""
        return [commandemPath ?? "", project, agent, accountScope,
         workbench ? "workbench" : "main", allAccounts ? "all-accounts" : "one-account"]
            .joined(separator: "\u{0}")
    }

    static func invalidate(commandemPath: String?, project: String, agent: String,
                           account: String = "default", workbench: Bool = false,
                           allAccounts: Bool = false) {
        cache.invalidate(cacheKey(commandemPath: commandemPath, project: project,
                                  agent: agent, account: account, workbench: workbench,
                                  allAccounts: allAccounts))
    }

    // The picker is a stale-while-revalidate surface. A pane that already has
    // a truthful inventory must not flash empty merely because its background
    // refresh has started, while a provider/account switch must never keep the
    // previous identity's rows on screen. Expose the cache's last good value so
    // the view can seed the requested identity synchronously before shelling
    // the CLI.
    static func cachedList(commandemPath: String?, project: String, agent: String,
                           account: String = "default", workbench: Bool = false,
                           allAccounts: Bool = false) -> [SessionInfo]? {
        let key = cacheKey(commandemPath: commandemPath, project: project,
                           agent: agent, account: account, workbench: workbench,
                           allAccounts: allAccounts)
        return cache.cached(key)?.value
    }

    // Pure presentation reducers used by ChatPaneView and pinned directly by
    // tests. nil means transport/decode failure and therefore carries no new
    // truth; [] is a successful inventory proving there are no sessions.
    static func visibleAtRefreshStart(current: [SessionInfo], currentKey: String,
                                      requestedKey: String,
                                      cachedForRequestedKey: [SessionInfo]?) -> [SessionInfo] {
        currentKey == requestedKey ? current : (cachedForRequestedKey ?? [])
    }

    static func visibleAfterRefresh(current: [SessionInfo],
                                    loaded: [SessionInfo]?) -> [SessionInfo] {
        loaded ?? current
    }

    static func list(commandemPath: String?, project: String, agent: String = "claude",
                     account: String = "default", workbench: Bool = false,
                     allAccounts: Bool = false,
                     serveStaleOnFailure: Bool = true) async -> [SessionInfo]? {
        guard agent == "claude" || agent == "codex" || agent == "gemini" || agent == "local" else { return [] }
        let key = cacheKey(commandemPath: commandemPath, project: project,
                           agent: agent, account: account, workbench: workbench,
                           allAccounts: allAccounts)
        // Under the soak harness, serve a SYNTHETIC session list instead of
        // shelling the CLI. The composer's resume menu is an eager AppKit
        // pop-up whose rebuild cost scales with ITEM COUNT (per-item AX label
        // resolution) -- and the throwaway soak support dir has zero sessions,
        // so every soak ran with an EMPTY menu and could not see the class the
        // field hits with a populated one (menuSessionCap items; this repo has
        // 82 session files). Synthetic entries populate the menu through the
        // REAL load path with zero reads of, or writes to, the user's
        // ~/.claude. Fifth instance of the recorded lesson: the load a
        // harness omits is the class it cannot gate.
        if let n = ProcessInfo.processInfo.environment["COMMANDEM_SOAK_SESSIONS"].flatMap(Int.init), n > 0 {
            return (0..<n).map { i in
                SessionInfo(id: "soak-\(i)-aaaa-bbbb-cccc-ddddeeeeffff",
                            provider: agent, title: "soak session \(i): a realistically long resume-menu title about fixing a bug",
                            lastActivity: "2026-08-12T0\(i % 10):00:00Z",
                            messages: 40 + i, path: "/dev/null")
            }
        }
        if let hit = cache.cached(key), hit.fresh { return hit.value }
        var args = ["sessions", "--json", "--agent", agent]
        if allAccounts, AgentAccountPrefs.supports(agent) {
            args.append("--all-accounts")
        } else if AgentAccountPrefs.supports(agent), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        if workbench { args.append("--workbench") }
        args.append(project)
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard r.ok, let data = r.output.data(using: .utf8) else {
            return serveStaleOnFailure ? cache.cached(key)?.value : nil
        }
        // Tolerant of BOTH the object shape {"sessions":[...]} (the contract) and
        // the legacy bare array [...] -- so the Go side can migrate to the
        // object without a lockstep release (the app execs whatever ~/go/bin
        // binary is installed).
        struct Wrapped: Decodable { let sessions: [SessionInfo] }
        let sessions: [SessionInfo]
        if let w = try? JSONDecoder().decode(Wrapped.self, from: data) {
            sessions = w.sessions
        } else if let bare = try? JSONDecoder().decode([SessionInfo].self, from: data) {
            sessions = bare
        } else {
            return serveStaleOnFailure ? cache.cached(key)?.value : nil
        }
        // Old untagged data is only valid for Claude. Never relabel another
        // provider's history when an installed backend is older than the app.
        let matching = sessions.filter { ($0.provider ?? "claude") == agent }
        cache.set(key, matching)
        return matching
    }

    // History is a provider-neutral inventory, not an alias for whichever
    // provider Chat currently has selected. Each provider is queried under
    // its own explicit identity and every returned row is provider-qualified
    // before sorting. A partial transport failure stays visible alongside the
    // good rows instead of blanking the whole pane or being relabelled Claude.
    static func historyInventory(commandemPath: String?, project: String,
                                 workbench: Bool = false) async -> HistoryInventory {
        async let claude = list(commandemPath: commandemPath, project: project,
                                agent: "claude", workbench: workbench,
                                allAccounts: true, serveStaleOnFailure: false)
        async let codex = list(commandemPath: commandemPath, project: project,
                               agent: "codex", workbench: workbench,
                               allAccounts: true, serveStaleOnFailure: false)
        async let gemini = list(commandemPath: commandemPath, project: project,
                                agent: "gemini", workbench: workbench,
                                allAccounts: true, serveStaleOnFailure: false)
        async let local = list(commandemPath: commandemPath, project: project,
                               agent: "local", workbench: workbench,
                               serveStaleOnFailure: false)
        let results = [
            ("claude", await claude), ("codex", await codex),
            ("gemini", await gemini), ("local", await local),
        ]
        return mergeHistoryInventories(results)
    }

    // Pure merge seam for the four-provider fixture and failure-state tests.
    static func mergeHistoryInventories(_ inventories: [(String, [SessionInfo]?)])
        -> HistoryInventory {
        var failed: [String] = []
        var seen = Set<String>()
        var merged: [SessionInfo] = []
        for (provider, rows) in inventories {
            guard let rows else { failed.append(provider); continue }
            for raw in rows {
                var row = raw
                if row.provider?.isEmpty != false { row.provider = provider }
                let owner = row.provider ?? provider
                let key = owner + "\u{0}" + row.effectiveAccount + "\u{0}" + row.id
                if seen.insert(key).inserted { merged.append(row) }
            }
        }
        merged.sort {
            if $0.lastActivity != $1.lastActivity { return $0.lastActivity > $1.lastActivity }
            let left = ($0.provider ?? "") + "\u{0}" + $0.effectiveAccount + "\u{0}" + $0.id
            let right = ($1.provider ?? "") + "\u{0}" + $1.effectiveAccount + "\u{0}" + $1.id
            return left < right
        }
        return HistoryInventory(sessions: merged, failedProviders: failed.sorted())
    }

    static func filterHistory(_ sessions: [SessionInfo], provider: String,
                              query: String) -> [SessionInfo] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return sessions.filter { session in
            let providerMatches = provider == "all" || session.effectiveProvider == provider
            let queryMatches = q.isEmpty || session.displayTitle.lowercased().contains(q) ||
                session.id.lowercased().contains(q) ||
                session.effectiveAccount.lowercased().contains(q)
            return providerMatches && queryMatches
        }
    }

    static func invalidateHistory(commandemPath: String?, project: String,
                                  workbench: Bool = false) {
        for provider in historyProviders {
            let account = AgentAccountPrefs.supports(provider)
                ? AgentAccountPrefs.account(agent: provider, for: project) : "default"
            invalidate(commandemPath: commandemPath, project: project,
                       agent: provider, account: account, workbench: workbench,
                       allAccounts: AgentAccountPrefs.supports(provider))
        }
    }

    // A missing transcript alone proves nothing (it may be remote-only or use
    // a newer vendor format). Call it a collision only when another provider's
    // successful archive scan contains the exact ID. This repairs preferences
    // written by the pre-phase-417 provider-switch bug without guessing.
    static func conflictingProvider(for id: String, currentProvider: String,
                                    inventories: [String: [SessionInfo]]) -> String? {
        guard inventories[currentProvider]?.contains(where: { $0.id == id }) != true else { return nil }
        return archivedProviders.first {
            $0 != currentProvider && inventories[$0]?.contains(where: { $0.id == id }) == true
        }
    }

    static func conflictingProvider(commandemPath: String?, project: String,
                                    currentProvider: String, id: String,
                                    currentSessions: [SessionInfo],
                                    workbench: Bool = false) async -> String? {
        guard archivedProviders.contains(currentProvider),
              !currentSessions.contains(where: { $0.id == id }) else { return nil }
        var inventories = [currentProvider: currentSessions]
        for provider in archivedProviders where provider != currentProvider {
            if let rows = await list(commandemPath: commandemPath, project: project,
                                     agent: provider, workbench: workbench) {
                inventories[provider] = rows
                if rows.contains(where: { $0.id == id }) { break }
            }
        }
        return conflictingProvider(for: id, currentProvider: currentProvider,
                                   inventories: inventories)
    }

    static func turns(commandemPath: String?, project: String,
                      session: String, n: Int, agent: String = "claude",
                      account: String = "default", workbench: Bool = false) async -> [Turn] {
        // --session targets the selected session, not just the most recent.
        var args = ["sessions", "--view", "--json", "--agent", agent, "--limit", String(n)]
        if AgentAccountPrefs.supports(agent), account != "default", !account.isEmpty {
            args += ["--account", account]
        }
        if workbench { args.append("--workbench") }
        if !session.isEmpty { args += ["--session", session] }
        args.append(project)
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard r.ok else { return [] }
        var turns: [Turn] = []
        for line in r.output.split(separator: "\n") {
            if let data = line.data(using: .utf8),
               let t = try? JSONDecoder().decode(Turn.self, from: data) {
                turns.append(t)
            }
        }
        return turns
    }
}
