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

    /// The five checks that gate a sweep start, in the order they run. Each failure has one named reason, so
    /// the log says which check failed instead of one undifferentiated (owner request) (owner diagnosis 2026-12-09: the
    /// Coordinator tab was skipped at two relaunches and the log could not say why).
    enum SkipReason: String, CaseIterable, Equatable {
        case tabClosed = "tab_closed"
        case configUnreadableOrAgentChanged = "config_unreadable_or_agent_changed"
        case freshSelected = "fresh_selected"
        case noIdleChatAvailable = "no_idle_chat_available"
        case noRecordedSession = "no_recorded_session"
    }

    /// The first failing check, or nil when the lane may start. Autoclosures keep the order and the
    /// short-circuit of the old guard chain (a later check has side effects, so it never runs after a failure).
    static func decide(tabOpen: @autoclosure () -> Bool, configMatches: @autoclosure () -> Bool,
                       notFresh: @autoclosure () -> Bool, idleChatAvailable: @autoclosure () -> Bool,
                       sessionRecorded: @autoclosure () -> Bool) -> SkipReason? {
        if !tabOpen() { return .tabClosed }
        if !configMatches() { return .configUnreadableOrAgentChanged }
        if !notFresh() { return .freshSelected }
        if !idleChatAvailable() { return .noIdleChatAvailable }
        if !sessionRecorded() { return .noRecordedSession }
        return nil
    }

    /// One log line per skip: the named reason and the lane identity.
    static func skipLine(_ reason: SkipReason, lane: Lane) -> String {
        "INTERRUPTED-SWEEP skip reason=\(reason.rawValue) project=\(lane.project) namespace=\(lane.namespace) "
            + "agent=\(lane.agent) admiral=\(AdmiralTab.isTab(namespace: lane.namespace))"
    }

    /// Starts one lane through the same guarded start the planned relaunch uses. The chat's own `ready`
    /// handler then makes the decision, so this adds no second policy.
    static func startLane(_ lane: Lane, path: String) async {
        let registry = ChatRegistry.shared
        let descriptor = OpenChatTabMount(project: lane.project, preferenceKey: lane.namespace,
            agent: lane.agent, chatStarted: false, ephemeral: false, fileTab: false, commandemPath: path)
        var config: ChatTabStartupConfiguration?
        var idle: CommandemChat?
        var session: String?
        let reason = decide(
            tabOpen: ChatTabStore.isOpen(namespace: lane.namespace),
            configMatches: { config = ChatTabStartupConfiguration.read(descriptor); return config?.agent == lane.agent }(),
            notFresh: config?.pick.first != "fresh",
            idleChatAvailable: {
                idle = registry.relaunchIdleChat(project: lane.project, key: lane.namespace, agent: lane.agent)
                return idle.map { !$0.isRunning } ?? false
            }(),
            sessionRecorded: { session = config.flatMap(recordedSession(for:)); return session != nil }())
        guard reason == nil, let config, let chat = idle, let session else {
            ChatTrace.note(skipLine(reason ?? .noRecordedSession, lane: lane))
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
    static func recordedSession(for config: ChatTabStartupConfiguration) -> String? {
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

/// INSTRUMENT (Mission m-9c2df512): why an open lane is not carried across a relaunch. Trigger: after the
/// 2026-12-10 03:02Z relaunch, open lanes whose chat never started (the side lane, a Grok lane) were not
/// resumed and the sweep logged lanes=0. Proven for that relaunch: the quitting build predated idle-lane
/// journaling (157c179d3), so only live tabs were journaled, and a never-started lane has no process, so the
/// ledger never crash-marks it. Not proven for the current build: a lane neither started this launch nor
/// already in the journal is still dropped by the exact-session guard 157c179d3 added on purpose (it stops a
/// generation-zero controller from being journaled as attached). These lines name each lane's reason so the
/// next relaunch convicts or clears that path instead of guessing.
enum RelaunchLaneTrace {
    enum IdleSkip: String, Equatable {
        case tabClosed = "tab_closed"
        case configUnreadableOrAgentChanged = "config_unreadable_or_agent_changed"
        case freshSelected = "fresh_selected"
        case notStandardPrivacy = "not_standard_privacy"
        case noRecordedSession = "no_recorded_session"
        /// No chat controller exists for the lane this launch: it was never started.
        case neverStartedThisLaunch = "never_started_this_launch"
        /// A controller exists but has not attached the recorded session (the 157c179d3 guard).
        case sessionNotAttached = "session_not_attached"
    }

    /// Pure: the first reason an open lane gets no idle journal record, or nil when it gets one. Mirrors the
    /// guard order in LiveChatRelaunchRecovery.idleLaneObservations.
    static func idleSkip(tabOpen: Bool, configMatches: Bool, fresh: Bool, standardPrivacy: Bool,
                         recordedSession: String?, chatExists: Bool, chatSession: String?) -> IdleSkip? {
        if !tabOpen { return .tabClosed }
        if !configMatches { return .configUnreadableOrAgentChanged }
        if fresh { return .freshSelected }
        if !standardPrivacy { return .notStandardPrivacy }
        guard let recordedSession else { return .noRecordedSession }
        if !chatExists { return .neverStartedThisLaunch }
        if chatSession != recordedSession { return .sessionNotAttached }
        return nil
    }

    static func idleSkipLine(_ r: IdleSkip, project: String, namespace: String, agent: String) -> String {
        "CHAT-RELAUNCH-IDLE-SKIP reason=\(r.rawValue) project=\(project) namespace=\(namespace) agent=\(agent)"
    }

    /// The sweep's count line, so lanes=0 says whether nothing was open, nothing was marked, or every marked
    /// lane was already running.
    static func sweepLine(lanes: Int, open: Int, marked: Int, running: Int) -> String {
        "CHAT-RELAUNCH reason=interrupted_lane_sweep lanes=\(lanes) open=\(open) marked=\(marked) marked_running=\(running)"
    }
}
