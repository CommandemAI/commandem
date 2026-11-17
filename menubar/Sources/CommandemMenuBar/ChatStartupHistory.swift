import Foundation

/// First-page launch cache only. Never connects a provider or resumes a turn.
enum ChatStartupHistory {
    static let backgroundPages = 4
    struct Candidate: Equatable, Sendable {
        let project: String
        let namespace: String
        let provider: String
        let account: String
        let session: String
        let workbench: Bool
    }
    struct Prepared: @unchecked Sendable {
        let page: HistoryPageWire.Page
        let metadata: ChatHistoryPageMetadata
    }
    /// What to do when a tab with a recorded session is selected after launch.
    enum SelectionAction: Equatable { case none, load(session: String) }

    /// Pure rule for the "blank tab after relaunch" gap: launch restores only the
    /// selected tab plus a few background pages, and a tab selected later whose
    /// start did not complete (quota hold, missing path) stays empty. A tab that
    /// has a recorded session, no messages, was never started and has not tried
    /// yet should load its first history page, passively and asynchronously.
    static func selectionAction(hasMessages: Bool, everStarted: Bool, isRunning: Bool,
                                hasSavedHistory: Bool, recordedSession: String?,
                                alreadyAttempted: Bool) -> SelectionAction {
        guard !hasMessages, !everStarted, !isRunning, !hasSavedHistory, !alreadyAttempted,
              let session = recordedSession, !session.isEmpty, session != "@latest",
              session.utf8.count <= 4096, !session.contains("\0") else { return .none }
        return .load(session: session)
    }

    /// The load candidate for a tab chosen by namespace, or nil when it does not
    /// qualify (same eligibility as launch restore: open tab, standard privacy,
    /// codex or claude, ordinary check scope, a real pick).
    @MainActor
    static func candidate(forNamespace namespace: String) -> Candidate? {
        let pane = ChatRegistry.basePaneKey(namespace)
        let project = ChatRegistry.projectName(forPaneKey: pane)
        for id in ChatTabStore.state(for: pane).ids
        where ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane) == namespace {
            return candidate(project: project, pane: pane, id: id)
        }
        return nil
    }

    @MainActor
    private static func candidate(project: String, pane: String, id: Int) -> Candidate? {
        let state = ChatTabStore.state(for: pane)
        guard state.ids.contains(id), state.fileTab(id) == nil else { return nil }
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane)
        guard ChatTabStore.isOpen(namespace: namespace),
              PrivacyModePrefs.effective(project: project, paneKey: namespace) == .standard else { return nil }
        let provider = ChatAgentPrefs.agent(for: project, preferenceKey: namespace)
        guard ["codex", "claude"].contains(provider) else { return nil }
        let account = AgentAccountPrefs.account(agent: provider, for: project, preferenceKey: namespace)
        let slot = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: provider, account: account)
        let pick = ChatPickPrefs.pick(for: slot, agent: provider)
        guard pick != .fresh, let session = CommandemChat.resumeID(agent: provider, pick: pick, project: project, preferenceKey: slot),
              !session.isEmpty, session != "@latest", session.utf8.count <= 4096,
              ![project, namespace, account, session].contains(where: { $0.isEmpty || $0.contains("\0") }),
              ChatCheckScopePrefs.resolve(context: .init(project: project, namespace: namespace, agent: provider, account: account), sessionID: session) == .ordinary else { return nil }
        return Candidate(project: project, namespace: namespace, provider: provider, account: account, session: session,
            workbench: ChatWorkbenchPrefs.enabled(for: project, prefKey: namespace, agent: provider))
    }
    @MainActor
    private static func visiblePanes(projects: Set<String>) -> [(String, String)] {
        let defaults = TestPrefsOverride.defaults
        var visible: [(String, String)] = []
        if let project = defaults.string(forKey: "commandem.lastSelection"), projects.contains(project) {
            visible.append((project, ChatRegistry.storageKey(for: project)))
        }
        let primary = visible.first?.0
        let defaultMode = defaults.string(forKey: "commandem.defaultSecondPane") ?? SecondPanePreference.defaultMode
        var hasRestoredSecondary = false
        if let raw = defaults.string(forKey: "commandem.lastSecondary"), case .project(let project)? = PaneContent(encoded: raw) {
            let pane = ChatRegistry.storageKey(for: project, secondary: true)
            let action = SecondaryPaneRestoreDecision.decide(pinnedProject: project, primaryProject: primary,
                projectExists: projects.contains(project), defaultSecondPane: defaultMode,
                savedSecondaryIsChat: ChatTabPrefs.tab(forKey: pane) == ProjectDetailView.Tab.chat.rawValue)
            switch action {
            case .restorePinned: visible.append((project, pane)); hasRestoredSecondary = true
            case .restoreFollowingSelection:
                if let primary { visible.append((primary, ChatRegistry.storageKey(for: primary, secondary: true))) }
                hasRestoredSecondary = true
            case .discard: break
            }
        }
        if !hasRestoredSecondary, let primary, defaultMode == "project",
           defaults.object(forKey: "commandem.dualPaneDefault") as? Bool ?? true,
           !defaults.bool(forKey: "commandem.roadmapCompanionHidden") {
            visible.append((primary, ChatRegistry.storageKey(for: primary, secondary: true)))
        }
        return visible
    }
    @MainActor
    static func visibleNamespaces(projects: Set<String>) -> [String] {
        visiblePanes(projects: projects).compactMap { _, pane in
            let state = ChatTabStore.state(for: pane)
            guard state.fileTab(state.selected) == nil else { return nil }
            return ChatTabStore.resolvedNamespace(forLocalID: state.selected, inPane: pane)
        }
    }
    @MainActor
    static func visible(projects: Set<String>) -> [Candidate] {
        let visible = visiblePanes(projects: projects)
        var result: [Candidate] = [], seen = Set<String>()
        for (project, pane) in visible {
            if let value = candidate(project: project, pane: pane, id: ChatTabStore.state(for: pane).selected),
               seen.insert(value.namespace).inserted { result.append(value) }
        }
        return result
    }
    @MainActor
    static func plan(projects: Set<String>) -> [Candidate] {
        var result = visible(projects: projects)
        var seen = Set(result.map(\.namespace))
        var remaining = backgroundPages
        for pane in ChatTabModel.shared.states.keys.sorted() {
            let project = ChatRegistry.projectName(forPaneKey: pane)
            guard projects.contains(project) else { continue }
            for id in ChatTabStore.state(for: pane).ids {
                guard remaining > 0 else { return result }
                if let value = candidate(project: project, pane: pane, id: id), seen.insert(value.namespace).inserted {
                    result.append(value); remaining -= 1
                }
            }
        }
        return result
    }
    @MainActor
    static func isCurrent(_ value: Candidate) -> Bool {
        let pane = ChatRegistry.basePaneKey(value.namespace)
        guard ChatRegistry.projectName(forPaneKey: pane) == value.project else { return false }
        return ChatTabStore.state(for: pane).ids.contains { id in
            ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane) == value.namespace
                && candidate(project: value.project, pane: pane, id: id) == value
        }
    }
    static func read(_ value: Candidate, executable: String) async -> Prepared? {
        var args = ["sessions", "--view", "--page", "--json", "--agent", value.provider,
                    "--account", value.account, "--session", value.session, "--limit", "40"]
        if value.workbench { args.append("--workbench") }
        args += ["--", value.project]
        let capture = await HistoryPageCapture.read(executable: executable, arguments: args)
        guard capture.ok, !Task.isCancelled, let exit = capture.exitCode else { return nil }
        return await Task.detached(priority: .utility) {
            struct Representation: Decodable {
                struct Page: Decodable { let representation: String }
                let history_page: Page
            }
            guard let representation = try? JSONDecoder().decode(Representation.self, from: capture.output).history_page.representation,
                  HistoryPageWire.supports(provider: value.provider, representation: representation),
                  let outcome = try? HistoryPageWire.decode(capture.output, exitCode: exit,
                    expected: .init(account: value.account, session: value.session, representation: representation, before: "", provider: value.provider)),
                  case .page(let page) = outcome, page.typedRows.count <= HistoryPageWire.rowLimit else { return nil as Prepared? }
            return Prepared(page: page, metadata: ChatHistoryPageMetadata(page: page,
                provider: value.provider, account: value.account, session: value.session))
        }.value
    }
}
