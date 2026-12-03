import Foundation

/// Previous-live recovery is independent of auto-continue arming and mailbox
/// authority. Unstarted frame records survive until explicit disposition.
@MainActor
final class LiveChatRelaunchRecovery {
    static var active: LiveChatRelaunchRecovery?
    static let shared = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(
        directory: CommandemSupportDir.resolved.appendingPathComponent("chat_relaunch")))
    private let journal: LiveChatRelaunchJournal
    private let trace: ((String) -> Void)?
    private var observedTabs: [ObjectIdentifier: LiveChatRelaunchPlan.Observed] = [:]
    private var frozen = false
    private var attempted = false
    private var cancelled = false
    private var recoveryTask: Task<Void, Never>?
    private var startQueue = RelaunchStartQueue(items: [], selected: [])

    /// The owner opened a tab that is still waiting to reconnect: it starts next.
    func promote(namespace: String) { startQueue.promote(namespace: namespace) }

    init(journal: LiveChatRelaunchJournal, trace: ((String) -> Void)? = nil) {
        self.journal = journal; self.trace = trace
    }
    func prepare() { journal.prepare() }
    func cancelAutomaticRecovery(discardPending: Bool = false) {
        cancelled = true; recoveryTask?.cancel()
        if discardPending && !frozen {
            journal.discardAll()
            note("CHAT-RELAUNCH-SKIP reason=global_stop_pending_discarded")
        }
    }
    static func preparePrimaryLaunch() {
        guard NSClassFromString("XCTestCase") == nil, !LiveSoak.enabled, !SeededDemoWorkspace.active else { return }
        active = shared; shared.prepare()
    }
    func observed(_ chat: CommandemChat) {
        let key = ObjectIdentifier(chat)
        if let tab = chat.relaunchObservation {
            guard !frozen || observedTabs[key] != nil else { return }
            guard observedTabs[key] != nil || observedTabs.count < 128 else { return }
            if recoveryTask == nil {
                journal.discard(project: tab.project, namespace: tab.namespace)
            }
            observedTabs[key] = tab
        } else if !frozen || chat.relaunchPrivacyForbidsRetention {
            if chat.relaunchPrivacyForbidsRetention {
                journal.discard(project: chat.registryProject, namespace: chat.registryPreferenceKey)
            }
            observedTabs.removeValue(forKey: key)
        }
        publish()
    }
    func windowClosing() {
        // App quit already froze its own restart intent. AppKit can close
        // windows afterward; that cleanup is not a deliberate window close.
        guard !frozen else { return }
        observedTabs = observedTabs.mapValues { $0.reattachOnly }
        journal.windowClosed()
        note("CHAT-RELAUNCH reason=window_closed_continuation_cleared")
    }
    func stopped(_ chat: CommandemChat, preserveForQuit: Bool) {
        guard !(frozen && preserveForQuit) else { return }
        if preserveForQuit, let tab = observedTabs[ObjectIdentifier(chat)] {
            journal.retain(tab)
        } else if !preserveForQuit {
            journal.discard(project: chat.registryProject, namespace: chat.registryPreferenceKey)
        }
        observedTabs.removeValue(forKey: ObjectIdentifier(chat)); publish()
    }
    func freezeForQuit(_ chats: [CommandemChat]) {
        cancelAutomaticRecovery()
        observedTabs = Dictionary(uniqueKeysWithValues: chats.prefix(128).compactMap { chat in
            chat.relaunchObservation.map { (ObjectIdentifier(chat), $0) }
        })
        frozen = true; publish()
    }
    func finishQuit(_ completion: @escaping () -> Void) {
        journal.finishForQuit { [weak self] persisted in
            if !persisted { self?.note("CHAT-RELAUNCH-SNAPSHOT reason=quit_persistence_unconfirmed") }
            completion()
        }
    }
    private func publish() {
        let tabs = observedTabs.values.sorted {
            $0.identity.map { $0.base64EncodedString() }.joined(separator: "/")
                < $1.identity.map { $0.base64EncodedString() }.joined(separator: "/")
        }
        journal.submit(tabs)
    }
    private func note(_ message: String) {
        if let trace { trace(message) }
        else { Task.detached(priority: .utility) { ChatTrace.note(message) } }
    }

    @MainActor private struct Target {
        let chat: CommandemChat
        let configuration: ChatTabStartupConfiguration
        let resume: LiveChatRelaunchPlan.Resume
        let generation: Int
    }
    private weak var lastModel: CommandemModel?

    /// The helper failed after a relaunch stopped this launch's chats: allow one more recovery pass over the
    /// records retained for them, through the same exact-session reattach path as a relaunch.
    func recoverAfterFailedRelaunch() {
        guard let model = lastModel, !LiveSoak.enabled, !SeededDemoWorkspace.active else { return }
        frozen = false; cancelled = false; attempted = false
        note("CHAT-RELAUNCH reason=helper_failed_reopening_stopped_chats")
        resume(model: model)
    }

    func resume(model: CommandemModel) {
        lastModel = model
        guard !attempted, !cancelled, !frozen, !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let path = model.commandemPath, !model.projects.isEmpty else { return }
        attempted = true
        recoveryTask = Task {
            defer { recoveryTask = nil }
            guard let previous = await journal.take(), previous.count <= 128 else {
                note("CHAT-RELAUNCH-SKIP reason=journal_read_failed_state_preserved"); return
            }
            guard !Task.isCancelled, model.commandemPath == path, !KillSentinel.active else {
                note("CHAT-RELAUNCH-SKIP reason=startup_cancelled_or_gated"); return
            }
            let registry = ChatRegistry.shared
            let visible = ChatStartupHistory.visible(projects: Set(model.projects.map(\.name)))
            await registry.waitForStartupHistoryBeforeAutomaticStart(model: model)
            guard !Task.isCancelled, model.commandemPath == path, !KillSentinel.active else {
                note("CHAT-RELAUNCH-SKIP reason=history_wait_cancelled_or_gated"); return
            }
            var configurations: [[Data]: (CommandemChat, ChatTabStartupConfiguration)] = [:]
            var current: [LiveChatRelaunchPlan.Current] = []
            let projects = Set(model.projects.map { Data($0.name.utf8) })
            for tab in previous {
                guard projects.contains(Data(tab.project.utf8)), ChatTabStore.isOpen(namespace: tab.namespace),
                      Data(ChatRegistry.projectName(forPaneKey: ChatRegistry.basePaneKey(tab.namespace)).utf8) == Data(tab.project.utf8) else {
                    skip(tab, reason: "project_or_tab_closed")
                    journal.discard(project: tab.project, namespace: tab.namespace); continue
                }
                _ = registry.viewState(project: tab.project, key: tab.namespace)
                let descriptor = OpenChatTabMount(project: tab.project, preferenceKey: tab.namespace,
                    agent: tab.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
                guard let config = ChatTabStartupConfiguration.read(descriptor),
                      config.agent == tab.agent, Data(config.account.utf8) == Data(tab.account.utf8),
                      config.pick.first != "fresh",
                      let chat = registry.relaunchIdleChat(project: tab.project, key: tab.namespace, agent: tab.agent),
                      Data(chat.registryPreferenceKey.utf8) == Data(tab.namespace.utf8),
                      Data(chat.registryProject.utf8) == Data(tab.project.utf8),
                      Data(chat.registryAgent.utf8) == Data(tab.agent.utf8) else {
                    skip(tab, reason: "settings_privacy_or_account_changed")
                    showReattachFailure(chat: registry.existingChat(project: tab.project, key: tab.namespace, agent: tab.agent),
                                        config: ChatTabStartupConfiguration.read(descriptor),
                                        reason: "settings_privacy_or_account_changed")
                    journal.discard(project: tab.project, namespace: tab.namespace); continue
                }
                if chat.isRunning {
                    // Instrument (your-day F3, planned relaunch): this branch drops the journaled tab, including its
                    // mid-turn mark, without ever reaching the resume policy. Say what was dropped.
                    note("RELAUNCH-RESTORE step=running-chat-found project=\(tab.project.debugDescription) agent=\(tab.agent) midTurn=\(tab.midTurn) awaitingDecision=\(String(describing: tab.awaitingDecision)) session=\(chat.sessionID ?? "none") busy=\(chat.busy) -> journal discarded, no resume decision")
                    journal.discard(project: tab.project, namespace: tab.namespace)
                    publish()
                    note("CHAT-RELAUNCH project=\(tab.project.debugDescription) namespace=\(tab.namespace.debugDescription) reason=existing_process_preserved")
                    // Convicted (your-day F3, RELAUNCH-RESTORE log 2026-11-19): the pane had already restarted this
                    // lane, so a journaled mid-turn tab was dropped here with no resume decision and the cut-off
                    // turn was never continued. The provider transcript, not the journal, then decides, through the
                    // same checked path an unplanned restart uses (turn state, approval and Stop marks, policy,
                    // 10-second Undo).
                    if tab.midTurn, tab.awaitingDecision != true {
                        Task { @MainActor [weak chat] in
                            for _ in 0..<150 {
                                guard let chat else { return }
                                if chat.canAcceptNamedAnnounce, !chat.busy { chat.beginUnplannedResume(); return }
                                try? await Task.sleep(for: .milliseconds(200))
                            }
                        }
                    }
                    continue
                }
                configurations[tab.identity] = (chat, config)
                current.append(.init(project: config.project, namespace: config.key, agent: config.agent,
                    account: config.account, open: true, privacy: config.privacy.rawValue,
                    stopped: !chat.canStartMountedNamedAnnounce, accountAvailable: true,
                    quotaBlocked: chat.quotaHold != nil || CommandemChat.autoContinueQuotaHalt(chat.rateLimit?.severity),
                    visible: ChatStartupHistory.visibleNamespaces(projects: Set(model.projects.map(\.name)))
                        .contains { Data($0.utf8) == Data(tab.namespace.utf8) }))
            }
            let decisions = LiveChatRelaunchPlan.select(observed: previous, current: current,
                restartMode: RelaunchResumePrefs.enabled(TestPrefsOverride.defaults) ? "all" : "off",
                killed: KillSentinel.active)
            let selected = Set(decisions.map { decision in
                switch decision {
                case .resume(let value): return value.observation.identity
                case .interrupted(let value): return value.identity
                }
            })
            for tab in previous where configurations[tab.identity] != nil && !selected.contains(tab.identity) {
                skip(tab, reason: "policy_or_ambiguous_identity_refused_record_retired")
                showReattachFailure(chat: configurations[tab.identity]?.0, config: configurations[tab.identity]?.1,
                                    reason: "policy_or_ambiguous_identity_refused_record_retired")
                journal.discard(project: tab.project, namespace: tab.namespace)
            }
            var targets: [Target] = []
            for decision in decisions {
                switch decision {
                case .interrupted(let tab):
                    skip(tab, reason: "exact_saved_session_missing")
                    configurations[tab.identity]?.0.showRelaunchInterruption("There is no exact saved session for the previous live chat. Select a conversation to reconnect; no latest session was guessed.")
                    journal.discard(project: tab.project, namespace: tab.namespace)
                case .resume(let resume):
                    guard let (chat, config) = configurations[resume.observation.identity],
                          Self.permits(config, exact: resume.exactSessionID) else {
                        skip(resume.observation, reason: "saved_session_selection_mismatch")
                        configurations[resume.observation.identity]?.0.showRelaunchInterruption("The saved conversation differs from this tab's selection. No automatic start was attempted.")
                        journal.discard(project: resume.observation.project, namespace: resume.observation.namespace); continue
                    }
                    if let candidate = visible.first(where: { Data($0.namespace.utf8) == Data(config.key.utf8) }),
                       !chat.admitsRelaunchHistory(candidate, path: path) {
                        skip(resume.observation, reason: "saved_history_scope_refused_record_retired")
                        journal.discard(project: resume.observation.project, namespace: resume.observation.namespace)
                        chat.showRelaunchInterruption("Saved history could not be admitted for the exact previous conversation. Reconnect manually.")
                        continue
                    }
                    targets.append(Target(chat: chat, configuration: config, resume: resume, generation: chat.generation))
                }
            }
            // Visible tab first, then most recent use; a tab the owner opens while waiting jumps ahead.
            // RelaunchStartPolicy.maxConcurrentReadiness starts await provider readiness at once.
            for target in targets { target.chat.markRelaunchReconnecting() }
            let byNamespace = Dictionary(targets.map { ($0.configuration.key, $0) }, uniquingKeysWith: { first, _ in first })
            startQueue = RelaunchStartQueue(
                items: targets.map { RelaunchStartItem(namespace: $0.configuration.key,
                    lastUsed: ChatLastRead.get($0.configuration.key) ?? ChatLastRead.get($0.configuration.project)) },
                selected: ChatStartupHistory.visibleNamespaces(projects: Set(model.projects.map(\.name))))
            await withTaskGroup(of: Void.self) { group in
                var running = 0
                while true {
                    if RelaunchStartPolicy.slots(running: running) == 0 { await group.next(); running -= 1; continue }
                    guard let item = startQueue.next(), let target = byNamespace[item.namespace] else { break }
                    running += 1
                    group.addTask { await self.run(target, model: model) }
                }
                await group.waitForAll()
            }
            await self.sweepUnopenedInterruptedLanes(model: model, path: path)
        }
    }

    /// Crash-marked lanes whose tab was never opened this launch still get their Continue decision: they start
    /// here (startup work, not a view body) and the chat's ready handler decides.
    private func sweepUnopenedInterruptedLanes(model: CommandemModel, path: String) async {
        guard !Task.isCancelled, !cancelled, !frozen, !KillSentinel.active, model.commandemPath == path else { return }
        let open = InterruptedLaneSweep.openLanes(projects: Set(model.projects.map(\.name)))
        var started: [CommandemChat] = []
        InterruptedLaneSweep.run(open: open, isMarked: InterruptedLaneSweep.isMarked,
                                 isRunning: InterruptedLaneSweep.isRunning, start: { lane in
            InterruptedLaneSweep.startLane(lane, path: path)
            if let chat = ChatRegistry.shared.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent) {
                started.append(chat)
            }
        })
        note("CHAT-RELAUNCH reason=interrupted_lane_sweep lanes=\(started.count)")
    }

    /// A tab that could not reattach shows a plain line and a Reopen button instead of sitting empty.
    private func showReattachFailure(chat: CommandemChat?, config: ChatTabStartupConfiguration?, reason: String) {
        guard let chat, let line = RelaunchReattachFailure.line(forSkipReason: reason), !chat.isRunning else { return }
        let reopen: (() -> Void)? = config.map { config in
            { [weak chat] in
                guard let chat, !chat.isRunning else { return }
                chat.relaunchResume = nil; chat.interruptedNotice = false
                chat.start(commandemPath: config.path, project: config.project, mode: config.mode, resume: config.resume,
                           model: config.model, effort: config.effort, agent: config.agent, account: config.account,
                           workbench: config.workbench, privacyMode: config.privacy, expectedGeneration: chat.generation,
                           allowResumeContinuation: false, requireExactResume: false)
            }
        }
        chat.showRelaunchReattachFailure(line.text, reopen: reopen)
    }

    private func skip(_ tab: LiveChatRelaunchPlan.Observed, reason: String) {
        note("CHAT-RELAUNCH-SKIP project=\(tab.project.debugDescription) namespace=\(tab.namespace.debugDescription) reason=\(reason)")
    }
    private static func permits(_ config: ChatTabStartupConfiguration, exact: String) -> Bool {
        if Data((config.resume ?? "").utf8) == Data(exact.utf8) { return true }
        return config.pick == ["auto"] && (config.resume == nil || config.resume == "@latest")
    }
    private func isCurrent(_ target: Target, model: CommandemModel) -> Bool {
        let config = target.configuration
        guard !Task.isCancelled, !frozen, !KillSentinel.active, model.commandemPath == config.path,
              model.projects.contains(where: { Data($0.name.utf8) == Data(config.project.utf8) }),
              ChatTabStore.isOpen(namespace: config.key),
              ChatRegistry.shared.existingChat(project: config.project, key: config.key, agent: config.agent) === target.chat,
              let current = ChatTabStartupConfiguration.read(.init(project: config.project, preferenceKey: config.key,
                agent: config.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: config.path)),
              current.selectionSettings == config.selectionSettings, Self.permits(current, exact: target.resume.exactSessionID)
        else { return false }
        return true
    }
    private func run(_ target: Target, model: CommandemModel) async {
        let chat = target.chat, config = target.configuration
        guard isCurrent(target, model: model), chat.generation == target.generation,
              chat.canStartMountedNamedAnnounce else {
            skip(target.resume.observation, reason: "prestart_state_changed")
            showReattachFailure(chat: chat, config: config, reason: "prestart_state_changed"); return
        }
        // Spawn to provider-ready, logged so the next diagnosis can name slow sessions by size.
        let spawnedAt = ContinuousClock.now
        config.start(chat, exactResume: target.resume.exactSessionID, expectedGeneration: target.generation)
        defer { chat.clearRelaunchReconnecting() } // any outcome that set no banner of its own
        defer {
            // Window/quit preservation and explicit Stop own their disposition
            // after cancellation. A late attempt completion must not undo it.
            if !cancelled && !frozen {
                journal.discard(project: config.project, namespace: config.key)
                publish()
            } else {
                skip(target.resume.observation, reason: "attempt_cancelled_teardown_owns_disposition")
            }
        }
        let startedGeneration = target.generation &+ 1
        var watch = RelaunchReadinessWatch()
        let startedAtISO = ISO8601DateFormatter().string(from: Date())
        var ticks = 0
        while true {
            ticks += 1
            let waited = ContinuousClock.now - spawnedAt
            let waitedMs = Int(waited.components.seconds * 1000 + waited.components.attoseconds / 1_000_000_000_000_000)
            switch watch.verdict(elapsed: waited) {
            case .slow:
                // The stage is the first unmet readiness condition, so the next slow chat names itself.
                let stage = !chat.isRunning ? "process_not_running" : (chat.connected ? "awaiting_ready_event" : "awaiting_hello")
                note(RelaunchReadinessWatch.slowLine(project: config.project, namespace: config.key,
                    startedAtISO: startedAtISO, elapsedMs: waitedMs, stage: stage, ticks: ticks))
            case .timedOut where !chat.canAcceptNamedAnnounce:
                skip(target.resume.observation, reason: "readiness_timeout")
                chat.showRelaunchInterruption("The exact previous conversation did not become ready. Reconnect manually; the recovery attempt will not be repeated.")
                return
            default: break
            }
            guard isCurrent(target, model: model), chat.generation == startedGeneration else {
                skip(target.resume.observation, reason: "started_state_changed")
                showReattachFailure(chat: chat, config: config, reason: "started_state_changed"); return
            }
            guard chat.isRunning else {
                chat.showRelaunchInterruption("Automatic recovery could not confirm the exact previous conversation. Reconnect manually; the recovery attempt will not be repeated.")
                skip(target.resume.observation, reason: "process_exited_before_ready")
                return
            }
            if chat.canAcceptNamedAnnounce {
                let elapsed = ContinuousClock.now - spawnedAt
                let readyMs = Int(elapsed.components.seconds * 1000 + elapsed.components.attoseconds / 1_000_000_000_000_000)
                chat.clearRelaunchReconnecting()
                guard chat.exactResumedSessionReady(target.resume.exactSessionID) else {
                    skip(target.resume.observation, reason: "exact_session_not_confirmed")
                    chat.showRelaunchInterruption("The previous live session was not confirmed. No continuation was sent."); return
                }
                // Recorded at relaunch admission (midTurn), not guessed now. The policy owns every "never".
                let interrupted = target.resume.observation.midTurn && target.resume.observation.awaitingDecision != true
                let enabled = RelaunchResumePrefs.enabled(TestPrefsOverride.defaults)
                let decision = interrupted
                    ? RelaunchResumePolicy.decide(chat.relaunchResumeFacts(interrupted: true, enabled: enabled)) : .none(.notInterrupted)
                // Claude hello follows only a bounded refusal peek. It permits
                // reattachment, not an automatic input before native init.
                if decision == .autoSend, config.agent == "claude", chat.sessionID == nil {
                    skip(target.resume.observation, reason: "native_session_unconfirmed_no_message")
                    chat.showRelaunchInterruption("Session reattached, but \(ChatAgentPrefs.label(config.agent)) has not confirmed its session. No automatic message was sent. Reconnect manually.")
                    return
                }
                note("RELAUNCH-RESTORE step=policy project=\(config.project.debugDescription) agent=\(config.agent) interrupted=\(interrupted) enabled=\(enabled) decision=\(decision)")
                let claimed = decision == .none(.notInterrupted) ? false
                    : (decision == .autoSend || decision == .offerContinue
                        ? await journal.claimContinuation(target.resume.observation) : false)
                guard isCurrent(target, model: model), chat.generation == startedGeneration else {
                    skip(target.resume.observation, reason: "started_state_changed")
                    showReattachFailure(chat: chat, config: config, reason: "started_state_changed"); return
                }
                var continued = false
                note("RELAUNCH-RESTORE step=claim project=\(config.project.debugDescription) claimed=\(claimed)")
                if claimed, decision == .autoSend {
                    continued = chat.scheduleRelaunchContinuation(
                        session: target.resume.exactSessionID, expectedGeneration: startedGeneration)
                    if !continued {
                        chat.notice = "Session reattached. An automatic continuation could not be started safely; no message was sent."
                    }
                } else if claimed, decision == .offerContinue {
                    chat.offerRelaunchContinue()
                } else if decision == .autoSend || decision == .offerContinue {
                    chat.notice = "Session reattached. An automatic continuation was already attempted or could not be recorded safely; no message was sent."
                }
                chat.controlKey = config.controlKey(checkScopeID: chat.checkScopeID)
                note("CHAT-RELAUNCH project=\(config.project.debugDescription) namespace=\(config.key.debugDescription) reason=\(continued ? "mid_turn_continuation_attempted" : (claimed && decision == .offerContinue ? "mid_turn_continue_offered" : "exact_session_reattached"))\(RelaunchLogFields.readySuffix(milliseconds: readyMs))")
                return
            }
            do { try await Task.sleep(for: .milliseconds(200)) } catch {
                skip(target.resume.observation, reason: "readiness_wait_cancelled"); return
            }
        }
    }
    func waitForCompletion() async { await recoveryTask?.value }
}
