import Foundation

/// Previous-live recovery is independent of auto-continue arming and mailbox
/// authority. The private frame is consumed before any asynchronous startup.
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

    init(journal: LiveChatRelaunchJournal, trace: ((String) -> Void)? = nil) {
        self.journal = journal; self.trace = trace
    }
    func prepare() { journal.prepare() }
    func cancelAutomaticRecovery() {
        cancelled = true; recoveryTask?.cancel()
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
            observedTabs[key] = tab
        } else if !frozen || chat.relaunchPrivacyForbidsRetention {
            observedTabs.removeValue(forKey: key)
        }
        publish()
    }
    func stopped(_ chat: CommandemChat, preserveForQuit: Bool) {
        guard !(frozen && preserveForQuit) else { return }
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
    func resume(model: CommandemModel) {
        guard !attempted, !cancelled, !frozen, !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let path = model.commandemPath, !model.projects.isEmpty else { return }
        attempted = true
        recoveryTask = Task {
            defer { recoveryTask = nil }
            guard let previous = await journal.take(), previous.count <= 128,
                  !Task.isCancelled, model.commandemPath == path, !KillSentinel.active else { return }
            let registry = ChatRegistry.shared
            let visible = ChatStartupHistory.visible(projects: Set(model.projects.map(\.name)))
            await registry.waitForStartupHistoryBeforeAutomaticStart(model: model)
            guard !Task.isCancelled, model.commandemPath == path, !KillSentinel.active else { return }
            var configurations: [[Data]: (CommandemChat, ChatTabStartupConfiguration)] = [:]
            var current: [LiveChatRelaunchPlan.Current] = []
            let projects = Set(model.projects.map { Data($0.name.utf8) })
            for tab in previous {
                guard projects.contains(Data(tab.project.utf8)), ChatTabStore.isOpen(namespace: tab.namespace),
                      Data(ChatRegistry.projectName(forPaneKey: ChatRegistry.basePaneKey(tab.namespace)).utf8) == Data(tab.project.utf8) else { continue }
                _ = registry.viewState(project: tab.project, key: tab.namespace)
                let descriptor = OpenChatTabMount(project: tab.project, preferenceKey: tab.namespace,
                    agent: tab.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
                guard let config = ChatTabStartupConfiguration.read(descriptor),
                      config.agent == tab.agent, Data(config.account.utf8) == Data(tab.account.utf8),
                      config.pick.first != "fresh",
                      let chat = registry.relaunchIdleChat(project: tab.project, key: tab.namespace, agent: tab.agent),
                      Data(chat.registryPreferenceKey.utf8) == Data(tab.namespace.utf8),
                      Data(chat.registryProject.utf8) == Data(tab.project.utf8),
                      Data(chat.registryAgent.utf8) == Data(tab.agent.utf8) else { continue }
                if chat.isRunning {
                    note("CHAT-RELAUNCH project=\(tab.project.debugDescription) namespace=\(tab.namespace.debugDescription) reason=existing_process_preserved")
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
                restartMode: ChatAutoContinuePrefs.restartMode, killed: KillSentinel.active)
            var targets: [Target] = []
            for decision in decisions {
                switch decision {
                case .interrupted(let tab):
                    configurations[tab.identity]?.0.showRelaunchInterruption("There is no exact saved session for the previous live chat. Select a conversation to reconnect; no latest session was guessed.")
                case .resume(let resume):
                    guard let (chat, config) = configurations[resume.observation.identity],
                          Self.permits(config, exact: resume.exactSessionID) else { continue }
                    if let candidate = visible.first(where: { Data($0.namespace.utf8) == Data(config.key.utf8) }),
                       !chat.admitsRelaunchHistory(candidate, path: path) {
                        chat.showRelaunchInterruption("Saved history could not be admitted for the exact previous conversation. Reconnect manually.")
                        continue
                    }
                    targets.append(Target(chat: chat, configuration: config, resume: resume, generation: chat.generation))
                }
            }
            // At most two starts await provider readiness. Completion of a
            // ready start releases its slot; live chats are not terminated.
            await withTaskGroup(of: Void.self) { group in
                for (index, target) in targets.enumerated() {
                    if index >= 2 { await group.next() }
                    group.addTask { await self.run(target, model: model) }
                }
                await group.waitForAll()
            }
        }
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
              chat.canStartMountedNamedAnnounce else { return }
        config.start(chat, exactResume: target.resume.exactSessionID, expectedGeneration: target.generation)
        let startedGeneration = target.generation &+ 1
        for _ in 0..<150 {
            guard isCurrent(target, model: model), chat.generation == startedGeneration else { return }
            guard chat.isRunning else {
                chat.showRelaunchInterruption("Automatic recovery could not confirm the exact previous conversation. Reconnect manually; the recovery attempt will not be repeated.")
                return
            }
            if chat.canAcceptNamedAnnounce {
                guard chat.exactResumedSessionReady(target.resume.exactSessionID) else {
                    chat.showRelaunchInterruption("The previous live session was not confirmed. No continuation was sent."); return
                }
                let mode = ChatAutoContinuePrefs.restartMode
                let continuationAllowed = mode == "all" || (mode == "current" && ChatStartupHistory.visibleNamespaces(
                    projects: Set(model.projects.map(\.name))).contains { Data($0.utf8) == Data(config.key.utf8) })
                let wantsContinuation = target.resume.continueInterruptedTurn && continuationAllowed
                    && ChatAutoContinuePrefs.isArmed(for: config.project)
                // Claude hello follows only a bounded refusal peek. It permits
                // reattachment, not an automatic input before native init.
                if wantsContinuation, config.agent == "claude", chat.sessionID == nil {
                    chat.showRelaunchInterruption("Session reattached, but \(ChatAgentPrefs.label(config.agent)) has not confirmed its session. No automatic message was sent. Reconnect manually.")
                    return
                }
                let claimed = wantsContinuation ? await journal.claimContinuation(target.resume.observation) : false
                guard isCurrent(target, model: model), chat.generation == startedGeneration else { return }
                let continued = claimed && chat.sendRelaunchContinuation(
                    session: target.resume.exactSessionID, expectedGeneration: startedGeneration)
                if wantsContinuation && !continued {
                    chat.notice = "Session reattached. An automatic continuation was already attempted or could not be recorded safely; no message was sent."
                }
                chat.controlKey = config.controlKey(checkScopeID: chat.checkScopeID)
                note("CHAT-RELAUNCH project=\(config.project.debugDescription) namespace=\(config.key.debugDescription) reason=\(continued ? "mid_turn_continuation_attempted" : "exact_session_reattached")")
                return
            }
            do { try await Task.sleep(for: .milliseconds(200)) } catch { return }
        }
        chat.showRelaunchInterruption("The exact previous conversation did not become ready. Reconnect manually; the recovery attempt will not be repeated.")
    }
    func waitForCompletion() async { await recoveryTask?.value }
}
