import Foundation

enum NamedAnnounceWatch {
    struct LiveLane: Equatable, Sendable {
        let project: String
        let preferenceKey: String
        let address: String
        var coldStart: MountedNamedAnnounceStart? = nil
        var restoredResumeOwner: String? = nil
    }

    // Pure resolver. The observational ledger is deliberately not an input:
    // only current running ChatRegistry instances can accept a turn.
    static func recipient(_ record: NamedAnnounceRecord, live: [LiveLane], now: Date) -> LiveLane? {
        guard record.valid(), record.outcome == .stored,
              let created = record.createdDate, let expiry = record.expiryDate,
              created <= now, now < expiry else { return nil }
        let matching = live.filter {
            $0.project == record.project && ChatRegistry.sameLaneKey($0.preferenceKey, record.preference_key)
                && NamedAnnounceRecord.validAddress($0.address)
                && (record.auto_resume == nil || record.auto_resume?.ownerAddress == $0.address
                    || record.auto_resume?.ownerAddress == $0.restoredResumeOwner)
                && AnnounceWatch.accepts(agent: $0.address, to: nil, from: record.from)
        }
        return matching.count == 1 ? matching[0] : nil
    }

    /// Pure: why `recipient` found no single lane (none, or more than one).
    static func laneBlock(_ record: NamedAnnounceRecord, live: [LiveLane]) -> NamedAnnounceBlock? {
        let matching = live.filter {
            $0.project == record.project && ChatRegistry.sameLaneKey($0.preferenceKey, record.preference_key)
                && NamedAnnounceRecord.validAddress($0.address)
        }
        if matching.isEmpty { return .noMatchingLane }
        if matching.count > 1 { return .ambiguousLanes }
        return nil
    }

    @MainActor
    private static func whyNotAccepted(_ record: NamedAnnounceRecord, chats: [CommandemChat], live: [LiveLane]) -> NamedAnnounceBlock? {
        if let block = laneBlock(record, live: live) { return block }
        guard let lane = recipient(record, live: live, now: Date()),
              let chat = chats.first(where: { $0.announceAddress == lane.address }) else { return nil }
        return chat.namedAnnounceBlock
    }

    static func composed(_ record: NamedAnnounceRecord) -> String {
        let legacy = AnnounceRecord(id: record.id, project: record.project, message: record.message ?? "",
                                   draft: nil, created_at: record.created_at, from: record.from,
                                   options: record.options, from_project: record.from_project,
                                   from_name: record.from_name, role: record.role,
                                   from_owner: record.from_owner)
        return AnnounceWatch.composed(legacy)
            + "\n\nLane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"
    }

    /// The app's resolved CLI path, for starting an open tab that has no pane
    /// mount. Unset means only mounted tabs can be cold-started.
    @MainActor static var commandemPathProvider: (@MainActor () -> String?)?

    static func tick(mounts: OpenChatTabMounts? = nil, commandemPath: String? = nil) async {
        let path = await MainActor.run { commandemPath ?? commandemPathProvider?() }
        await worker.drain(directory: NamedAnnounceStore.dir, select: { record in
            guard let candidate = await selectCurrent(record, mounts: mounts, commandemPath: path) else { return nil }
            if let binding = record.auto_resume {
                if let start = candidate.lane.coldStart {
                    guard await candidate.chat.mayColdStartLimitResume(record),
                          await start.stillEligibleForClaim(record) else { return nil }
                    return candidate.lane
                }
                // Usage reads/CLI transport occur off the main actor. After
                // awaiting, recheck the exact live tab, episode and generation
                // before the worker is allowed to claim the durable record.
                guard await candidate.chat.mayDeliverLimitResume(binding: binding, id: record.id)
                else { return nil }
                let current = await MainActor.run {
                    guard let selected = selectCurrent(record), selected.lane == candidate.lane,
                          selected.chat === candidate.chat,
                          selected.chat.matchesLimitResume(binding: binding, id: record.id)
                    else { return false }
                    return true
                }
                guard current else { return nil }
            }
            return candidate.lane
        }, dispatch: { record, lane, acknowledge in
            if let coldStart = lane.coldStart {
                // The same durable claim precedes both startup and transport.
                // Readiness must not hold the shared notification tick.
                await coldStart.launch(record, acknowledge: acknowledge)
                return
            }
            // A named note explicitly targets this current provider/model.
            // Never start a pane or use the generic tier-switch/reconnect path.
            // Recheck the same exact live identity after the disk claim.
            await MainActor.run {
                let chats = ChatRegistry.shared.runningChats(for: lane.project)
                let snapshots = chats.map {
                    LiveLane(project: $0.registryProject, preferenceKey: $0.registryPreferenceKey,
                             address: $0.announceAddress,
                             restoredResumeOwner: $0.restoredLimitResumeOwner(record.auto_resume, id: record.id))
                }
                guard recipient(record, live: snapshots, now: Date()) == lane,
                      let chat = chats.first(where: { $0.announceAddress == lane.address }),
                      chat.canAcceptNamedAnnounce,
                      record.auto_resume.map({ chat.matchesLimitResume(binding: $0, id: record.id) }) ?? true
                else {
                    Task { await acknowledge(false) }
                    return
                }
                if let binding = record.auto_resume {
                    // The disk claim already made this a terminal attempt.
                    // Retire its controller before the ordinary send path can
                    // interpret this owned continuation as a manual takeover.
                    chat.limitResumeAttemptClaimed(binding: binding, id: record.id)
                }
                chat.sendNamedAnnounce(composed(record), automaticReason: record.auto_resume == nil ? .operatorNote : .quotaResume,
                    observation: AnnounceDeliveryObservation(id: record.id, lane: chat.announceAddress,
                                                              requestsActedAck: record.auto_resume == nil)) { succeeded in
                    Task { await acknowledge(succeeded) }
                }
            }
        })
    }

    @MainActor
    private static func selectCurrent(_ record: NamedAnnounceRecord, mounts: OpenChatTabMounts? = nil,
                                      commandemPath: String? = nil)
        -> (lane: LiveLane, chat: CommandemChat)? {
        let chats = ChatRegistry.shared.runningChats(for: record.project)
        let snapshots = chats.map {
            LiveLane(project: $0.registryProject, preferenceKey: $0.registryPreferenceKey,
                     address: $0.announceAddress,
                     restoredResumeOwner: $0.restoredLimitResumeOwner(record.auto_resume, id: record.id))
        }
        guard let lane = recipient(record, live: snapshots, now: Date()),
              let chat = chats.first(where: { $0.announceAddress == lane.address }),
              chat.canAcceptNamedAnnounce else {
            // Say why (content-free, observation only) before trying a cold start.
            if let why = whyNotAccepted(record, chats: chats, live: snapshots) {
                NamedAnnounceWhyStore.record(id: record.id, reason: why)
            }
            guard let start = MountedNamedAnnounceStart.capture(record, mounts: mounts ?? .shared, now: Date(),
                                                    unmountedPath: commandemPath)
            else { return nil }
            return (start.lane, start.chat)
        }
        return (lane, chat)
    }

    private static let worker = NamedAnnounceDrain()
}

// The disk claim, not actor memory, prevents another drain or app launch from
// replaying an attempted note. No disk lock spans selection or dispatch, and
// no drain waits for a pipe callback. Unacknowledged claims stay uncertain.
actor NamedAnnounceDrain {
    private let finishLock: NamedAnnounceStore.LockSystemCalls

    init(finishLock: NamedAnnounceStore.LockSystemCalls = .system) {
        self.finishLock = finishLock
    }

    private var draining = false
    // Change detection: a tick re-reads the directory only when its signature
    // moved (every enqueue and transition bumps the directory mtime) or the
    // fallback interval elapsed. Otherwise the last pending list is reused, so
    // an unchanged store costs one fstat, while records still waiting for a
    // lane or for their creation time are re-evaluated exactly as before.
    private var cachedSignature: NamedAnnounceStore.DirectorySignature?
    private var cachedPending: [NamedAnnounceRecord] = []
    private var lastFullScan: Date?
    static let fallbackScanInterval: TimeInterval = 60

    func drain(directory: URL, now: @escaping @Sendable () -> Date = { Date() },
               select: @escaping @Sendable (NamedAnnounceRecord) async -> NamedAnnounceWatch.LiveLane?,
               dispatch: @escaping @Sendable (NamedAnnounceRecord, NamedAnnounceWatch.LiveLane,
                   @escaping @Sendable (Bool) async -> Void) async -> Void) async {
        guard !draining else { return }
        draining = true
        defer { draining = false }
        // Once per tick, at the end: it also covers anything the previous tick
        // left, and an unchanged directory is skipped inside pruneHistory.
        defer { try? NamedAnnounceStore.pruneHistory(directory: directory) }
        guard let records = pendingRecords(directory: directory, now: now()) else { return }
        for record in records {
            guard (try? NamedAnnounceStore.current(record, directory: directory)) != nil else { continue }
            let currentTime = now()
            guard let expiry = record.expiryDate else { continue }
            if currentTime >= expiry {
                try? NamedAnnounceStore.finish(record, outcome: .expired, now: currentTime, directory: directory)
                continue
            }
            guard let created = record.createdDate, created <= currentTime else { continue }
            guard let lane = await select(record),
                  lane.project == record.project, ChatRegistry.sameLaneKey(lane.preferenceKey, record.preference_key),
                  NamedAnnounceRecord.validAddress(lane.address),
                  let claimed = try? NamedAnnounceStore.claim(
                    record, recipient: lane.restoredResumeOwner ?? lane.address, now: now(), directory: directory)
            else { continue }
            // Dispatch may schedule a blocked write and return immediately.
            // The acknowledgment captures only the content-free claim, never
            // the original record/body. A false or absent acknowledgment is
            // deliberately not a rollback or a new automatic attempt.
            await dispatch(record, lane) { [self] succeeded in
                await finish(claimed, succeeded: succeeded, now: now(), directory: directory)
            }
        }
    }

    private func pendingRecords(directory: URL, now: Date) -> [NamedAnnounceRecord]? {
        let signature = NamedAnnounceStore.directorySignature(directory: directory)
        if let signature, signature == cachedSignature, let last = lastFullScan,
           now.timeIntervalSince(last) >= 0, now.timeIntervalSince(last) < Self.fallbackScanInterval {
            return cachedPending
        }
        // Signature is taken BEFORE the read: a racing write changes it and
        // forces the next tick to rescan.
        guard let records = try? NamedAnnounceStore.pending(directory: directory, now: now) else {
            cachedSignature = nil
            return nil
        }
        cachedSignature = signature
        cachedPending = records
        lastFullScan = now
        return records
    }

    private func finish(_ claimed: NamedAnnounceRecord, succeeded: Bool,
                        now: Date, directory: URL) async {
        guard succeeded else { return }
        // Retry only persistence of an already acknowledged claim. The losing
        // drain may still hold the lock while it detects the claim changed.
        for delay in [0, 5, 15, 30] {
            if delay > 0 {
                do { try await Task.sleep(for: .milliseconds(delay)) }
                catch { return }
            }
            do {
                try NamedAnnounceStore.finish(claimed, outcome: .delivered,
                    recipient: claimed.recipient_address, now: now, directory: directory,
                    lockSystemCalls: finishLock)
                return
            } catch NamedAnnounceStore.Refusal.busy {
                continue
            } catch {
                return
            }
        }
    }
}
