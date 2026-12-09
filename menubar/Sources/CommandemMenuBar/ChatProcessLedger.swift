import Foundation
import Darwin

/// A durable record of every LIVE chat proxy subprocess this app has spawned
/// (claude/codex/gemini/local, via CommandemChat.start), and the reconciler
/// that cleans up what a CRASH leaves behind.
///
/// Trigger (mission m-1066c30f, "Later" item, filed 2026-09-25 alongside
/// slice 1's graceful pause/resume): ChatRegistry is in-memory, app-side --
/// on a graceful quit, stopAllForQuit() terminates every live proxy before
/// the app actually exits (slice 1). A CRASH skips that teardown entirely.
/// The child subprocess is NOT killed by the OS when its parent dies; it is
/// reparented and keeps running as an ORPHAN. Most self-terminate quickly
/// (stdin EOF / a broken stdout pipe on next write), but a process mid-turn,
/// blocked on the model API with nothing to read or write in that instant,
/// can keep running for a while -- genuinely burning quota, genuinely
/// holding the per-project agent lock (internal/agents.Acquire), with
/// nothing left anywhere that can observe or stop it. `ReconcileStaleRuns`
/// (internal/agents/runs.go) is this exact pattern for durable AgentRuns;
/// chat proxies had no equivalent because they had no durable ledger at all.
///
/// Record proxy and owner birth identities at spawn, remove on normal stop,
/// and reconcile before the primary app creates any new chat. Production
/// launch cleanup uses typed ProcessLookupResult/OrphanReconciliationOutcome
/// decisions; the legacy reconcilePlan string selector is not its authority.
/// Matching live owners and unresolved identities remain; only a verified
/// orphan is signaled. A signal attempt is not an exit receipt. Exact records
/// are pruned only after confirmed death or a different process birth at the
/// same pid. This remains cleanup of the current stdio transport, not adoption
/// or proof that a provider response was interrupted.
enum ChatProcessLedger {
    struct Entry: Codable, Equatable {
        let pid: Int32
        let lstart: String
        let project: String
        let agent: String
        // The app instance that spawned this proxy (pid + start time). An
        // entry is an orphan only when its OWNER is gone. Optional so a
        // ledger written by an older build still decodes; such entries fall
        // back to the launch-time-only assumption below.
        var ownerPid: Int32? = nil
        var ownerLstart: String? = nil
        // The exact pane/tab namespace this proxy was spawned for
        // (CommandemChat.registryPreferenceKey -- project, "<project>\u{1}secondary",
        // or a chat-tab namespace). Session-restore reliability (2026-10-12):
        // (project, agent) alone cannot tell which of several same-project,
        // same-agent TABS a reconciled orphan belonged to, and without that a
        // crash can never surface "this exact tab's turn was interrupted" --
        // only "something in this project was running". Optional/additive so
        // a ledger written before this field shipped still decodes; such
        // entries are still killed as orphans, they just cannot be attributed
        // to a specific tab (see reconcileOrphansFromPreviousLaunch).
        var preferenceKey: String? = nil
        // Observed chat metadata only. None of these values establishes
        // process liveness or changes cleanup/adoption authority.
        var address: String? = nil
        var sessionID: String? = nil
        var state: String? = nil
        var lastTurnEnd: String? = nil
        var preview: String? = nil
        // Mission m-60289f3a (chat-survive-app-recovery): non-nil ONLY when
        // this proxy was spawned under the opt-in unix-v1 CLIENT bridge
        // (--transport-attach; see cmd/commandem/chat_transport_attach.go).
        // transportDir is the private directory holding descriptor.json --
        // the durable fact a LATER launch needs to attempt reattach at all.
        // transportGeneration is the last generation this exact proxy is
        // known to have HELD (from the bridge's own "attached"/"ready"
        // control line), the value a reattach must supply as
        // ExpectedGeneration. Neither establishes current liveness; only an
        // actual dial attempt (ChatTransportAdoption) does that.
        var transportDir: String? = nil
        var transportGeneration: UInt64? = nil
        // The provider account this proxy was started on, so `usage --fleet`
        // can say which chats sit on an account at its limit (the 2026-10-30
        // silent lane). Observational and additive: a row written before the
        // field existed has none, and the Go reader treats that as unknown.
        var account: String? = nil
        // The model the lane reported at its init event. Additive and
        // observational: absent until the Go side records it, and never
        // guessed here.
        var model: String? = nil
        // XP-1: the chat's current permission mode and autonomy tier, so the
        // server's GET /api/chat/state reports the real state rather than a
        // client's memory. Additive; an older ledger row decodes with both nil
        // and the Go reader then reports the state as unavailable.
        var mode: String? = nil
        var autonomy: String? = nil

        // Match exactly the immutable receipt fields that existed before lane
        // metadata. State/session/preview changes cannot change cleanup authority.
        func hasSameProcessReceipt(as other: Entry) -> Bool {
            pid == other.pid && lstart == other.lstart
                && project == other.project && agent == other.agent
                && ownerPid == other.ownerPid && ownerLstart == other.ownerLstart
                && preferenceKey == other.preferenceKey
        }

        enum CodingKeys: String, CodingKey, CaseIterable {
            case pid, lstart, project, agent, ownerPid, ownerLstart, preferenceKey
            case address, state, preview, account, model, mode, autonomy
            case sessionID = "session_id"
            case lastTurnEnd = "last_turn_end"
            case transportDir = "transport_dir"
            case transportGeneration = "transport_generation"
        }
    }

    // 2026-09-27 incident: this was the REAL support dir under XCTest too, so
    // every `swift test` run (every menubar commit's pre-commit hook) read the
    // RUNNING app's ledger, found its live chat proxies alive with matching
    // start times, and SIGTERMed them -- every open chat "stalled" whenever
    // any agent committed Swift. Tests now get a private per-process file,
    // and production launch decisions additionally retain proxies with a
    // matching live owner or an unresolved owner/identity lookup.
    private static var path: URL {
        if NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return FileManager.default.temporaryDirectory
                .appendingPathComponent("commandem-test-\(getpid())-chat_processes.json")
        }
        return ThemeStore.supportDir.appendingPathComponent("chat_processes.json")
    }
    private static let lock = NSLock()

    /// Reported model per chat address. Entries with no address or no model
    /// are left out; callers treat a missing key as "not reported".
    static func models(in entries: [Entry]) -> [String: String] {
        var out: [String: String] = [:]
        for e in entries { if let a = e.address, let m = e.model, !m.isEmpty { out[a] = m } }
        return out
    }

    private static func load() -> [Entry] {
        guard let data = try? Data(contentsOf: path),
              let entries = try? JSONDecoder().decode([Entry].self, from: data) else { return [] }
        return entries
    }

    /// A bounded read-only observation for the hover card. Failure and a
    /// valid empty ledger are distinct. This establishes no liveness and
    /// never changes writer, reconciliation or signal authority.
    enum ObservedSnapshot: Equatable { case available([Entry]), unavailable }
    static let observationByteLimit = 1_048_576

    static func observedSnapshot(at url: URL? = nil) -> ObservedSnapshot {
        do {
            let handle = try FileHandle(forReadingFrom: url ?? path)
            defer { try? handle.close() }
            let data = try handle.read(upToCount: observationByteLimit + 1) ?? Data()
            guard data.count <= observationByteLimit,
                  let entries = try? JSONDecoder().decode([Entry].self, from: data) else {
                return .unavailable
            }
            return .available(entries)
        } catch { return .unavailable }
    }

    private static func save(_ entries: [Entry]) {
        try? FileManager.default.createDirectory(at: path.deletingLastPathComponent(),
                                                  withIntermediateDirectories: true)
        guard let data = try? JSONEncoder().encode(entries) else { return }
        try? data.write(to: path, options: .atomic)
    }

    /// `ps -p <pid> -o lstart=`, matching internal/agents.ProcLstart exactly
    /// (empty on any failure, including a pid that no longer exists).
    static func realLstart(_ pid: Int32) -> String {
        guard pid > 0 else { return "" }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/ps")
        p.arguments = ["-p", String(pid), "-o", "lstart="]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = Pipe()
        do { try p.run() } catch { return "" }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { return "" }
        return String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    /// Called right after CommandemChat.start() spawns its subprocess.
    /// `preferenceKey` is the spawning chat's exact pane/tab namespace
    /// (`registryPreferenceKey`); pass nil only for a bare/test instance that
    /// was never attributed to a registry pane (mirrors `unsentStorageKey`'s
    /// own nil case).
    static func record(pid: Int32, project: String, agent: String, preferenceKey: String? = nil) {
        let start = realLstart(pid)
        guard !start.isEmpty else { return } // pid already gone; nothing to track
        let me = getpid()
        append(Entry(pid: pid, lstart: start, project: project, agent: agent,
                     ownerPid: me, ownerLstart: realLstart(me),
                     preferenceKey: preferenceKey.map(ChatRegistry.laneKey(forNamespace:))))

    }

    /// Writes one entry (replacing any stale entry for the same pid). The
    /// seam record() uses; tests call it to plant a dead-owner orphan.
    static func append(_ entry: Entry) {
        lock.lock(); defer { lock.unlock() }
        var entries = load()
        entries.removeAll { $0.pid == entry.pid } // a recycled pid replacing a stale entry
        entries.append(entry)
        save(entries)
    }

    /// Mission m-60289f3a: ChatTransportAdoption's launch-time reservation
    /// step calls this on a SUCCESSFUL reattach -- it replaces the stale
    /// record for the (now long-gone, per the kernel's own owner-live
    /// invariant -- see chat_transport_attach.go) previous owner process
    /// with a fresh one for the NEW attach-bridge pid this instance just
    /// spawned, exactly as if it had been recorded by an ordinary
    /// CommandemChat.start() spawn. `old` must match by exact receipt (not
    /// merely pid), so a concurrent write can never remove the wrong row.
    static func replaceAdopted(old: Entry, newPID: Int32, transportDir: String, generation: UInt64) {
        let start = realLstart(newPID)
        guard !start.isEmpty else { return } // the new process already exited; nothing to adopt into
        let me = getpid()
        lock.lock()
        var entries = load()
        entries.removeAll { $0.hasSameProcessReceipt(as: old) }
        // Also drop any PRE-EXISTING entry at newPID (pid reuse, or -- as a
        // real test run surfaced -- simply a stale row some other code path
        // never cleaned up): without this, the array could carry two rows
        // for the same pid, and a later reader keying off `pid` alone could
        // find the WRONG one. Mirrors append()'s own pid-dedup discipline.
        entries.removeAll { $0.pid == newPID }
        var replacement = Entry(pid: newPID, lstart: start, project: old.project, agent: old.agent,
                             ownerPid: me, ownerLstart: realLstart(me), preferenceKey: old.preferenceKey,
                             transportDir: transportDir, transportGeneration: generation,
                             account: old.account)
        // XP-1: the adopted proxy keeps the mode it was launched with.
        replacement.mode = old.mode
        replacement.autonomy = old.autonomy
        entries.append(replacement)
        save(entries)
        lock.unlock()
    }

    /// Called from stop() once the proxy has been asked to terminate
    /// normally -- this is NOT a crash, so the entry is simply removed
    /// rather than reconciled.
    static func remove(pid: Int32) {
        lock.lock(); defer { lock.unlock() }
        var entries = load()
        let before = entries.count
        entries.removeAll { $0.pid == pid }
        if entries.count != before { save(entries) }
    }

    /// A state description assembled at observed chat boundaries. These values
    /// never receive prompt, response or tool text. Dates already use RFC3339
    /// so existing synchronous Codable readers keep their encoding contracts.
    struct Metadata: Equatable {
        var sessionID: String? = nil
        var state: String? = nil
        var lastTurnEnd: String? = nil
        var preview: String? = nil
        // Carried like every other field here: the publisher (ChatLaneLifecycle)
        // re-includes its current value on every publish once set, so this is a
        // plain replace, not a merge -- the same discipline sessionID already uses.
        var transportDir: String? = nil
        var transportGeneration: UInt64? = nil
        // The model the provider's init event reported. Carried and replaced
        // like sessionID; nil until an init event names one.
        var model: String? = nil
        // XP-1 mode state; replaced like model, carried by the lifecycle.
        var mode: String? = nil
        var autonomy: String? = nil
    }

    private static let writerQueue = DispatchQueue(label: "commandem.chat-lane-ledger", qos: .utility)

    /// Spawn and stop callers only enqueue work. Birth reads and persistence
    /// execute on one private queue, with the existing ledger lock protecting
    /// each transaction against synchronous fixtures and cleanup write-back.
    static func bind(pid: Int32, project: String, agent: String,
                     preferenceKey: String? = nil, address: String,
                     account: String? = nil,
                     initialMetadata: Metadata = Metadata(),
                     staffLaunch: StaffLaunchAttachment? = nil,
                     stillCurrent: @escaping () -> Bool) -> Binding {
        Binding(pid: pid, project: project, agent: agent, preferenceKey: preferenceKey,
                address: address, account: account, initialMetadata: initialMetadata, ownerPID: getpid(),
                queue: writerQueue, birthLookup: realLstart,
                read: { loadWriterEntries(at: path) }, write: saveWriterEntries,
                stillCurrent: stillCurrent, staffLaunch: staffLaunch)
    }

    /// A missing file is a fresh ledger; an unreadable or malformed file is
    /// unresolved and must not be replaced with a successful empty read.
    static func loadWriterEntries(at url: URL) -> [Entry]? {
        do {
            let data = try Data(contentsOf: url)
            // Codable ignores future fields. Refuse this RMW when any row is
            // newer than the fields this writer can preserve; the Go reader
            // remains tolerant and no envelope or migration is introduced.
            let known = Set(Entry.CodingKeys.allCases.map(\.rawValue))
            guard let rows = try JSONSerialization.jsonObject(with: data) as? [[String: Any]],
                  rows.allSatisfy({ Set($0.keys).isSubset(of: known) }) else { return nil }
            return try JSONDecoder().decode([Entry].self, from: data)
        } catch {
            let failure = error as NSError
            if failure.domain == NSCocoaErrorDomain, failure.code == NSFileReadNoSuchFileError { return [] }
            return nil
        }
    }

    private static func saveWriterEntries(_ entries: [Entry]) -> Bool {
        do {
            try FileManager.default.createDirectory(at: path.deletingLastPathComponent(),
                                                    withIntermediateDirectories: true)
            let data = try JSONEncoder().encode(entries)
            try data.write(to: path, options: .atomic)
            return true
        } catch { return false }
    }

    /// One process spawn owns one binding. Cancellation is synchronous and
    /// never waits for birth lookup or disk I/O; removal follows already-running
    /// work on the same queue. After registration, updates only replace an
    /// existing exact receipt and can never recreate a removed row.
    final class Binding {
        private let pid: Int32
        private let project: String
        private let agent: String
        private let preferenceKey: String?
        private let address: String
        private let account: String?
        private let ownerPID: Int32
        private let queue: DispatchQueue
        private let birthLookup: (Int32) -> String
        private let stillCurrent: () -> Bool
        private let read: () -> [Entry]?
        private let write: ([Entry]) -> Bool
        private let staffLaunch: StaffLaunchAttachment?
        private let stateLock = NSLock()
        // Only short in-memory operations hold stateLock. No cancellation
        // caller can be held behind a slow persistence callback.
        private var closed = false
        private var scheduled = false
        private var pending: Metadata?
        private var persisted: Metadata?
        // Queue-confined identity and registration state.
        private var identityResolved = false
        private var receipt: Entry?
        private var registrationAttempted = false

        /// The injected serial queue and callbacks let tests own every byte
        /// and deterministically hold queued work without real ps or signals.
        init(pid: Int32, project: String, agent: String,
             preferenceKey: String? = nil, address: String, account: String? = nil,
             initialMetadata: Metadata = Metadata(), ownerPID: Int32,
             queue: DispatchQueue, birthLookup: @escaping (Int32) -> String,
             read: @escaping () -> [Entry]?, write: @escaping ([Entry]) -> Bool,
             stillCurrent: @escaping () -> Bool = { true },
             staffLaunch: StaffLaunchAttachment? = nil) {
            self.staffLaunch = staffLaunch
            self.pid = pid
            self.project = project
            self.agent = agent
            self.preferenceKey = preferenceKey.map(ChatRegistry.laneKey(forNamespace:))
            self.address = address
            self.account = account
            self.ownerPID = ownerPID
            self.queue = queue
            self.birthLookup = birthLookup
            self.stillCurrent = stillCurrent
            self.read = read
            self.write = write
            update(initialMetadata)
        }

        func update(_ metadata: Metadata) {
            stateLock.lock()
            guard !closed, pending != metadata,
                  pending != nil || scheduled || persisted != metadata else {
                stateLock.unlock()
                return
            }
            pending = metadata
            let needsSchedule = !scheduled
            scheduled = true
            stateLock.unlock()
            if needsSchedule { queue.async { self.drain() } }
        }

        func close() {
            stateLock.lock()
            guard !closed else { stateLock.unlock(); return }
            closed = true
            pending = nil
            stateLock.unlock()
            queue.async { self.removeReceipt() }
        }

        private var isClosed: Bool {
            stateLock.lock(); defer { stateLock.unlock() }
            return closed
        }

        private func nextPending() -> Metadata? {
            stateLock.lock(); defer { stateLock.unlock() }
            guard !closed, let value = pending else {
                pending = nil
                scheduled = false
                return nil
            }
            pending = nil
            if value == persisted {
                scheduled = false
                return nil
            }
            return value
        }

        private func markPersisted(_ metadata: Metadata) {
            stateLock.lock(); defer { stateLock.unlock() }
            persisted = metadata
        }

        private func drain() {
            if !identityResolved {
                identityResolved = true
                if !isClosed, pid > 0, ownerPID > 0, stillCurrent() {
                    let birth = birthLookup(pid)
                    let ownerBirth = isClosed || !stillCurrent() ? "" : birthLookup(ownerPID)
                    if !birth.isEmpty, !ownerBirth.isEmpty, !isClosed, stillCurrent() {
                        receipt = Entry(pid: pid, lstart: birth, project: project, agent: agent,
                                        ownerPid: ownerPID, ownerLstart: ownerBirth,
                                        preferenceKey: preferenceKey, address: address)
                        receipt?.account = account
                    }
                }
            }
            while let metadata = nextPending() {
                guard let receipt else { continue }
                persist(metadata, for: receipt)
            }
        }

        private func matchesReceipt(_ entry: Entry, _ original: Entry) -> Bool {
            entry.pid == original.pid && entry.lstart == original.lstart
                && entry.ownerPid == original.ownerPid && entry.ownerLstart == original.ownerLstart
                && entry.project == original.project && entry.agent == original.agent
                && entry.preferenceKey == original.preferenceKey && entry.address == original.address
        }

        private func persist(_ metadata: Metadata, for original: Entry) {
            let registration = !registrationAttempted
            registrationAttempted = true
            ChatProcessLedger.lock.lock(); defer { ChatProcessLedger.lock.unlock() }
            guard !isClosed, var entries = read() else { return }
            var updated = original
            updated.sessionID = metadata.sessionID
            updated.state = metadata.state
            updated.lastTurnEnd = metadata.lastTurnEnd
            updated.preview = metadata.preview
            updated.transportDir = metadata.transportDir
            updated.transportGeneration = metadata.transportGeneration
            updated.model = metadata.model
            updated.mode = metadata.mode
            updated.autonomy = metadata.autonomy
            if registration {
                entries.removeAll { $0.pid == original.pid }
                entries.append(updated)
            } else {
                guard let index = entries.firstIndex(where: { matchesReceipt($0, original) }) else { return }
                if entries[index] == updated { markPersisted(metadata); return }
                entries[index] = updated
            }
            // A queued PID lookup must not attribute a recycled PID to this
            // spawn. Check the exact Process-backed witness only for first
            // registration; observed turn-end metadata may follow child exit.
            guard !isClosed, !registration || stillCurrent() else { return }
            if write(entries) {
                markPersisted(metadata)
                // Only the first registration of an Admiral-authorized seat
                // launch records a receipt; updates and failed writes never do.
                if registration, let launch = staffLaunch, launch.isCurrentGeneration(),
                   updated.preferenceKey.map({ ChatRegistry.sameLaneKey($0, launch.context.laneKey) }) == true, updated.pid > 0 {
                    _ = launch.sink(StaffLaunchReceipt(
                        intentID: launch.context.intentID, laneKey: launch.context.laneKey,
                        pid: Int(updated.pid), processBirth: updated.lstart,
                        role: launch.context.role, authorizingLaneKey: launch.context.authorizingLaneKey))
                }
            }
        }

        private func removeReceipt() {
            guard registrationAttempted, let receipt else { return }
            ChatProcessLedger.lock.lock(); defer { ChatProcessLedger.lock.unlock() }
            guard var entries = read() else { return }
            let count = entries.count
            entries.removeAll { matchesReceipt($0, receipt) }
            if entries.count != count { _ = write(entries) }
        }

#if DEBUG
        func drainForTesting(_ completion: @escaping () -> Void) {
            queue.async { completion() }
        }
#endif
    }

    /// Compatibility-only pure selector with the original string-lookup
    /// contract. A matching live owner excludes a proxy; missing/different
    /// proxy births also exclude it. This API cannot distinguish an empty
    /// lookup caused by death from one caused by failure, and does no signaling
    /// or pruning itself. Production launch cleanup uses the typed results
    /// below, rather than this selector or realLstart, for those decisions.
    static func reconcilePlan(entries: [Entry], lstartLookup: (Int32) -> String) -> [Entry] {
        entries.filter { entry in
            let current = lstartLookup(entry.pid)
            guard !current.isEmpty, current == entry.lstart else { return false }
            if let owner = entry.ownerPid, let ownerStart = entry.ownerLstart, !ownerStart.isEmpty,
               lstartLookup(owner) == ownerStart {
                return false  // owner still running: a live chat, not an orphan
            }
            return true
        }
    }

    /// The pure decision for `reapOwnChatProxies` (recoverFromFreeze's
    /// cleanup immediately before an auto-restart): which ledger entries
    /// are LIVE chat proxies owned by THIS exact running instance. Unlike
    /// `reconcilePlan` (which looks for a DEAD owner -- the launch-time
    /// orphan case), this looks for an owner that matches the CURRENT,
    /// still-running process exactly: recoverFromFreeze runs inside the
    /// live app, moments before it hard-exits itself, so "owned by me" is
    /// a live-identity match, not a dead-owner match.
    ///
    /// 2026-10-12 incident this replaces: `recoverFromFreeze` used to run
    /// `pkill -f "commandem chat"`, which matches by COMMAND LINE across
    /// the whole machine -- any other app instance's proxies, a
    /// standalone CLI `commandem chat` session, anything. This selector
    /// never looks at a command line at all, so two app instances whose
    /// proxies happen to share an identical argv (same project/agent/
    /// model flags) are never confused with each other; only the exact
    /// recorded owner pid+start time decides.
    ///
    /// An entry with no owner recorded at all (a ledger entry written by
    /// a build predating the ownership field) can never match and is left
    /// alone -- there is no way to prove it was this instance's, so it is
    /// conservatively untouched (the opposite of the old pkill, which
    /// touched everything regardless of provenance). PID reuse is
    /// defended the same way `reconcilePlan` defends it: the entry's own
    /// pid must still be alive AND report the exact start time recorded
    /// at spawn, not merely still exist.
    static func ownedLiveEntries(entries: [Entry], selfPid: Int32, selfLstart: String,
                                  lstartLookup: (Int32) -> String) -> [Entry] {
        guard selfPid > 0, !selfLstart.isEmpty else { return [] }
        return entries.filter { entry in
            guard entry.pid > 0, !entry.lstart.isEmpty,
                  let ownerPid = entry.ownerPid, let ownerLstart = entry.ownerLstart,
                  ownerPid == selfPid, ownerLstart == selfLstart else { return false }
            let current = lstartLookup(entry.pid)
            return !current.isEmpty && current == entry.lstart
        }
    }

    /// Three-way process-liveness read, distinguishing "the process is
    /// gone" from "the lookup itself failed" -- a distinction plain
    /// `realLstart`'s single empty-string-on-either-outcome return cannot
    /// make. `reapOwnChatProxies` needs that distinction: a transient `ps`
    /// failure (resource exhaustion, a restricted environment, a hung
    /// fork) must never be read as proof of death, or a genuinely
    /// still-held proxy's only ledger record would be pruned on nothing
    /// more than a bad lookup, with no later chance to retry it.
    enum ProcessLookupResult: Equatable {
        case alive(String) // the process exists; its `ps -o lstart=` value
        case dead          // an independent existence probe confirmed ESRCH
        case lookupFailed  // ps could not be run, timed out, or produced no parseable output
    }

    enum PsLookupResult: Equatable {
        case exited(status: Int32, wasSignaled: Bool, output: String)
        case failed
        case timedOut
    }

    enum ProcessExistenceResult: Equatable {
        case present
        case absent
        case unknown
    }

    /// Signal zero only queries existence. EPERM also establishes that a
    /// process exists; only ESRCH proves absence. Never pass a nonpositive
    /// pid to kill(), since those values select process groups.
    static func processExistence(_ pid: Int32) -> ProcessExistenceResult {
        guard pid > 0 else { return .unknown }
        if kill(pid, 0) == 0 { return .present }
        switch errno {
        case ESRCH: return .absent
        case EPERM: return .present
        default: return .unknown
        }
    }

    /// A failed/signaled ps is not evidence that its TARGET died. A
    /// successful birth read establishes identity; other completed reads
    /// require independent proof of absence before they can prune a record.
    /// Launch failures and timeouts remain uncertain without further probes.
    static func classifyPsLookup(_ result: PsLookupResult,
                                  existenceLookup: () -> ProcessExistenceResult) -> ProcessLookupResult {
        switch result {
        case .failed, .timedOut:
            return .lookupFailed
        case .exited(let status, let wasSignaled, let output):
            let birth = output.trimmingCharacters(in: .whitespacesAndNewlines)
            if !wasSignaled, status == 0, !birth.isEmpty { return .alive(birth) }
            return existenceLookup() == .absent ? .dead : .lookupFailed
        }
    }

    /// Starts the exit-wait deadline once the ps child has launched. Foundation's
    /// synchronous Process.run startup itself is not bounded by that deadline.
    /// Timeout cleanup kills only that child and allows another 0.1s for
    /// its exit receipt. Output is read with a
    /// nonblocking descriptor: neither a pipe inherited by a descendant nor
    /// a stalled writer can introduce a second, unbounded EOF wait.
    /// The executable/argument seam lets controls exercise this real runner.
    static func runPsLookup(_ pid: Int32, timeout: TimeInterval = 1.0,
                            executableURL: URL = URL(fileURLWithPath: "/bin/ps"),
                            arguments: [String]? = nil,
                            processStarted: (Process) -> Void = { _ in }) -> PsLookupResult {
        guard pid > 0, timeout.isFinite, timeout > 0 else { return .failed }
        let p = Process()
        p.executableURL = executableURL
        p.arguments = arguments ?? ["-p", String(pid), "-o", "lstart="]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = FileHandle.nullDevice
        let descriptor = pipe.fileHandleForReading.fileDescriptor
        let flags = fcntl(descriptor, F_GETFL)
        guard flags >= 0, fcntl(descriptor, F_SETFL, flags | O_NONBLOCK) == 0 else { return .failed }
        defer {
            try? pipe.fileHandleForReading.close()
            try? pipe.fileHandleForWriting.close()
        }
        let sema = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in sema.signal() }
        do { try p.run() } catch { return .failed }
        // The deadline starts AFTER the spawn returns. Under host saturation
        // the fork/exec itself can take most of a second (2026-11-25: ~15
        // lookups spent their whole budget before the child ran), and a
        // deadline set before p.run() charged that wait to the child.
        let deadline = DispatchTime.now() + timeout
        processStarted(p)
        if sema.wait(timeout: deadline) == .timedOut {
            if p.isRunning, p.processIdentifier > 0 { kill(p.processIdentifier, SIGKILL) }
            _ = sema.wait(timeout: .now() + 0.1)
            return .timedOut
        }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while data.count < buffer.count {
            let count = buffer.withUnsafeMutableBytes {
                Darwin.read(descriptor, $0.baseAddress, $0.count - data.count)
            }
            if count == 0 { break }
            if count < 0 {
                guard errno == EAGAIN || errno == EWOULDBLOCK else { return .failed }
                break
            }
            data.append(contentsOf: buffer.prefix(count))
        }
        guard data.count < buffer.count, let output = String(data: data, encoding: .utf8) else {
            return .failed
        }
        return .exited(status: p.terminationStatus,
                       wasSignaled: p.terminationReason == .uncaughtSignal, output: output)
    }

    static func lookupStatus(_ pid: Int32, timeout: TimeInterval = 1.0,
                             psLookup: (Int32, TimeInterval) -> PsLookupResult = {
                                 ChatProcessLedger.runPsLookup($0, timeout: $1)
                             },
                             existenceLookup: (Int32) -> ProcessExistenceResult = {
                                 ChatProcessLedger.processExistence($0)
                             }) -> ProcessLookupResult {
        guard pid > 0, timeout.isFinite, timeout > 0 else { return .lookupFailed }
        return classifyPsLookup(psLookup(pid, timeout), existenceLookup: { existenceLookup(pid) })
    }

    /// One target's outcome from `reapOneTarget`. `shouldPrune` is true
    /// ONLY for a FINAL status of `.dead` -- a still-alive or
    /// lookup-failed outcome is never pruned, so the only cleanup receipt
    /// for an unreachable or still-held proxy survives for the NEXT
    /// launch's `reconcileOrphansFromPreviousLaunch` (whose owner, by
    /// then, really will be dead) to retry, instead of being silently
    /// dropped here.
    ///
    /// `possiblyInterrupted` is true ONLY when the PRE-KILL revalidation
    /// (immediately before signaling, not the earlier batch selection)
    /// found the proxy genuinely alive and still matching its recorded
    /// identity. A ledger entry is evidence the proxy was RUNNING, never
    /// proof a response was actively mid-generation -- so this is
    /// deliberately the weaker, honest claim ("possibly interrupted"),
    /// and an entry that had ALREADY exited on its own before this
    /// instance even looked gets neither a signal nor this mark: there is
    /// nothing to report as interrupted for a lane that was not found
    /// running.
    struct ReapOutcome: Equatable {
        let entry: Entry
        let verifiedAliveBeforeSignal: Bool
        let signalSent: Bool
        let finalStatus: ProcessLookupResult

        var shouldPrune: Bool { finalStatus == .dead }
        var possiblyInterrupted: Bool { verifiedAliveBeforeSignal }
    }

    /// The pure per-target decision, injectable so every case in the
    /// matrix -- a SIGTERM the child ignores, a lookup that times out, an
    /// entry that already exited on its own before this instance got to
    /// it, a pid reused by an unrelated process in the gap since
    /// selection -- is unit-tested without a real `kill(2)` or a real
    /// `ps`. `preKillLookup` is consulted FIRST (point: revalidate
    /// immediately before acting, not only at the earlier batch
    /// selection): `signal` is called ONLY when that lookup confirms the
    /// target is still alive AND still reports the EXACT start time
    /// recorded at spawn (anything else -- dead, unresolvable, or a
    /// different process now holding that pid -- means there is nothing
    /// here that is still provably ours to touch). The bounded-wait
    /// POLLING loop (real time, repeated real `ps` calls) lives only in
    /// the real `reapOwnChatProxies` wrapper below; this function is
    /// called once per target with whatever `lookupAfterSignal` resolves
    /// to once that polling ends, mirroring the pure-core/real-wrapper
    /// split `reconcilePlan`/`reconcileOrphansFromPreviousLaunch` already
    /// uses.
    static func reapOneTarget(_ entry: Entry, preKillLookup: (Int32) -> ProcessLookupResult,
                               signal: (Int32) -> Bool,
                               lookupAfterSignal: (Int32) -> ProcessLookupResult) -> ReapOutcome {
        guard entry.pid > 0, !entry.lstart.isEmpty else {
            return ReapOutcome(entry: entry, verifiedAliveBeforeSignal: false,
                               signalSent: false, finalStatus: .lookupFailed)
        }
        let pre = preKillLookup(entry.pid)
        guard case .alive(let currentLstart) = pre, currentLstart == entry.lstart else {
            return ReapOutcome(entry: entry, verifiedAliveBeforeSignal: false,
                               signalSent: false, finalStatus: pre)
        }
        let sent = signal(entry.pid)
        let final = lookupAfterSignal(entry.pid)
        return ReapOutcome(entry: entry, verifiedAliveBeforeSignal: true,
                           signalSent: sent, finalStatus: final)
    }

    /// The production write-back reducer, shared with identity controls.
    /// Immutable receipt equality preserves a replacement recorded at a reused
    /// pid between selection and write-back; mutable lane metadata is irrelevant.
    static func pruningConfirmedEntries(_ entries: [Entry], outcomes: [ReapOutcome]) -> [Entry] {
        let confirmed = outcomes.filter { $0.shouldPrune }.map { $0.entry }
        return entries.filter { current in !confirmed.contains { $0.hasSameProcessReceipt(as: current) } }
    }

    /// One `ps -o pid=,lstart=` line per live pid, parsed. Pure.
    static func parseBatchLstart(_ output: String) -> [Int32: String] {
        var map: [Int32: String] = [:]
        for raw in output.split(separator: "\n") {
            let line = raw.trimmingCharacters(in: .whitespaces)
            guard let space = line.firstIndex(of: " "), let pid = Int32(line[..<space]), pid > 0 else { continue }
            let birth = line[space...].trimmingCharacters(in: .whitespaces)
            if !birth.isEmpty { map[pid] = birth }
        }
        return map
    }

    /// ONE ps spawn for many pids (pid -> lstart for each pid that exists), or
    /// nil when ps itself could not be read. A pid missing from the map is
    /// absent OR unreadable; the caller separates those with `processExistence`.
    /// The 2026-11-25 reap cost about 23 s because it spawned one ps per
    /// process (self plus 14 entries), each running into its own timeout.
    static func runBatchLstart(_ pids: [Int32], timeout: TimeInterval) -> [Int32: String]? {
        // ps refuses the WHOLE call for one out-of-range pid ("process id too
        // large"; macOS pids stop at 99999), so such a pid is left out of the
        // query and reads as absent; the caller then proves absence with kill(0).
        let unique = Array(Set(pids.filter { $0 > 0 && $0 <= 99_999 })).sorted()
        guard let first = unique.first else { return [:] }
        let result = runPsLookup(first, timeout: timeout, arguments: [
            "-o", "pid=,lstart=", "-p", unique.map(String.init).joined(separator: ",")])
        guard case .exited(let status, let signaled, let output) = result, !signaled else { return nil }
        let map = parseBatchLstart(output)
        // ps exits 1 when some pids are missing; empty output with any other
        // status is a failure, not "all dead".
        if map.isEmpty && status != 1 { return nil }
        return map
    }

    /// Reaps exactly THIS app instance's own live chat proxies -- the
    /// `recoverFromFreeze` cleanup that runs immediately before an
    /// auto-restart. An orphaned proxy keeps its claude session LIVE-HELD,
    /// which makes the relaunched app's `--resume` fail ("No conversation
    /// found"; claude refuses to resume a still-held session -- see
    /// `reference_claude_resume_live_session`), so this still terminates
    /// this instance's own proxies before exiting. What changed is the
    /// SELECTOR: never a blind `pkill -f "commandem chat"` (which reaches
    /// every chat proxy on the machine, any app instance's or any
    /// standalone CLI session's -- source-confirmed scope defect fixed
    /// here; which, if any, specific session that command line previously
    /// reaped is NOT independently established -- see
    /// docs/hang-recovery-audit.md). This always uses an exact pid+owner
    /// match via `ownedLiveEntries`, re-verified immediately before each
    /// signal via `reapOneTarget`, signalled individually by pid. A
    /// foreign/unknown-owner entry is never touched, never even
    /// considered.
    ///
    /// INTERIM, SCOPE-ONLY: this still ENDS this instance's own chats on
    /// a freeze-recovery restart -- it does not keep any of them alive.
    /// True continuity (adoption, not replay) needs a reconnect transport
    /// this code does not have; see docs/design-chat-proxy-adoption.md.
    /// Mission m-60289f3a tracks that remaining work as unfinished.
    ///
    /// 2026-11-25 incident (hang restart that took ~23 s and logged nothing):
    /// it now (1) ALWAYS writes a `RECOVERY-REAP-SUMMARY` line, on every
    /// return path including the early ones; (2) names every owned entry it
    /// could not resolve (`RECOVERY-REAP-UNRESOLVED`) instead of dropping it
    /// from selection silently; (3) by default reads process identity with one
    /// batched `ps` for selection and one for the pre-signal revalidation,
    /// and polls the exit with `kill(pid, 0)`; (4) stops starting new targets
    /// once `totalBudgetSeconds` is spent, leaving the rest in the ledger for
    /// the next launch's reconciler. An injected `statusLookup` keeps the
    /// original one-lookup-per-process behavior for the pure tests.
    @discardableResult
    static func reapOwnChatProxies(boundedWaitSeconds: TimeInterval = 0.3,
                                  lookupTimeout: TimeInterval = 1.0,
                                  totalBudgetSeconds: TimeInterval = 5.0,
                                  statusLookup injectedStatus: ((Int32, TimeInterval) -> ProcessLookupResult)? = nil,
                                  signal: (Int32) -> Bool = { $0 > 0 && kill($0, SIGTERM) == 0 },
                                  batchLookup: ([Int32], TimeInterval) -> [Int32: String]? = {
                                      ChatProcessLedger.runBatchLstart($0, timeout: $1)
                                  },
                                  monotonic: () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
                                  log: (String) -> Void = { ChatTrace.note($0) }) -> [Int32] {
        let t0 = monotonic()
        var lookups = 0
        func summary(_ fields: String) {
            log("RECOVERY-REAP-SUMMARY \(fields) lookups=\(lookups) "
                + "elapsedMs=\(Int(max(0, monotonic() - t0) * 1000))")
        }
        func unresolved(_ e: Entry, _ status: String, _ why: String) {
            log("RECOVERY-REAP-UNRESOLVED pid=\(e.pid) project=\(e.project) agent=\(e.agent) "
                + "signal=not-sent status=\(status) (\(why))")
        }
        guard boundedWaitSeconds.isFinite, boundedWaitSeconds >= 0,
              lookupTimeout.isFinite, lookupTimeout > 0,
              totalBudgetSeconds.isFinite, totalBudgetSeconds > 0 else {
            summary("outcome=invalid-arguments entries=0")
            return []
        }
        lock.lock()
        let entries = load()
        lock.unlock()
        guard !entries.isEmpty else {
            summary("outcome=empty-ledger entries=0")
            return []
        }
        let me = getpid()
        let ownedByMe = entries.filter { $0.ownerPid == me }

        // Selection-phase identity reads.
        var snapshot: [Int32: String]?
        if injectedStatus == nil {
            lookups += 1
            snapshot = batchLookup([me] + ownedByMe.map { $0.pid }, lookupTimeout)
        }
        func fromSnapshot(_ pid: Int32, _ map: [Int32: String]?) -> ProcessLookupResult {
            guard let map else {
                lookups += 1
                return lookupStatus(pid, timeout: lookupTimeout)
            }
            if let birth = map[pid], !birth.isEmpty { return .alive(birth) }
            return processExistence(pid) == .absent ? .dead : .lookupFailed
        }
        func select(_ pid: Int32) -> ProcessLookupResult {
            if let injectedStatus { lookups += 1; return injectedStatus(pid, lookupTimeout) }
            return fromSnapshot(pid, snapshot)
        }
        var seen: [Int32: ProcessLookupResult] = [:]
        let meStatus = select(me)
        guard case .alive(let meStart) = meStatus else {
            for e in ownedByMe { unresolved(e, "selfLookup-\(meStatus)", "this app's own identity could not be read, so ownership cannot be proven; left for the next launch's reconciler") }
            summary("outcome=self-lookup-failed entries=\(entries.count) ownedByMe=\(ownedByMe.count)")
            return []
        }
        let owned = ownedLiveEntries(entries: entries, selfPid: me, selfLstart: meStart,
                                    lstartLookup: { pid in
            let status = select(pid)
            seen[pid] = status
            guard case .alive(let birth) = status else { return "" }
            return birth
        })
        // An owner-matched entry whose identity read FAILED used to vanish from
        // selection without a trace. Name each one.
        for e in entries where e.ownerPid == me && e.ownerLstart == meStart {
            if case .lookupFailed? = seen[e.pid] {
                unresolved(e, "lookupFailed", "identity could not be read; left in the ledger for the next launch's reconciler")
            }
        }
        // Mission m-60289f3a: a transport-capable proxy (one this instance
        // spawned with a recorded transportDir) must be DETACHED, not
        // reaped -- the whole point of the opt-in unix-v1 bridge is that
        // the next launch's reservation step (ChatTransportAdoption) can
        // still reattach it. Reaping it here would end the very session a
        // forced recovery is supposed to let survive. Left untouched, its
        // own stdin EOF (this app's pipe closing when it force-exits moments
        // after this call returns) already makes the bridge process detach
        // and exit on its own -- see chat_transport_attach.go's doc comment
        // on that exact path.
        let mine = owned.filter { $0.transportDir == nil }
        let detached = owned.filter { $0.transportDir != nil }
        for skipped in detached {
            log("RECOVERY-DETACH-NOT-REAPED pid=\(skipped.pid) project=\(skipped.project) "
                + "agent=\(skipped.agent) (transport-capable; left for its own stdin EOF + the next "
                + "launch's reservation step, not reaped)")
        }
        guard !mine.isEmpty else {
            summary("outcome=nothing-to-reap entries=\(entries.count) ownedByMe=\(ownedByMe.count) detached=\(detached.count)")
            return []
        }

        // Pre-signal revalidation: one more batched read, taken immediately
        // before the signal loop (the default path), or the injected lookup.
        var preKillSnapshot: [Int32: String]?
        if injectedStatus == nil {
            lookups += 1
            preKillSnapshot = batchLookup(mine.map { $0.pid }, lookupTimeout)
        }
        func preKill(_ pid: Int32) -> ProcessLookupResult {
            if let injectedStatus { lookups += 1; return injectedStatus(pid, lookupTimeout) }
            return fromSnapshot(pid, preKillSnapshot)
        }
        // The polling window is shared across targets.
        let deadline = DispatchTime.now() + boundedWaitSeconds
        let budgetEnd = t0 + totalBudgetSeconds
        var outcomes: [ReapOutcome] = []
        var overBudget = 0
        for entry in mine {
            if monotonic() > budgetEnd {
                overBudget += 1
                unresolved(entry, "budget-exhausted", "the \(totalBudgetSeconds)s reap budget was spent before this target; left for the next launch's reconciler")
                continue
            }
            outcomes.append(reapOneTarget(entry,
                          preKillLookup: preKill,
                          signal: signal,
                          lookupAfterSignal: { pid in
                func current() -> ProcessLookupResult {
                    if let injectedStatus { lookups += 1; return injectedStatus(pid, lookupTimeout) }
                    switch processExistence(pid) {
                    case .absent: return .dead
                    case .present: return .alive(entry.lstart)
                    case .unknown: return .lookupFailed
                    }
                }
                var status = current()
                while status != .dead, DispatchTime.now() < deadline {
                    Thread.sleep(forTimeInterval: 0.05)
                    status = current()
                }
                return status
            }))
        }

        // Log the ACTUAL outcome, not the attempt: "RECOVERY-REAPED" is
        // earned only by a confirmed exit. A still-alive or
        // lookup-uncertain target gets a distinctly-named, honest line --
        // never the success label -- so a durable log reader can tell
        // "cleaned up" from "left for the next launch to retry" without
        // re-deriving it from the ledger.
        for o in outcomes {
            if o.shouldPrune {
                let how = o.signalSent ? "signalled and confirmed exited"
                                        : "exit confirmed; termination signal not sent successfully"
                log("RECOVERY-REAPED pid=\(o.entry.pid) project=\(o.entry.project) "
                    + "agent=\(o.entry.agent) (\(how); this instance's own proxy)")
            } else {
                log("RECOVERY-REAP-UNRESOLVED pid=\(o.entry.pid) project=\(o.entry.project) "
                    + "agent=\(o.entry.agent) signal=\(o.signalSent ? "sent" : "not-sent") "
                    + "status=\(o.finalStatus) (left in the ledger for the next launch's "
                    + "reconciler to retry; this restart cannot confirm it exited)")
            }
            if o.possiblyInterrupted, let pref = o.entry.preferenceKey, !pref.isEmpty {
                ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: ChatRegistry.namespace(forLaneKey: pref), agent: o.entry.agent))
            }
        }

        if outcomes.contains(where: { $0.shouldPrune }) {
            lock.lock()
            save(pruningConfirmedEntries(load(), outcomes: outcomes))
            lock.unlock()
        }
        let reaped = outcomes.filter { $0.shouldPrune }.count
        summary("outcome=done entries=\(entries.count) ownedByMe=\(ownedByMe.count) targeted=\(mine.count) "
                + "reaped=\(reaped) unresolved=\(outcomes.count - reaped + overBudget) "
                + "detached=\(detached.count) overBudget=\(overBudget)")
        return mine.map { $0.pid }
    }

    enum OrphanReconciliationDisposition: String, Equatable {
        case invalidIdentity
        case liveOwner
        case lookupUncertain
        case receiptUnresolved
        case confirmedDead
        case obsoleteProxyIdentity
        case signalFailed
        case survivedSignal
        case exitUncertain
    }

    struct OrphanReconciliationOutcome: Equatable {
        let entry: Entry
        let disposition: OrphanReconciliationDisposition
        let verifiedAliveBeforeSignal: Bool
        let signalSent: Bool

        var shouldPrune: Bool {
            disposition == .confirmedDead || disposition == .obsoleteProxyIdentity
        }
        // A verified-live orphan can justify a qualified notice, never proof
        // of an active response or of a successful termination.
        var possiblyInterrupted: Bool { verifiedAliveBeforeSignal }
    }

    /// nil means the birth still matches. Empty/failed reads are uncertainty,
    /// whereas a nonempty different birth makes this old receipt obsolete.
    private static func launchProxyDisposition(_ entry: Entry,
                                               status: ProcessLookupResult) -> OrphanReconciliationDisposition? {
        switch status {
        case .dead: return .confirmedDead
        case .lookupFailed: return .lookupUncertain
        case .alive(let birth):
            guard !birth.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return .lookupUncertain }
            return birth == entry.lstart ? nil : .obsoleteProxyIdentity
        }
    }

    /// nil means an eligible orphan. Older entries with BOTH owner fields
    /// absent retain the primary-launch-before-spawn compatibility contract.
    /// Partial or malformed owner metadata is unresolved, never legacy proof.
    private static func launchOwnerDisposition(_ entry: Entry,
                                               lookup: (Int32) -> ProcessLookupResult) -> OrphanReconciliationDisposition? {
        if entry.ownerPid == nil, entry.ownerLstart == nil { return nil }
        guard let owner = entry.ownerPid, owner > 0,
              let ownerBirth = entry.ownerLstart,
              !ownerBirth.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return .invalidIdentity }
        switch lookup(owner) {
        case .dead: return nil
        case .lookupFailed: return .lookupUncertain
        case .alive(let birth):
            guard !birth.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return .lookupUncertain }
            return birth == ownerBirth ? .liveOwner : nil
        }
    }

    /// Production write-back matches the immutable receipt, including birth and
    /// owner. A replacement appended during a lookup/signal must survive.
    static func pruningReconciledEntries(_ entries: [Entry],
                                        outcomes: [OrphanReconciliationOutcome]) -> [Entry] {
        let obsolete = outcomes.filter { $0.shouldPrune }.map { $0.entry }
        return entries.filter { current in !obsolete.contains { $0.hasSameProcessReceipt(as: current) } }
    }

    /// Launch must not turn a failed receipt read/decode into an empty ledger
    /// and then overwrite it. Missing/unreadable state is unresolved here.
    private static func loadLaunchEntries() -> [Entry]? {
        guard let data = try? Data(contentsOf: path) else { return nil }
        return try? JSONDecoder().decode([Entry].self, from: data)
    }

    private static func saveLaunchEntries(_ entries: [Entry]) -> Bool {
        guard let data = try? JSONEncoder().encode(entries) else { return false }
        do {
            try data.write(to: path, options: .atomic)
            return true
        } catch {
            return false
        }
    }

    /// Launch cleanup, still NOT adoption. Call only for the primary instance
    /// before any new proxy can spawn. Matching live owners, uncertain reads,
    /// unsuccessful signals and surviving proxies remain for a later retry.
    /// The shared monotonic polling window is separate from each lookup's
    /// timeout; target count and synchronous Process.run startup mean this is
    /// not a total startup-time bound. The bounded runner additionally allows
    /// up to 0.1s for cleanup of its own timed-out ps child.
    @discardableResult
    static func reconcileOrphansFromPreviousLaunch(
        boundedWaitSeconds: TimeInterval = 0.3,
        lookupTimeout: TimeInterval = 1.0,
        statusLookup: (Int32, TimeInterval) -> ProcessLookupResult = {
            ChatProcessLedger.lookupStatus($0, timeout: $1)
        },
        signal: (Int32) -> Bool = { $0 > 0 && kill($0, SIGTERM) == 0 }
    ) -> [OrphanReconciliationOutcome] {
        guard boundedWaitSeconds.isFinite, boundedWaitSeconds >= 0,
              lookupTimeout.isFinite, lookupTimeout > 0 else { return [] }
        lock.lock()
        let loaded = loadLaunchEntries()
        lock.unlock()
        guard let entries = loaded, !entries.isEmpty else { return [] }
        let selections = entries.map { entry -> (entry: Entry, disposition: OrphanReconciliationDisposition?) in
            guard entry.pid > 0,
                  !entry.lstart.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return (entry, .invalidIdentity) }
            if let disposition = launchProxyDisposition(entry, status: statusLookup(entry.pid, lookupTimeout)) {
                return (entry, disposition)
            }
            return (entry, launchOwnerDisposition(entry, lookup: { statusLookup($0, lookupTimeout) }))
        }
        let deadline = DispatchTime.now() + boundedWaitSeconds
        let outcomes = selections.map { selection -> OrphanReconciliationOutcome in
            let entry = selection.entry
            let retained: (OrphanReconciliationDisposition) -> OrphanReconciliationOutcome = {
                OrphanReconciliationOutcome(entry: entry, disposition: $0,
                                            verifiedAliveBeforeSignal: false, signalSent: false)
            }
            if let disposition = selection.disposition { return retained(disposition) }
            // Re-check owner eligibility, then the proxy birth as the last
            // lookup immediately before signaling. Lookups and kill are not
            // atomic; this reduces the race window rather than eliminating it.
            if let disposition = launchOwnerDisposition(entry, lookup: { statusLookup($0, lookupTimeout) }) {
                return retained(disposition)
            }
            if let disposition = launchProxyDisposition(entry, status: statusLookup(entry.pid, lookupTimeout)) {
                return retained(disposition)
            }
            // The process may still have the same birth while its ledger
            // ownership changed during a lookup. A missing/replaced/unreadable
            // exact receipt blocks this old selection without touching it.
            lock.lock()
            let receiptIsCurrent = loadLaunchEntries()?.contains(where: { $0.hasSameProcessReceipt(as: entry) }) == true
            lock.unlock()
            guard receiptIsCurrent else { return retained(.receiptUnresolved) }
            let sent = signal(entry.pid)
            ChatTrace.note("ORPHAN-RECONCILE-ATTEMPT pid=\(entry.pid) project=\(entry.project) "
                           + "agent=\(entry.agent) signal=\(sent ? "sent" : "failed") "
                           + "(verified-live orphan; termination requested, exit not yet confirmed)")
            var finalStatus = statusLookup(entry.pid, lookupTimeout)
            while (launchProxyDisposition(entry, status: finalStatus) == nil
                   || launchProxyDisposition(entry, status: finalStatus) == .lookupUncertain),
                  DispatchTime.now() < deadline {
                Thread.sleep(forTimeInterval: 0.05)
                finalStatus = statusLookup(entry.pid, lookupTimeout)
            }
            let disposition: OrphanReconciliationDisposition
            switch launchProxyDisposition(entry, status: finalStatus) {
            case .some(.confirmedDead): disposition = .confirmedDead
            case .some(.obsoleteProxyIdentity): disposition = .obsoleteProxyIdentity
            case .some: disposition = .exitUncertain
            case .none: disposition = sent ? .survivedSignal : .signalFailed
            }
            return OrphanReconciliationOutcome(entry: entry, disposition: disposition,
                                                verifiedAliveBeforeSignal: true, signalSent: sent)
        }

        for outcome in outcomes {
            let entry = outcome.entry
            ChatTrace.note("ORPHAN-RECONCILE-OUTCOME pid=\(entry.pid) project=\(entry.project) "
                           + "agent=\(entry.agent) status=\(outcome.disposition.rawValue) "
                           + "attempted=\(outcome.verifiedAliveBeforeSignal) signal=\(outcome.signalSent ? "sent" : "not-sent") "
                           + "receipt=\(outcome.shouldPrune ? "prune-eligible" : "keep-requested")")
            if outcome.possiblyInterrupted, let pref = entry.preferenceKey, !pref.isEmpty {
                ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: ChatRegistry.namespace(forLaneKey: pref), agent: entry.agent))
            }
        }
        if outcomes.contains(where: { $0.shouldPrune }) {
            lock.lock()
            if let current = loadLaunchEntries() {
                if !saveLaunchEntries(pruningReconciledEntries(current, outcomes: outcomes)) {
                    ChatTrace.note("ORPHAN-RECONCILE-WRITEBACK-UNRESOLVED (ledger write failed; pruning not confirmed)")
                }
            } else {
                ChatTrace.note("ORPHAN-RECONCILE-WRITEBACK-UNRESOLVED (ledger read/decode failed; receipts left unchanged)")
            }
            lock.unlock()
        }
        return outcomes
    }
}
