import Foundation

/// Relaunch decision for every restored lane, not only the opened one.
///
/// Trigger (owner report): after a relaunch a chat tab offered Continue only once the tab was opened.
/// Mechanism: the crash-orphan path (`ChatInterruptedPrefs`, marked by the process ledger) is consumed by
/// `CommandemChat.applyInterruptedNoticeIfAny` at the chat's `ready` event, and a restored tab only starts
/// when its view mounts. The planned-relaunch path starts every journaled tab; the marked path had no such
/// sweep, so an unopened marked tab never reached its Continue decision.
/// Change: after startup recovery, start every open, marked, not-yet-running lane through the same guarded
/// start. The existing ready handler then makes the one decision (transcript read off the main thread,
/// `UnplannedResumePolicy`), so opened and unopened tabs share one policy.
@MainActor
enum InterruptedLaneSweep {
    struct Lane: Equatable {
        let project: String
        let namespace: String
        let agent: String
    }

    /// Lanes that still need their decision: marked as interrupted and with no running chat.
    static func pending(open: [Lane], isMarked: (Lane) -> Bool, isRunning: (Lane) -> Bool) -> [Lane] {
        var seen: [Lane] = []
        for lane in open where !seen.contains(lane) {
            seen.append(lane)
        }
        return seen.filter { isMarked($0) && !isRunning($0) }
    }

    /// Every open conversation tab, from the persisted tab records (no process, no render path).
    static func openLanes(projects: Set<String>) -> [Lane] {
        var lanes: [Lane] = []
        for (paneKey, state) in ChatTabModel.shared.states.sorted(by: { $0.key < $1.key }) {
            let project = ChatRegistry.projectName(forPaneKey: paneKey)
            guard projects.contains(project) else { continue }
            for id in state.ids where state.fileTab(id) == nil {
                let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: paneKey)
                let agent = ChatRegistry.shared.viewState(project: project, key: namespace).chatAgent
                lanes.append(Lane(project: project, namespace: namespace, agent: agent))
            }
        }
        return lanes
    }

    static func isMarked(_ lane: Lane) -> Bool {
        ChatInterruptedPrefs.isMarked(for: ChatRegistry.chatStorageKey(for: lane.namespace, agent: lane.agent))
    }

    static func isRunning(_ lane: Lane) -> Bool {
        ChatRegistry.shared.existingChat(project: lane.project, key: lane.namespace, agent: lane.agent)?.isRunning ?? false
    }

    /// Starts one lane through the same guarded start the planned relaunch uses. The chat's own `ready`
    /// handler then makes the decision, so this adds no second policy.
    static func startLane(_ lane: Lane, path: String) async {
        let registry = ChatRegistry.shared
        let descriptor = OpenChatTabMount(project: lane.project, preferenceKey: lane.namespace,
            agent: lane.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
        guard ChatTabStore.isOpen(namespace: lane.namespace),
              let config = ChatTabStartupConfiguration.read(descriptor), config.agent == lane.agent,
              config.pick.first != "fresh",
              let chat = registry.relaunchIdleChat(project: lane.project, key: lane.namespace, agent: lane.agent),
              !chat.isRunning,
              let session = recordedSession(for: config) else {
            ChatTrace.note("INTERRUPTED-SWEEP skip project=\(lane.project) namespace=\(lane.namespace) agent=\(lane.agent)")
            return
        }
        ChatTrace.note("INTERRUPTED-SWEEP start project=\(lane.project) namespace=\(lane.namespace) agent=\(lane.agent)")
        config.start(chat, exactResume: session, expectedGeneration: chat.generation)
        // Hold the stagger slot until the lane is ready, exits, or 30 seconds pass.
        for _ in 0..<150 {
            if chat.canAcceptNamedAnnounce || !chat.isRunning { return }
            try? await Task.sleep(for: .milliseconds(200))
        }
    }

    /// The crash mark is lane-scoped, but the saved conversation is also
    /// account-scoped. A default-account record cannot reattach a named account.
    private static func recordedSession(for config: ChatTabStartupConfiguration) -> String? {
        let key = AgentAccountPrefs.sessionPreferenceKey(config.key, agent: config.agent, account: config.account)
        guard let session = ChatLiveSessionPrefs.id(for: config.project, agent: config.agent, preferenceKey: key),
              session != "@latest", session != "latest" else { return nil }
        return session
    }

    /// Starts every pending lane, never more than `RelaunchStartPolicy.maxConcurrentReadiness` in flight
    /// (the planned relaunch's own stagger, shared through `runStaggered`). A lane stays in flight until
    /// `start` returns, so `start` should wait for the lane's readiness.
    @discardableResult
    static func run(open: [Lane], isMarked: (Lane) -> Bool, isRunning: (Lane) -> Bool,
                    start: @escaping @MainActor (Lane) async -> Void) async -> [Lane] {
        let lanes = pending(open: open, isMarked: isMarked, isRunning: isRunning)
        var queue = lanes[...]
        await RelaunchStartPolicy.runStaggered(next: { queue.popFirst() }, work: start)
        return lanes
    }
}
