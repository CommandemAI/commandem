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
    private let autoResume: ChatLimitResumeSpec.Binding?
    private var attempted = false
    private let intentID = UUID()
    private var deliveryTask: Task<Void, Never>?
    private static var starting: Set<UUID> = []
    static var activeCountForTesting: Int { starting.count }

    private typealias Configuration = ChatTabStartupConfiguration

    nonisolated static func == (lhs: MountedNamedAnnounceStart, rhs: MountedNamedAnnounceStart) -> Bool {
        lhs === rhs
    }
    private init(chat: CommandemChat, mounts: OpenChatTabMounts, witness: OpenChatTabMounts.Witness,
                 configuration: Configuration, noteID: String, autoResume: ChatLimitResumeSpec.Binding?) {
        self.chat = chat; self.mounts = mounts; self.witness = witness
        self.configuration = configuration; self.noteID = noteID
        generation = chat.generation
        self.autoResume = autoResume
    }
    var lane: NamedAnnounceWatch.LiveLane {
        .init(project: configuration.project, preferenceKey: configuration.key,
              address: chat.announceAddress, coldStart: self, restoredResumeOwner: autoResume?.ownerAddress)
    }
    static func capture(_ record: NamedAnnounceRecord, mounts: OpenChatTabMounts,
                        now: Date, unmountedPath: String? = nil) -> MountedNamedAnnounceStart? {
        guard starting.count < 2, record.valid(), record.outcome == .stored,
              let created = record.createdDate, let expiry = record.expiryDate,
              created <= now, now < expiry, !KillSentinel.active,
              !LiveSoak.enabled, !SeededDemoWorkspace.active,
              let witness = mounts.captureIdle(project: record.project, preferenceKey: record.preference_key)
                  ?? mounts.captureUnmounted(project: record.project, preferenceKey: record.preference_key,
                                             commandemPath: unmountedPath),
              ChatTabStore.isOpen(namespace: record.preference_key)
        else { return nil }
        let registry = ChatRegistry.shared
        guard !registry.runningChats(for: record.project).contains(where: {
            Data($0.registryPreferenceKey.utf8) == Data(record.preference_key.utf8)
        }) else { return nil }
        // Preparing a controller never starts a process or evicts another tab.
        _ = registry.viewState(project: record.project, key: record.preference_key)
        guard let configuration = Configuration.read(witness.tab),
              let chat = witness.unmounted
                  ? registry.witnessedIdleChat(project: record.project, key: record.preference_key, agent: witness.tab.agent)
                  : registry.mountedIdleChat(project: record.project, key: record.preference_key,
                                             agent: witness.tab.agent, mounts: mounts),
              (record.auto_resume == nil ? chat.canStartMountedNamedAnnounce : chat.canColdStartLimitResume(record)),
              Data(chat.registryProject.utf8) == Data(record.project.utf8),
              Data(chat.registryPreferenceKey.utf8) == Data(record.preference_key.utf8),
              Data(chat.registryAgent.utf8) == Data(witness.tab.agent.utf8),
              NamedAnnounceRecord.validAddress(chat.announceAddress),
              AnnounceWatch.accepts(agent: chat.announceAddress, to: nil, from: record.from) else { return nil }
        guard record.auto_resume != nil || exactSession(configuration.resume) else {
            let waiting = "This named note is waiting for an exact saved session. Select an existing conversation in this tab's session menu; the note remains stored."
            if chat.notice != waiting {
                chat.notice = waiting
                ChatTrace.note("NAMED-NOTE-WAITING project=\(record.project.debugDescription) reason=exact_saved_session_required")
            }
            return nil
        }
        return Self(chat: chat, mounts: mounts, witness: witness,
                    configuration: configuration, noteID: record.id, autoResume: record.auto_resume)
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
              let current = Configuration.read(witness.tab),
              (autoResume != nil ? current.selectionSettings == configuration.selectionSettings
                : Self.exactSession(current.resume) && current.settings == configuration.settings),
              ChatRegistry.shared.existingChat(project: current.project, key: current.key,
                  agent: current.agent) === chat,
              ChatRegistry.shared.runningChats(for: current.project).allSatisfy({
                  Data($0.registryPreferenceKey.utf8) != Data(current.key.utf8) || $0 === chat
              }) else { return nil }
        return current
    }

    func stillEligibleForClaim(_ record: NamedAnnounceRecord) -> Bool {
        Self.starting.count < 2 && record.id == noteID && record.auto_resume == autoResume
            && current() != nil && chat.generation == generation
            && (autoResume == nil ? chat.canStartMountedNamedAnnounce : chat.canColdStartLimitResume(record))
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
        guard stillEligibleForClaim(record) else {
            chat.abandonClaimedLimitResume(record)
            refusedAfterClaim("startup conditions changed")
            return false
        }
        Self.starting.insert(intentID)
        if witness.unmounted {
            ChatTrace.note("NAMED-NOTE-COLD-START project=\(record.project.debugDescription) key=\(record.preference_key.debugDescription) from=\((record.from ?? "unknown").debugDescription) mounted=false")
        }
        if autoResume != nil {
            guard chat.startClaimedLimitResume(record) else {
                Self.starting.remove(intentID)
                chat.abandonClaimedLimitResume(record)
                refusedAfterClaim("the claimed conversation could not start")
                return false
            }
        } else {
            configuration.start(chat, expectedGeneration: generation)
        }
        return true
    }

    private func finish(_ record: NamedAnnounceRecord,
                        acknowledge: @escaping @Sendable (Bool) async -> Void) async {
        let config = configuration
        let startedGeneration = generation &+ 1
        let deadline = ContinuousClock.now + RelaunchReadinessWatch.deadline
        var sending = false
        defer { if !sending { chat.abandonClaimedLimitResume(record) } }
        while ContinuousClock.now < deadline {
            guard !Task.isCancelled, chat.generation == startedGeneration,
                  chat.isRunning, let current = current(), let expiry = record.expiryDate, Date() < expiry
            else { refusedAfterClaim("the claimed startup is no longer eligible"); await acknowledge(false); return }
            if autoResume == nil ? chat.canAcceptNamedAnnounce : chat.claimedLimitResumeReady(record) {
                if autoResume == nil && (!Self.exactSession(config.resume)
                    || !chat.exactResumedSessionReady(config.resume ?? "")) {
                    refusedAfterClaim("the exact saved session was not confirmed")
                    await acknowledge(false); return
                }
                chat.controlKey = current.controlKey(checkScopeID: chat.checkScopeID)
                if witness.unmounted, autoResume == nil {
                    chat.messages.append(.init(role: "system",
                        text: "Started by a note from \(record.from_name ?? record.from ?? "another lane")"))
                }
                // The app sends a mounted note unprompted: automatic, never the owner's.
                if let autoResume { chat.limitResumeAttemptClaimed(binding: autoResume, id: record.id) }
                sending = true
                chat.sendNamedAnnounce(NamedAnnounceWatch.composed(record),
                    automaticReason: autoResume == nil ? .operatorNote : .quotaResume, authorship: .automatic,
                    observation: AnnounceDeliveryObservation(id: record.id, lane: chat.announceAddress)) { [weak self] delivered in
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
