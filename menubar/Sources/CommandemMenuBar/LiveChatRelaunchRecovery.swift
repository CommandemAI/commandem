import Foundation

/// Previous-live recovery is independent of auto-continue arming and mailbox
/// authority. Unstarted frame records survive until explicit disposition.
@MainActor
final class LiveChatRelaunchRecovery {
    static var active: LiveChatRelaunchRecovery?
    static let shared = LiveChatRelaunchRecovery(journal: LiveChatRelaunchJournal(
        directory: CommandemSupportDir.resolved.appendingPathComponent("chat_relaunch")),
        bootstrapUnjournaledAdmiral: true)
    private let journal: LiveChatRelaunchJournal
    private let trace: ((String) -> Void)?
    private let bootstrapUnjournaledAdmiral: Bool
    private var observedTabs: [ObjectIdentifier: LiveChatRelaunchPlan.Observed] = [:]
    private var frozen = false
    private var attempted = false
    private var cancelled = false
    private var recoveryTask: Task<Void, Never>?
    private var admiralBootstrap = AdmiralBootstrap()
    private var admiralRetry: Task<Void, Never>?
    private var launchReadinessDeadline: Task<Void, Never>?
    private var launchInventoryComplete = false
    private var launchExpected: Set<String> = []
    private var launchRestored: Set<String> = []
    private var launchInterrupted = false
    private var launchReportPublished = false
    private var launchUnavailable: AdmiralBootstrap.Unavailability?
    private weak var launchAdmiral: CommandemChat?
    private var launchReadyGeneration: Int?
    private var admiralAttempt: (id: Int, generation: Int, config: ChatTabStartupConfiguration, session: String?)?
    /// Quit inventory instrument: built at quit, diffed after this launch's recovery pass.
    private var quitInventory: [QuitInventory.Lane]?
    private var launchInventory: QuitInventory.Frame?
    private var launchPassCompleted = false
    private var launchSkipReasons: [String: String] = [:]
    private var launchInvariantViolations: [LaneInvariant.Violation] = []
    private let diagnosticsDirectory: URL
    private var startQueue = RelaunchStartQueue(items: [], selected: [])
    /// Every open lane's record as of the quit, for lanes that have no live chat to observe (never opened this
    /// run, or idle with the process gone). Journaled with the live tabs so the next launch replays them all.
    private var idleTabs: [LiveChatRelaunchPlan.Observed] = []
    /// The journal's records as read at this launch, by namespace. The lane's own ready handler asks it whether
    /// this is an app-initiated relaunch (a known lane with a quit stamp) or a crash.
    private var knownLanes: [String: LiveChatRelaunchPlan.Observed] = [:]

    func knownRelaunchLane(namespace: String) -> LiveChatRelaunchPlan.Observed? { knownLanes[namespace] }

    /// The owner opened a tab that is still waiting to reconnect: it starts next.
    func promote(namespace: String) { startQueue.promote(namespace: namespace) }

    init(journal: LiveChatRelaunchJournal, bootstrapUnjournaledAdmiral: Bool = false,
         trace: ((String) -> Void)? = nil,
         diagnosticsDirectory: URL = CommandemSupportDir.resolved.appendingPathComponent("diagnostics", isDirectory: true)) {
        self.journal = journal; self.trace = trace; self.diagnosticsDirectory = diagnosticsDirectory
        self.bootstrapUnjournaledAdmiral = bootstrapUnjournaledAdmiral
    }
    func prepare() { journal.prepare() }
    func cancelAutomaticRecovery(discardPending: Bool = false) {
        cancelled = true; recoveryTask?.cancel()
        stopAdmiralSupervision()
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
        if let attempt = admiralAttempt, AdmiralTab.isTab(namespace: chat.registryPreferenceKey),
           chat.generation == attempt.generation, chat.canAcceptNamedAnnounce {
            if let session = chat.sessionID, !session.isEmpty { admiralAttempt?.session = session }
            let becameReady = admiralBootstrap.processReady(attempt: attempt.id, at: Date())
            if becameReady {
                noteAdmiralBootstrap(tab: attempt.config.key, session: chat.sessionID ?? attempt.session, outcome: "ready")
                launchReadinessDeadline?.cancel()
                launchUnavailable = nil
                launchAdmiral = chat
                launchReadyGeneration = attempt.generation
                publishLaunchReportIfReady()
            }
            if becameReady, chat.notice?.hasPrefix("Admiral unavailable:") == true {
                chat.notice = nil
                if case .reattachFailed(let line) = chat.relaunchResume, line.hasPrefix("Admiral unavailable:") {
                    chat.relaunchResume = nil
                    chat.relaunchReopenAction = nil
                    chat.interruptedNotice = false
                }
            }
        }
        let key = ObjectIdentifier(chat)
        if var tab = chat.relaunchObservation {
            guard !frozen || observedTabs[key] != nil else { return }
            guard observedTabs[key] != nil || observedTabs.count < 128 else { return }
            if recoveryTask == nil {
                journal.discard(project: tab.project, namespace: tab.namespace)
            }
            if frozen { tab.quitAt = observedTabs[key]?.quitAt }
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
        idleTabs = idleTabs.map { $0.reattachOnly }
        journal.windowClosed()
        note("CHAT-RELAUNCH reason=window_closed_continuation_cleared")
    }
    func stopped(_ chat: CommandemChat, preserveForQuit: Bool) {
        if AdmiralTab.isTab(namespace: chat.registryPreferenceKey) { stopAdmiralSupervision() }
        guard !(frozen && preserveForQuit) else { return }
        if preserveForQuit, let tab = observedTabs[ObjectIdentifier(chat)] {
            journal.retain(tab)
        } else if !preserveForQuit {
            journal.discard(project: chat.registryProject, namespace: chat.registryPreferenceKey)
        }
        observedTabs.removeValue(forKey: ObjectIdentifier(chat)); publish()
    }
    func freezeForQuit(_ chats: [CommandemChat]) {
        // Relaunch drains before AppKit calls the regular quit delegate.
        // The second callback must not replace the first frozen frame.
        guard !frozen else {
            note("CHAT-RELAUNCH-SNAPSHOT outcome=duplicate_quit_preserved tabs=\(observedTabs.count)")
            return
        }
        cancelAutomaticRecovery()
        let quit = Date()
        observedTabs = Dictionary(uniqueKeysWithValues: chats.prefix(128).compactMap { chat in
            guard var observation = chat.relaunchObservation else { return nil }
            observation.quitAt = quit
            return (ObjectIdentifier(chat), observation)
        })
        idleTabs = idleLaneObservations(excluding: Set(observedTabs.values.map(\.namespace)), quit: quit)
        quitInventory = buildQuitInventory()
        frozen = true; publish()
        note("CHAT-RELAUNCH-SNAPSHOT outcome=frozen tabs=\(observedTabs.count) idle=\(idleTabs.count) "
            + "work_in_flight=\((Array(observedTabs.values) + idleTabs).filter { $0.workInFlight == true }.count)")
    }
    func finishQuit(_ completion: @escaping () -> Void) {
        // Quit path, not a render path: one small atomic write of the lane inventory (instrument only).
        if let lanes = quitInventory {
            note("QUIT-INVENTORY lanes=\(lanes.count) written=\(QuitInventory.write(lanes, directory: journal.inventoryDirectory))")
        }
        journal.finishForQuit { [weak self] persisted in
            if !persisted { self?.note("CHAT-RELAUNCH-SNAPSHOT reason=quit_persistence_unconfirmed") }
            completion()
        }
    }
    private func buildQuitInventory() -> [QuitInventory.Lane] {
        let registry = ChatRegistry.shared
        let open = lastModel.map { InterruptedLaneSweep.openLanes(projects: Set($0.projects.map(\.name))) } ?? []
        return QuitInventory.build(open: open, observed: Array(observedTabs.values) + idleTabs, facts: { lane in
            guard let chat = registry.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent)
            else { return .init() }
            return .init(chatExists: true, stopped: chat.relaunchTurnGuard == .stopped,
                         privateLane: chat.relaunchPrivacyForbidsRetention, session: chat.sessionID)
        }, isAdmiral: { AdmiralTab.isTab(namespace: $0) })
    }

    /// Instrument only: compares the quit inventory with what this launch restored. Changes no decision.
    private func evaluateLaunchInvariants() {
        guard let inventory = launchInventory, launchPassCompleted, !cancelled, !frozen else { return }
        launchInventory = nil
        let registry = ChatRegistry.shared
        var outcome = LaneInvariant.Outcome()
        outcome.skipReasons = launchSkipReasons
        for lane in InterruptedLaneSweep.openLanes(projects: Set(lastModel?.projects.map(\.name) ?? []))
        where !AdmiralTab.isTab(namespace: lane.namespace) {
            outcome.openAfter.insert(lane.namespace)
            guard let chat = registry.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent) else { continue }
            outcome.hasChat.insert(lane.namespace)
            if let session = chat.sessionID, !session.isEmpty { outcome.sessions[lane.namespace] = session }
            if launchRestored.contains(lane.namespace) || chat.canAcceptNamedAnnounce { outcome.resumed.insert(lane.namespace) }
        }
        let violations = LaneInvariant.diff(inventory: inventory.lanes, outcome: outcome)
        launchInvariantViolations = violations
        violations.forEach { note(LaneInvariant.line($0)) }
        note("LANE-INVARIANT-SUMMARY inventory=\(inventory.lanes.count) violations=\(violations.count)")
        let directory = diagnosticsDirectory, inventoryDirectory = journal.inventoryDirectory
        Task.detached(priority: .utility) {
            LaneInvariant.writeReport(violations: violations, inventory: inventory, directory: directory)
            QuitInventory.consume(directory: inventoryDirectory)
        }
    }

    /// Open lane tabs with no live chat to observe: each gets a record from its saved preferences (agent,
    /// account, recorded session) so the next launch reattaches it. Works off persisted tab state only, no
    /// process and no file read; the work-in-flight bit comes from the lane's chat object when one exists.
    private func idleLaneObservations(excluding covered: Set<String>, quit: Date) -> [LiveChatRelaunchPlan.Observed] {
        guard let model = lastModel, let path = model.commandemPath, !LiveSoak.enabled, !SeededDemoWorkspace.active
        else { return [] }
        let registry = ChatRegistry.shared
        var out: [LiveChatRelaunchPlan.Observed] = []
        for lane in InterruptedLaneSweep.openLanes(projects: Set(model.projects.map(\.name)))
        where !covered.contains(lane.namespace) && !AdmiralTab.isTab(namespace: lane.namespace)
            && !out.contains(where: { $0.namespace == lane.namespace }) {
            let descriptor = OpenChatTabMount(project: lane.project, preferenceKey: lane.namespace,
                agent: lane.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
            traceIdleSkip(lane, descriptor: descriptor)
            guard out.count < 100, ChatTabStore.isOpen(namespace: lane.namespace),
                  let config = ChatTabStartupConfiguration.read(descriptor), config.agent == lane.agent,
                  config.pick.first != "fresh", config.privacy.rawValue == "standard",
                  let session = InterruptedLaneSweep.recordedSession(for: config) else { continue }
            // Startup can mount a controller without attaching a session. Keep any record already
            // retained by the journal, and only add a new idle record for a session this controller attached.
            guard let chat = registry.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent),
                  chat.sessionID == session else { continue }
            let signals = chat.relaunchWorkSignals
            out.append(.init(project: lane.project, namespace: lane.namespace, agent: lane.agent,
                account: config.account, sessionID: session, live: false, midTurn: false,
                privacy: config.privacy.rawValue, quitAt: quit, workInFlight: signals.any))
        }
        return out
    }

    /// Instrument only (RelaunchLaneTrace): one line per open lane left out of the idle journal, at quit.
    private func traceIdleSkip(_ lane: InterruptedLaneSweep.Lane, descriptor: OpenChatTabMount) {
        let config = ChatTabStartupConfiguration.read(descriptor)
        let chat = ChatRegistry.shared.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent)
        guard let r = RelaunchLaneTrace.idleSkip(
            tabOpen: ChatTabStore.isOpen(namespace: lane.namespace), configMatches: config?.agent == lane.agent,
            fresh: config?.pick.first == "fresh", standardPrivacy: config?.privacy.rawValue == "standard",
            recordedSession: config.flatMap(InterruptedLaneSweep.recordedSession(for:)),
            chatExists: chat != nil, chatSession: chat?.sessionID) else { return }
        note(RelaunchLaneTrace.idleSkipLine(r, project: lane.project, namespace: lane.namespace, agent: lane.agent))
    }

    private func publish() {
        let extra = RelaunchJournalDedupe.unique(idleTabs, excluding: Array(observedTabs.values))
        let room = max(0, 128 - observedTabs.count)
        let tabs = (Array(observedTabs.values) + extra.prefix(room)).sorted {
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
        guard frozen, let model = lastModel, !LiveSoak.enabled, !SeededDemoWorkspace.active else { return }
        if let recoveryTask {
            Task {
                await recoveryTask.value
                recoverAfterFailedRelaunch()
            }
            return
        }
        // The journal owns the frozen records. New chats will report their
        // own observations without duplicating the drained chat objects.
        observedTabs.removeAll()
        frozen = false; cancelled = false; attempted = false
        note("CHAT-RELAUNCH reason=helper_failed_reopening_stopped_chats")
        resume(model: model, reopeningFailedRelaunch: true)
    }

    func resume(model: CommandemModel) {
        lastModel = model
        resume(model: model, reopeningFailedRelaunch: false)
    }

    private func resume(model: CommandemModel, reopeningFailedRelaunch: Bool) {
        guard !attempted, !cancelled, !frozen, !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let path = model.commandemPath, !model.projects.isEmpty else { return }
        attempted = true
        recoveryTask = Task {
            defer {
                recoveryTask = nil
                openPaneStartupGate()
                evaluateLaunchInvariants()
                launchInventoryComplete = true
                publishLaunchReportIfReady()
            }
            if !reopeningFailedRelaunch, launchInventory == nil {
                let directory = journal.inventoryDirectory
                switch await Task.detached(priority: .utility, operation: { QuitInventory.read(directory: directory) }).value {
                case .valid(let frame): launchInventory = frame
                case .refused(let why): note("QUIT-INVENTORY reason=read_refused detail=\(why)")
                case .missing, .expired: break
                }
            }
            let saved = if reopeningFailedRelaunch {
                await journal.takeForFailedRelaunch()
            } else {
                await journal.take()
            }
            // Staged operator notes are read off the main thread; they are work in flight for the lane they name.
            let staged = await Task.detached(priority: .utility) {
                RelaunchUndeliveredNotes.read(directory: AnnounceWatch.dir)
            }.value
            guard !Task.isCancelled, !cancelled, !frozen, model.commandemPath == path, !KillSentinel.active else {
                note("CHAT-RELAUNCH-SKIP reason=startup_cancelled_or_gated"); return
            }
            guard let journaled = saved, journaled.count <= 128 else {
                note("CHAT-RELAUNCH-SKIP reason=journal_read_failed_state_preserved")
                startUnjournaledAdmiral(previous: [], model: model, path: path)
                return
            }
            let previous = journaled.map {
                $0.merging(undeliveredNote: RelaunchUndeliveredNotes.pending(staged, project: $0.project, agent: $0.agent))
            }
            knownLanes = Dictionary(previous.map { ($0.namespace, $0) }, uniquingKeysWith: { first, _ in first })
            for tab in previous where tab.workInFlight == true || tab.midTurn {
                note("CHAT-RELAUNCH-WORK project=\(tab.project.debugDescription) namespace=\(tab.namespace.debugDescription) midTurn=\(tab.midTurn) work_in_flight=\(tab.workInFlight == true) live=\(tab.live)")
            }
            startUnjournaledAdmiral(previous: previous, model: model, path: path)
            let registry = ChatRegistry.shared
            let visible = ChatStartupHistory.visible(projects: Set(model.projects.map(\.name)))
            await registry.waitForStartupHistoryBeforeAutomaticStart(model: model,
                reopeningDrainedChats: reopeningFailedRelaunch)
            guard !Task.isCancelled, model.commandemPath == path, !KillSentinel.active else {
                note("CHAT-RELAUNCH-SKIP reason=history_wait_cancelled_or_gated"); return
            }
            let visibleNamespaces = ChatStartupHistory.visibleNamespaces(projects: Set(model.projects.map(\.name)))
            var configurations: [[Data]: (CommandemChat, ChatTabStartupConfiguration)] = [:]
            var current: [LiveChatRelaunchPlan.Current] = []
            let projects = Set(model.projects.map { Data($0.name.utf8) })
            let priorCounts = Dictionary(grouping: previous, by: { Array($0.identity.prefix(2)) }).mapValues(\.count)
            for tab in previous {
                guard projects.contains(Data(tab.project.utf8)), Self.isOpenForRecovery(namespace: tab.namespace),
                      Data(Self.projectForRecovery(namespace: tab.namespace).utf8) == Data(tab.project.utf8) else {
                    skip(tab, reason: "project_or_tab_closed")
                    journal.discard(project: tab.project, namespace: tab.namespace); continue
                }
                _ = registry.viewState(project: tab.project, key: tab.namespace)
                let descriptor = OpenChatTabMount(project: tab.project, preferenceKey: tab.namespace,
                    agent: tab.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
                let resolved = Self.reattachConfiguration(descriptor, tab: tab)
                guard let config = resolved.config,
                      let chat = (AdmiralTab.isTab(namespace: tab.namespace)
                        ? registry.chat(project: tab.project, key: tab.namespace, agent: tab.agent)
                        : registry.relaunchIdleChat(project: tab.project, key: tab.namespace, agent: tab.agent)),
                      Data(chat.registryPreferenceKey.utf8) == Data(tab.namespace.utf8),
                      Data(chat.registryProject.utf8) == Data(tab.project.utf8),
                      Data(chat.registryAgent.utf8) == Data(tab.agent.utf8) else {
                    let reason = resolved.config == nil ? resolved.reason : "chat_missing"
                    skip(tab, reason: reason)
                    // A tab with no controller yet still shows the notice: make one for an open tab.
                    showReattachFailure(chat: registry.existingChat(project: tab.project, key: tab.namespace, agent: tab.agent)
                                            ?? (AdmiralTab.isTab(namespace: tab.namespace)
                                                ? registry.chat(project: tab.project, key: tab.namespace, agent: tab.agent)
                                                : registry.relaunchIdleChat(project: tab.project, key: tab.namespace, agent: tab.agent)),
                                        config: ChatTabStartupConfiguration.read(descriptor),
                                        reason: reason)
                    // Keep the record: the conversation is still real, and the cause (a changed setting, a
                    // missing profile) may be fixed before the next launch. Each condition has its own reason.
                    continue
                }
                guard priorCounts[Array(tab.identity.prefix(2))] == 1 else {
                    skip(tab, reason: "ambiguous_identity")
                    journal.discard(project: tab.project, namespace: tab.namespace)
                    continue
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
                    if !ownsAdmiralLaunchWake(for: chat), tab.midTurn,
                       tab.awaitingDecision != true, tab.quotaBlocked != true, chat.relaunchTurnGuard == nil {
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
                var tabState = LiveChatRelaunchPlan.Current(project: config.project, namespace: config.key, agent: config.agent,
                    account: config.account, open: true, privacy: config.privacy.rawValue,
                    stopped: !chat.canStartMountedNamedAnnounce || chat.relaunchTurnGuard == .stopped, accountAvailable: true,
                    quotaBlocked: chat.quotaHold != nil || CommandemChat.autoContinueQuotaHalt(chat.rateLimit?.severity),
                    visible: visibleNamespaces
                        .contains { Data($0.utf8) == Data(tab.namespace.utf8) })
                tabState.isAdmiral = AdmiralTab.isTab(namespace: config.key)
                if !tabState.stopped, tab.quotaBlocked == true, !cancelled, !frozen {
                    tabState.pendingQuotaSession = await chat.restoreRelaunchQuota(tab, configuration: config)
                    tabState.quotaBlocked = tabState.quotaBlocked || tabState.pendingQuotaSession != nil
                }
                current.append(tabState)
            }
            guard !Task.isCancelled, !cancelled, !frozen else { return }
            let decisions = LiveChatRelaunchPlan.select(observed: previous, current: current,
                restartMode: RelaunchResumePrefs.enabled(TestPrefsOverride.defaults) ? "all" : "off",
                killed: KillSentinel.active)
            if !previous.isEmpty && decisions.isEmpty {
                note("CHAT-RELAUNCH-SKIP reason=no_eligible_tab")
            }
            for decision in decisions where !AdmiralTab.isTab(namespace: decision.observation.namespace) {
                if case .timerOnly = decision { continue }
                launchExpected.insert(decision.observation.namespace)
            }
            let selected = Set(decisions.map { $0.observation.identity })
            for tab in previous where configurations[tab.identity] != nil && !selected.contains(tab.identity) {
                skip(tab, reason: "policy_or_ambiguous_identity_refused_record_retired")
                journal.discard(project: tab.project, namespace: tab.namespace)
            }
            var targets: [Target] = []
            for decision in decisions {
                switch decision {
                case .interrupted(let tab):
                    skip(tab, reason: "exact_saved_session_missing")
                    configurations[tab.identity]?.0.showRelaunchInterruption("There is no exact saved session for the previous live chat. Select a conversation to reconnect; no latest session was guessed.")
                    journal.discard(project: tab.project, namespace: tab.namespace)
                case .timerOnly(let target):
                    if AdmiralTab.isTab(namespace: target.observation.namespace) {
                        launchUnavailable = .quota(reset: nil)
                        launchAdmiral = configurations[target.observation.identity]?.0
                    }
                    note("CHAT-RELAUNCH reason=quota_timer_rearmed")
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
            // Run the dedicated Admiral before the visibility queue can promote
            // ordinary tabs. Quota-only decisions above re-arm without sending.
            if let index = targets.firstIndex(where: { AdmiralTab.isTab(namespace: $0.configuration.key) }) {
                let admiral = targets.remove(at: index)
                admiral.chat.markRelaunchReconnecting()
                await self.run(admiral, model: model)
            }
            openPaneStartupGate()
            guard !Task.isCancelled, !cancelled, !frozen, !KillSentinel.active else { return }
            // The planner orders eligible tabs. A tab opened while queued can move to the front.
            // RelaunchStartPolicy.maxConcurrentReadiness starts await provider readiness at once.
            for target in targets { target.chat.markRelaunchReconnecting() }
            let byNamespace = Dictionary(targets.map { ($0.configuration.key, $0) }, uniquingKeysWith: { first, _ in first })
            startQueue = RelaunchStartQueue(
                items: targets.map { RelaunchStartItem(namespace: $0.configuration.key,
                    lastUsed: nil) },
                selected: ChatStartupHistory.visibleNamespaces(projects: Set(model.projects.map(\.name))))
            await RelaunchStartPolicy.runStaggered(
                next: { self.startQueue.next().flatMap { byNamespace[$0.namespace] } },
                work: { target in await self.run(target, model: model) })
            await self.sweepUnopenedInterruptedLanes(model: model, path: path)
            launchPassCompleted = true
        }
    }

    /// Crash-marked lanes whose tab was never opened this launch still get their Continue decision: they start
    /// here (startup work, not a view body) and the chat's ready handler decides.
    private func sweepUnopenedInterruptedLanes(model: CommandemModel, path: String) async {
        guard !Task.isCancelled, !cancelled, !frozen, !KillSentinel.active, model.commandemPath == path else { return }
        let open = InterruptedLaneSweep.openLanes(projects: Set(model.projects.map(\.name)))
        let lanes = await InterruptedLaneSweep.run(open: open, isMarked: InterruptedLaneSweep.isMarked,
                                                   isRunning: InterruptedLaneSweep.isRunning,
                                                   start: { await InterruptedLaneSweep.startLane($0, path: path) })
        for lane in lanes where !AdmiralTab.isTab(namespace: lane.namespace) {
            launchExpected.insert(lane.namespace)
            if ChatRegistry.shared.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent)?.canAcceptNamedAnnounce == true {
                launchRestored.insert(lane.namespace)
            }
        }
        let marked = open.filter(InterruptedLaneSweep.isMarked)
        note(RelaunchLaneTrace.sweepLine(lanes: lanes.count, open: open.count, marked: marked.count,
                                         running: marked.filter(InterruptedLaneSweep.isRunning).count))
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
        launchSkipReasons[tab.namespace] = reason
        note("CHAT-RELAUNCH-SKIP project=\(tab.project.debugDescription) namespace=\(tab.namespace.debugDescription) reason=\(reason)")
    }
    private static func permits(_ config: ChatTabStartupConfiguration, exact: String) -> Bool {
        if Data((config.resume ?? "").utf8) == Data(exact.utf8) { return true }
        return config.pick == ["auto"] && (config.resume == nil || config.resume == "@latest")
    }
    /// The dedicated panel has no strip entry. Without a journal row, use
    /// only the tab's own selection and never infer the project's latest chat.
    private func startUnjournaledAdmiral(previous: [LiveChatRelaunchPlan.Observed],
                                        model: CommandemModel, path: String) {
        let projects = model.projects.map(\.name)
        guard bootstrapUnjournaledAdmiral else { return }
        guard let host = AdmiralTab.hostProject(in: projects) else {
            noteAdmiralBootstrap(tab: nil, session: nil, outcome: "host_unavailable")
            openPaneStartupGate()
            return
        }
        let namespace = AdmiralTab.ensureNamespace(host: host)
        if let saved = previous.first(where: { Data($0.namespace.utf8) == Data(namespace.utf8) }) {
            noteAdmiralBootstrap(tab: namespace, session: saved.sessionID, outcome: "journal_selected")
            return
        }
        defer { openPaneStartupGate() }
        let project = Self.projectForRecovery(namespace: namespace)
        guard projects.contains(project) else {
            noteAdmiralBootstrap(tab: namespace, session: nil, outcome: "project_unavailable")
            return
        }
        let registry = ChatRegistry.shared
        let state = registry.viewState(project: project, key: namespace)
        let mount = OpenChatTabMount(project: project, preferenceKey: namespace, agent: state.chatAgent,
            chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
        guard let config = ChatTabStartupConfiguration.read(mount) else {
            noteAdmiralBootstrap(tab: namespace, session: nil, outcome: "configuration_refused")
            return
        }
        let chat = registry.chat(project: project, key: namespace, agent: config.agent)
        guard chat.canStartMountedNamedAnnounce else {
            noteAdmiralBootstrap(tab: namespace, session: chat.sessionID,
                                 outcome: chat.isRunning ? "existing_process" : "start_unavailable")
            return
        }
        let generation = chat.generation
        let session = config.resume == "@latest" ? nil : config.resume
        launchAdmiral = chat
        trackAdmiralStart(config, generation: generation &+ 1, session: session)
        config.start(chat, expectedGeneration: generation, permitImplicitLatest: false)
        if chat.generation != generation &+ 1 {
            noteAdmiralBootstrap(tab: namespace, session: session, outcome: "start_refused")
            launchUnavailable = .exited
        }
    }

    private func trackAdmiralStart(_ config: ChatTabStartupConfiguration, generation: Int, session: String?) {
        guard admiralAttempt == nil,
              case .start(let id)? = admiralBootstrap.start(at: Date()).first else { return }
        admiralAttempt = (id, generation, config, session)
        noteAdmiralBootstrap(tab: config.key, session: session, outcome: "starting")
        launchReadinessDeadline?.cancel()
        launchReadinessDeadline = Task { @MainActor [weak self] in
            do { try await Task.sleep(for: RelaunchReadinessWatch.deadline) } catch { return }
            guard let self, self.admiralAttempt?.id == id, self.launchReadyGeneration != generation else { return }
            self.launchUnavailable = .readinessTimeout
            self.publishLaunchReportIfReady()
        }
    }

    func ownsAdmiralLaunchWake(for chat: CommandemChat) -> Bool {
        Self.active === self && AdmiralTab.isTab(namespace: chat.registryPreferenceKey)
            && admiralAttempt?.generation == chat.generation && !launchReportPublished
    }

    private func publishLaunchReportIfReady() {
        guard Self.active === self, launchInventoryComplete, !launchReportPublished,
              !cancelled, !frozen, !KillSentinel.active else { return }
        let ready = launchAdmiral?.generation == launchReadyGeneration && launchAdmiral?.canAcceptNamedAnnounce == true
        let outcome: AdmiralLaunchReport.Outcome
        if ready {
            outcome = .online(restored: launchRestored.intersection(launchExpected).count, expected: launchExpected.count)
        } else if let launchUnavailable {
            outcome = .unavailable(launchUnavailable)
        } else { return }

        launchReportPublished = true
        let report = AdmiralLaunchReport(outcome: outcome,
            pendingWakes: AdmiralWakeDeliverer.shared.pendingWakeCount,
            ownerSteps: AdmiralStepsStore.shared.observedStepCount,
            laneProblems: launchInvariantViolations)
        if self === Self.shared { AdmiralLaunchGreetingStore.shared.show(report) }
        guard let chat = launchAdmiral else { return }
        chat.showAdmiralLaunchReport(report.greeting)
        if ready, let generation = launchReadyGeneration, let attempt = admiralAttempt {
            let requested = attempt.config.resume == "@latest" ? nil : attempt.config.resume
            let session = requested ?? attempt.session
            let mayContinue = launchInterrupted
            _ = chat.scheduleAdmiralLaunchWake(report.wake(interrupted: mayContinue),
                session: session, expectedGeneration: generation)
        }
    }

    private func noteAdmiralBootstrap(tab: String?, session: String?, outcome: String) {
        note("ADMIRAL-BOOTSTRAP order=1 tab=\((tab ?? "unknown").debugDescription) session=\((session ?? "none").debugDescription) outcome=\(outcome)")
    }

    private func openPaneStartupGate() {
        if Self.active === self { AdmiralPaneStartupGate.shared.open() }
    }

    private func stopAdmiralSupervision() {
        admiralBootstrap.stop()
        launchReadinessDeadline?.cancel()
        admiralRetry?.cancel()
        admiralRetry = nil
        admiralAttempt = nil
    }

    func admiralProcessExited(_ chat: CommandemChat, generation: Int, midTurn: Bool) {
        guard !cancelled, !frozen, !KillSentinel.active,
              let attempt = admiralAttempt, attempt.generation == generation,
              AdmiralTab.isTab(namespace: chat.registryPreferenceKey),
              attempt.config.key == chat.registryPreferenceKey else { return }
        let reason: AdmiralBootstrap.Unavailability
        if let hold = chat.quotaHold { reason = .quota(reset: hold.resetsAt) }
        else if chat.lastErrorClass == .signIn { reason = .signInRequired }
        else { reason = .exited }
        let actions = admiralBootstrap.processFailed(attempt: attempt.id, reason: reason, at: Date())
        admiralAttempt = nil
        launchAdmiral = chat
        launchUnavailable = reason
        launchReadyGeneration = nil
        for action in actions {
            switch action {
            case .showUnavailable(let reason):
                launchUnavailable = reason
                switch reason {
                case .quota: chat.notice = "Admiral unavailable: quota exhausted. Check the quota reset in the Admiral tab."
                case .signInRequired: chat.notice = "Admiral unavailable: sign-in required. Connect the selected account."
                case .crashLoop: chat.notice = "Admiral unavailable: repeated exits. Open the Admiral tab to retry."
                default: chat.notice = "Admiral unavailable: the chat process ended. Check the Admiral tab."
                }
                if let line = chat.notice {
                    chat.showRelaunchReattachFailure(line, reopen: { AdmiralWakeWiring.openPanel() })
                }
            case .retry(let at):
                // The chat's persisted quota timer owns quota continuation.
                // A second retry here could race its exact-session claim.
                if case .quota = reason { continue }
                let nextGeneration = chat.generation
                admiralRetry = Task { @MainActor [weak self, weak chat] in
                    try? await Task.sleep(for: .seconds(max(0, at.timeIntervalSinceNow)))
                    guard let self, let chat, !Task.isCancelled, !self.cancelled, !self.frozen,
                          !KillSentinel.active, chat.generation == nextGeneration, !chat.isRunning,
                          chat.relaunchTurnGuard != .stopped, chat.pendingConfirm == nil, chat.pendingPlan == nil,
                          chat.quotaHold == nil,
                          let session = attempt.session, !session.isEmpty, session != "@latest", session != "latest",
                          let current = ChatTabStartupConfiguration.read(.init(project: attempt.config.project,
                              preferenceKey: attempt.config.key, agent: attempt.config.agent, chatStarted: false,
                              ephemeral: false, fileTab: false, commandemPath: attempt.config.path)),
                          current.selectionSettings == attempt.config.selectionSettings,
                          case .start(let id)? = self.admiralBootstrap.advance(to: Date()).first else { return }
                    self.admiralAttempt = (id, nextGeneration &+ 1, current, session)
                    current.start(chat, exactResume: session, expectedGeneration: nextGeneration,
                                  resumeInterrupted: midTurn)
                }
            case .restoreFallback:
                // Core beta uses deterministic fleet restore on launch; it
                // already runs independently of Admiral readiness.
                break
            case .start:
                break
            }
        }
        publishLaunchReportIfReady()
    }

    private static func projectForRecovery(namespace: String) -> String {
        if AdmiralTab.isTab(namespace: namespace), let prefix = namespace.split(separator: "\u{1}", maxSplits: 1).first {
            return String(prefix)
        }
        return ChatRegistry.projectName(forPaneKey: ChatRegistry.basePaneKey(namespace))
    }

    private static func isOpenForRecovery(namespace: String) -> Bool {
        AdmiralTab.isTab(namespace: namespace) || ChatTabStore.isOpen(namespace: namespace)
    }

    /// Reads the tab's startup configuration for recovery and names why not. An account change is refused:
    /// the owner may have switched accounts on purpose (quota, privacy), so recovery never starts a child on
    /// the old account. The tab shows a notice with Continue on the new account instead.
    private static func reattachConfiguration(_ descriptor: OpenChatTabMount, tab: LiveChatRelaunchPlan.Observed)
        -> (config: ChatTabStartupConfiguration?, reason: String) {
        if let base = ChatTabStartupConfiguration.read(descriptor) {
            guard Data(base.agent.utf8) == Data(tab.agent.utf8) else { return (nil, "agent_changed") }
            guard base.pick.first != "fresh" else { return (nil, "pick_changed") }
            guard Data(base.account.utf8) == Data(tab.account.utf8) else { return (nil, "account_changed") }
            return (base, "")
        }
        guard let state = ChatRegistry.shared.existingViewState(key: tab.namespace) else { return (nil, "chat_state_missing") }
        if Data(state.chatAgent.utf8) != Data(tab.agent.utf8) { return (nil, "agent_changed") }
        if PrivacyModePrefs.effective(project: tab.project, paneKey: tab.namespace).usesEphemeralRetention {
            return (nil, "privacy_changed")
        }
        return (nil, "profile_missing")
    }

    private func isCurrent(_ target: Target, model: CommandemModel) -> Bool {
        let config = target.configuration
        guard !Task.isCancelled, !frozen, !KillSentinel.active, model.commandemPath == config.path,
              model.projects.contains(where: { Data($0.name.utf8) == Data(config.project.utf8) }),
              Self.isOpenForRecovery(namespace: config.key),
              ChatRegistry.shared.existingChat(project: config.project, key: config.key, agent: config.agent) === target.chat,
              let current = ChatTabStartupConfiguration.read(.init(project: config.project, preferenceKey: config.key,
                agent: config.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: config.path)),
              current.selectionSettings == config.selectionSettings, Self.permits(current, exact: target.resume.exactSessionID)
        else { return false }
        return true
    }
    private func run(_ target: Target, model: CommandemModel) async {
        let chat = target.chat, config = target.configuration
        defer { chat.clearRelaunchReconnecting() }
        guard isCurrent(target, model: model), chat.generation == target.generation,
              chat.canStartMountedNamedAnnounce else {
            skip(target.resume.observation, reason: "prestart_state_changed")
            showReattachFailure(chat: chat, config: config, reason: "prestart_state_changed"); return
        }
        // Spawn to provider-ready, logged so the next diagnosis can name slow sessions by size.
        let spawnedAt = ContinuousClock.now
        if AdmiralTab.isTab(namespace: config.key) {
            launchAdmiral = chat
            trackAdmiralStart(config, generation: target.generation &+ 1, session: target.resume.exactSessionID)
        }
        note("RELAUNCH-RESTORE step=start tab=\(config.key.debugDescription) session=\(target.resume.exactSessionID.debugDescription)")
        config.start(chat, exactResume: target.resume.exactSessionID, expectedGeneration: target.generation)
        if AdmiralTab.isTab(namespace: config.key) { openPaneStartupGate() }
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
        guard chat.generation == startedGeneration else {
            if AdmiralTab.isTab(namespace: config.key) {
                noteAdmiralBootstrap(tab: config.key, session: target.resume.exactSessionID, outcome: "start_refused")
            }
            skip(target.resume.observation, reason: "start_refused")
            return
        }
        chat.rememberRelaunchActivity(target.resume.observation.lastTurnAt)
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
                if chat.notice?.hasPrefix("Admiral unavailable:") != true {
                    showReattachFailure(chat: chat, config: config, reason: "started_state_changed")
                }
                return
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
                if AdmiralTab.isTab(namespace: config.key), ownsAdmiralLaunchWake(for: chat) {
                    launchInterrupted = target.resume.continueInterruptedTurn
                    chat.controlKey = config.controlKey(checkScopeID: chat.checkScopeID)
                    note("CHAT-RELAUNCH project=\(config.project.debugDescription) namespace=\(config.key.debugDescription) reason=exact_session_reattached")
                    return
                }
                if !AdmiralTab.isTab(namespace: config.key) { launchRestored.insert(config.key) }
                // Recorded at relaunch admission (midTurn), not guessed now. The policy owns every "never".
                let enabled = AdmiralTab.isTab(namespace: config.key)
                    || RelaunchResumePrefs.enabled(TestPrefsOverride.defaults)
                let interrupted = target.resume.continueInterruptedTurn || (!enabled
                    && (target.resume.observation.midTurn || target.resume.observation.workInFlight == true)
                    && target.resume.observation.awaitingDecision != true)
                let decision = interrupted
                    ? RelaunchResumePolicy.decide(chat.relaunchResumeFacts(interrupted: true, enabled: enabled)) : .none(.notInterrupted)
                // Claude stream-json is silent until its first stdin, so its session id cannot
                // confirm before a continuation. The exact `--resume <id>` hello (checked by
                // exactResumedSessionReady above) is the admission; init is verified afterward
                // and a differing id stops the chat with a visible notice.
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
