import Foundation

/// A native in-memory startup intent. The observational presence files are
/// deliberately absent from this boundary. Dispatch is after the disk claim.
@MainActor
final class MountedNamedAnnounceStart: Equatable {
    let chat: CommandemChat
    private let mounts: OpenChatTabMounts
    private let witness: OpenChatTabMounts.Witness
    private let configuration: Configuration
    private let noteID: String
    private let generation: Int
    private var attempted = false
    private let intentID = UUID()
    private var deliveryTask: Task<Void, Never>?
    private static var starting: Set<UUID> = []
    static var activeCountForTesting: Int { starting.count }

    @MainActor private struct Configuration {
        let project: String
        let key: String
        let agent: String
        let path: String
        let mode: String
        let model: String
        let effort: String
        let account: String
        let resume: String?
        let workbench: Bool
        let privacy: PrivacyMode
        let autonomy: String
        let elevated: Bool
        let override: Bool
        let reload: Int
        let pick: [String]

        // A provider's accepted session can legitimately update live-session
        // preferences. Pin the owner's selection/settings, not that derived SID.
        var settings: [Data] {
            ([project, key, agent, path, mode, model, effort, account, privacy.rawValue,
              autonomy, String(workbench), String(elevated), String(override), String(reload), resume ?? ""] + pick)
                .map { Data($0.utf8) }
        }
        func controlKey(checkScopeID: String?) -> String {
            CommandemChat.paneControlKey(project: project, resume: checkScopeID == nil ? resume : nil,
                mode: mode, agent: agent, autonomy: autonomy, allowElevated: elevated,
                allowOverride: override, workbench: workbench, account: account,
                privacyMode: privacy, namespace: key, checkScopeID: checkScopeID, reloadNonce: reload)
        }

        static func read(_ tab: OpenChatTabMount) -> Configuration? {
            guard let path = tab.commandemPath, !path.isEmpty,
                  let state = ChatRegistry.shared.existingViewState(key: tab.preferenceKey),
                  Data(state.project.utf8) == Data(tab.project.utf8),
                  Data(state.prefKey.utf8) == Data(tab.preferenceKey.utf8),
                  Data(state.chatAgent.utf8) == Data(tab.agent.utf8),
                  ChatAgentPrefs.all.contains(tab.agent) else { return nil }
            let privacy = PrivacyModePrefs.effective(project: tab.project, paneKey: tab.preferenceKey)
            guard !privacy.usesEphemeralRetention else { return nil }
            let account = AgentAccountPrefs.supports(tab.agent)
                ? AgentAccountPrefs.account(agent: tab.agent, for: tab.project, preferenceKey: tab.preferenceKey)
                : "default"
            // An unloaded catalog is unknown, not an invented missing profile.
            // Actual account/auth/quota refusal still prevents provider readiness.
            if AgentAccountProfiles.isLoaded(tab.agent),
               !AgentAccountProfiles.accounts(for: tab.agent).contains(where: { $0.name == account }) { return nil }
            let sessionKey = AgentAccountPrefs.sessionPreferenceKey(tab.preferenceKey,
                agent: tab.agent, account: account)
            let pick: [String]
            switch state.chatPick {
            case .auto: pick = ["auto"]
            case .fresh: pick = ["fresh"]
            case .resume(let id): pick = ["resume", id]
            case .providerResume(let owner, let id): pick = ["providerResume", owner, id]
            }
            return Configuration(project: tab.project, key: tab.preferenceKey, agent: tab.agent,
                path: path, mode: state.chatMode, model: state.chatModel, effort: state.chatEffort,
                account: account, resume: CommandemChat.resumeID(agent: tab.agent, pick: state.chatPick,
                    project: tab.project, preferenceKey: sessionKey), workbench: state.chatWorkbench,
                privacy: privacy,
                autonomy: TestPrefsOverride.defaults.string(forKey: "commandem.chatAutonomy") ?? "guarded",
                elevated: TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowElevated"),
                override: TestPrefsOverride.defaults.bool(forKey: "commandem.chatAllowOverride"),
                reload: state.chatReloadNonce, pick: pick)
        }
    }

    nonisolated static func == (lhs: MountedNamedAnnounceStart, rhs: MountedNamedAnnounceStart) -> Bool {
        lhs === rhs
    }
    private init(chat: CommandemChat, mounts: OpenChatTabMounts, witness: OpenChatTabMounts.Witness,
                 configuration: Configuration, noteID: String) {
        self.chat = chat; self.mounts = mounts; self.witness = witness
        self.configuration = configuration; self.noteID = noteID
        generation = chat.generation
    }
    var lane: NamedAnnounceWatch.LiveLane {
        .init(project: configuration.project, preferenceKey: configuration.key,
              address: chat.announceAddress, coldStart: self)
    }
    static func capture(_ record: NamedAnnounceRecord, mounts: OpenChatTabMounts,
                        now: Date) -> MountedNamedAnnounceStart? {
        guard starting.count < 2, record.valid(), record.outcome == .stored, record.auto_resume == nil,
              let created = record.createdDate, let expiry = record.expiryDate,
              created <= now, now < expiry, !KillSentinel.active,
              !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let witness = mounts.captureIdle(project: record.project, preferenceKey: record.preference_key),
              ChatTabStore.isOpen(namespace: record.preference_key)
        else { return nil }
        let registry = ChatRegistry.shared
        guard !registry.runningChats(for: record.project).contains(where: {
            Data($0.registryPreferenceKey.utf8) == Data(record.preference_key.utf8)
        }) else { return nil }
        // Preparing a controller never starts a process or evicts another tab.
        _ = registry.viewState(project: record.project, key: record.preference_key)
        guard let configuration = Configuration.read(witness.tab),
              let chat = registry.mountedIdleChat(project: record.project, key: record.preference_key,
                  agent: witness.tab.agent, mounts: mounts), chat.canStartMountedNamedAnnounce,
              Data(chat.registryProject.utf8) == Data(record.project.utf8),
              Data(chat.registryPreferenceKey.utf8) == Data(record.preference_key.utf8),
              Data(chat.registryAgent.utf8) == Data(witness.tab.agent.utf8),
              NamedAnnounceRecord.validAddress(chat.announceAddress),
              AnnounceWatch.accepts(agent: chat.announceAddress, to: nil, from: record.from) else { return nil }
        guard exactSession(configuration.resume) else {
            let waiting = "This named note is waiting for an exact saved session. Select an existing conversation in this tab's session menu; the note remains stored."
            if chat.notice != waiting {
                chat.notice = waiting
                ChatTrace.note("NAMED-NOTE-WAITING project=\(record.project.debugDescription) reason=exact_saved_session_required")
            }
            return nil
        }
        return Self(chat: chat, mounts: mounts, witness: witness,
                    configuration: configuration, noteID: record.id)
    }

    private static func exactSession(_ value: String?) -> Bool {
        guard let value, !value.isEmpty, value.utf8.count <= 4096,
              value != "@latest", value != "latest" else { return false }
        return !value.unicodeScalars.contains {
            CharacterSet.controlCharacters.contains($0) || CharacterSet.whitespacesAndNewlines.contains($0)
        }
    }

    private func refusedAfterClaim(_ reason: String) {
        chat.notice = "Named note delivery stopped: \(reason). The note was already claimed; delivery is uncertain and will not be retried."
        ChatTrace.note("NAMED-NOTE-UNCERTAIN project=\(configuration.project.debugDescription) reason=\(reason)")
    }

    private func current() -> Configuration? {
        guard !KillSentinel.active, !LiveSoak.enabled, !SeededDemoWorkspace.active, mounts.isCurrent(witness),
              ChatTabStore.isOpen(namespace: configuration.key),
              let current = Configuration.read(witness.tab), Self.exactSession(current.resume),
              current.settings == configuration.settings,
              ChatRegistry.shared.existingChat(project: current.project, key: current.key,
                  agent: current.agent) === chat,
              ChatRegistry.shared.runningChats(for: current.project).allSatisfy({
                  Data($0.registryPreferenceKey.utf8) != Data(current.key.utf8) || $0 === chat
              }) else { return nil }
        return current
    }

    /// Reserve synchronously after the disk claim. Awaiting readiness runs in
    /// at most two owned tasks, leaving the named/legacy notification tick free.
    func launch(_ record: NamedAnnounceRecord,
                acknowledge: @escaping @Sendable (Bool) async -> Void) {
        guard begin(record) else { Task { await acknowledge(false) }; return }
        deliveryTask = Task {
            defer {
                Self.starting.remove(intentID)
                deliveryTask = nil
            }
            await finish(record, acknowledge: acknowledge)
        }
    }

    // Direct boundary for owned post-claim controls. Production uses launch.
    func deliver(_ record: NamedAnnounceRecord,
                 acknowledge: @escaping @Sendable (Bool) async -> Void) async {
        guard begin(record) else { await acknowledge(false); return }
        defer { Self.starting.remove(intentID) }
        await finish(record, acknowledge: acknowledge)
    }

    private func begin(_ record: NamedAnnounceRecord) -> Bool {
        guard !attempted else { return false }
        attempted = true
        guard Self.starting.count < 2, Data(record.id.utf8) == Data(noteID.utf8), record.auto_resume == nil,
              current() != nil, chat.generation == generation, chat.canStartMountedNamedAnnounce
        else { refusedAfterClaim("startup conditions changed"); return false }
        Self.starting.insert(intentID)
        let config = configuration
        chat.controlKey = config.controlKey(checkScopeID: chat.checkScopeID)
        chat.start(commandemPath: config.path, project: config.project, mode: config.mode,
            resume: config.resume, model: config.model, effort: config.effort, agent: config.agent,
            account: config.account, workbench: config.workbench, privacyMode: config.privacy,
            expectedGeneration: generation, allowResumeContinuation: false, requireExactResume: true)
        let startedGeneration = generation &+ 1
        // The central start owns checked-workspace restoration and all proxy
        // policy. Never strip its binding or send a competing restart nudge.
        if chat.generation == startedGeneration {
            chat.controlKey = config.controlKey(checkScopeID: chat.checkScopeID)
        }
        return true
    }

    private func finish(_ record: NamedAnnounceRecord,
                        acknowledge: @escaping @Sendable (Bool) async -> Void) async {
        let config = configuration
        let startedGeneration = generation &+ 1
        for _ in 0..<150 {
            guard !Task.isCancelled, chat.generation == startedGeneration,
                  chat.isRunning, let current = current(), let expiry = record.expiryDate, Date() < expiry
            else { refusedAfterClaim("the claimed startup is no longer eligible"); await acknowledge(false); return }
            if chat.canAcceptNamedAnnounce {
                if !Self.exactSession(config.resume)
                    || Data((chat.sessionID ?? "").utf8) != Data((config.resume ?? "").utf8) {
                    refusedAfterClaim("the exact saved session was not confirmed")
                    await acknowledge(false); return
                }
                chat.controlKey = current.controlKey(checkScopeID: chat.checkScopeID)
                chat.sendNamedAnnounce(NamedAnnounceWatch.composed(record)) { [weak self] delivered in
                    Task { @MainActor in
                        if !delivered { self?.refusedAfterClaim("the send was not confirmed") }
                        await acknowledge(delivered)
                    }
                }
                return
            }
            do { try await Task.sleep(for: .milliseconds(200)) }
            catch { await acknowledge(false); return }
        }
        if chat.generation == startedGeneration, current() != nil {
            refusedAfterClaim("the tab did not become ready")
        }
        await acknowledge(false)
    }
}
