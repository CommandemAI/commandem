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
    struct SelectionDecision: Equatable { let action: SelectionAction; let reason: String }

    /// Pure rule for the "blank tab after relaunch" gap. Launch restores only the
    /// selected tab plus a few background pages, and a tab selected later can be
    /// blank whether or not its proxy has started: never started, started on
    /// selection, or reattached at relaunch with "no observed turn yet" (a turn
    /// aborted by the relaunch). What matters is that it shows nothing, has a
    /// recorded session, and has observed no turn of its own. Then it loads its
    /// first history page, passively, asynchronously and once. The reason string
    /// names why it fired or was skipped, for the HISTORY-SELECTION-LOAD trace.
    static func selectionDecision(hasMessages: Bool, hasSavedHistory: Bool, recordedSession: String?,
                                  alreadyAttempted: Bool, observedTurn: Bool) -> SelectionDecision {
        func skip(_ why: String) -> SelectionDecision { .init(action: .none, reason: why) }
        if hasMessages { return skip("has_messages") }
        if hasSavedHistory { return skip("has_saved_history") }
        if observedTurn { return skip("observed_turn") }
        if alreadyAttempted { return skip("already_attempted") }
        guard let session = recordedSession, !session.isEmpty else { return skip("no_recorded_session") }
        if session == "@latest" { return skip("pointer_not_session") }
        if session.utf8.count > 4096 || session.contains("\0") { return skip("invalid_session") }
        return .init(action: .load(session: session), reason: "empty_with_recorded_session")
    }

    static func selectionAction(hasMessages: Bool, hasSavedHistory: Bool, recordedSession: String?,
                                alreadyAttempted: Bool, observedTurn: Bool) -> SelectionAction {
        selectionDecision(hasMessages: hasMessages, hasSavedHistory: hasSavedHistory,
                          recordedSession: recordedSession, alreadyAttempted: alreadyAttempted,
                          observedTurn: observedTurn).action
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
        await readDetailed(value, executable: executable).prepared
    }

    /// A read that also says why it produced no page. `cause` is a short,
    /// content-free token (never the server's reason text, a path or a row) so
    /// the HISTORY-STARTUP-FAILED trace line can name its own mechanism.
    static func readDetailed(_ value: Candidate, executable: String) async -> (prepared: Prepared?, cause: String) {
        var args = ["sessions", "--view", "--page", "--json", "--agent", value.provider,
                    "--account", value.account, "--session", value.session, "--limit", "40"]
        if value.workbench { args.append("--workbench") }
        args += ["--", value.project]
        let capture = await HistoryPageCapture.read(executable: executable, arguments: args)
        if let failure = capture.failure { return (nil, "capture_" + failure.rawValue) }
        guard !Task.isCancelled else { return (nil, "cancelled") }
        guard let exit = capture.exitCode else { return (nil, "no_exit_status") }
        return await Task.detached(priority: .utility) {
            struct Envelope: Decodable {
                struct Page: Decodable { let representation: String }
                struct Failure: Decodable { let code: String }
                let history_page: Page?
                let error: Failure?
            }
            func token(_ code: String) -> String {
                let safe = code.prefix(64).filter { $0.isLetter || $0.isNumber || "_.:-".contains($0) }
                return safe.isEmpty ? "unnamed" : String(safe)
            }
            let envelope = try? JSONDecoder().decode(Envelope.self, from: capture.output)
            if let code = envelope?.error?.code { return (nil as Prepared?, "server_error:" + token(code)) }
            guard exit == 0 else { return (nil, "exit_\(exit)") }
            guard let representation = envelope?.history_page?.representation else { return (nil, "output_unreadable") }
            guard HistoryPageWire.supports(provider: value.provider, representation: representation) else {
                return (nil, "representation_unsupported:" + token(representation))
            }
            let outcome: HistoryPageWire.Outcome
            do {
                outcome = try HistoryPageWire.decode(capture.output, exitCode: exit,
                    expected: .init(account: value.account, session: value.session, representation: representation, before: "", provider: value.provider))
            } catch {
                return (nil, "decode_" + token(String(describing: error)))
            }
            guard case .page(let page) = outcome else { return (nil, "server_error") }
            guard page.typedRows.count <= HistoryPageWire.rowLimit else { return (nil, "row_limit") }
            return (Prepared(page: page, metadata: ChatHistoryPageMetadata(page: page,
                provider: value.provider, account: value.account, session: value.session)), "ok")
        }.value
    }
}

/// Per-chat memory for the selection history load, so repeated appears of the
/// same tab do no preference read and write at most one trace line. In memory
/// only; never persisted. The render-path rule: a tab that already shows rows
/// costs nothing; otherwise the recorded session is read once and cached, a
/// fired load traces once, and a skip traces once per tab.
struct SelectionHistoryGate {
    struct Outcome: Equatable { let decision: ChatStartupHistory.SelectionDecision; let shouldTrace: Bool }
    private var recordedRead = false
    private var recorded: String?
    private var attempted = false
    private var skipTraced = false
    /// A chat that has ever observed a turn of its own never loads selection history.
    private var sawObservedTurn = false

    mutating func evaluate(hasMessages: Bool, hasSavedHistory: Bool, observedTurn: Bool,
                           readRecorded: () -> String?) -> Outcome {
        if hasMessages || hasSavedHistory {
            return Outcome(decision: ChatStartupHistory.selectionDecision(
                hasMessages: hasMessages, hasSavedHistory: hasSavedHistory, recordedSession: nil,
                alreadyAttempted: attempted, observedTurn: observedTurn), shouldTrace: false)
        }
        if observedTurn { sawObservedTurn = true }
        if !recordedRead { recorded = readRecorded(); recordedRead = true }
        let decision = ChatStartupHistory.selectionDecision(
            hasMessages: false, hasSavedHistory: false, recordedSession: recorded,
            alreadyAttempted: attempted, observedTurn: sawObservedTurn)
        if case .load = decision.action {
            attempted = true
            return Outcome(decision: decision, shouldTrace: true)
        }
        // A tab with no recorded session is not interesting; others trace one skip.
        guard recorded != nil, !skipTraced, decision.reason != "already_attempted" else {
            return Outcome(decision: decision, shouldTrace: false)
        }
        skipTraced = true
        return Outcome(decision: decision, shouldTrace: true)
    }
}
