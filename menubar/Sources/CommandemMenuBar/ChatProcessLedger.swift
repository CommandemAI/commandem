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
/// Design mirrors ReconcileStaleRuns deliberately, including the injectable-
/// liveness split (reconcilePlan is pure and unit-tested; reconcile* below
/// supplies the real `ps`-shelling lookup, the same relationship
/// reconcileStale has to ReconcileStaleRuns): record pid + start time on
/// spawn (the start time defends against PID reuse -- an unrelated process
/// could reclaim a dead child's pid before the ledger is pruned), remove the
/// entry on a normal stop(), and reconcile once at app launch (before any
/// chat is created, so every ledger entry can only be a leftover from a
/// PREVIOUS, now-dead instance of this app): anything alive gets SIGTERM'd
/// (an app-launch orphan has nothing attached to its stdin/stdout, so there
/// is nothing to preserve -- terminating it is strictly a cleanup, never a
/// user-visible interruption), anything already dead is just pruned.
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
    }

    // 2026-09-27 incident: this was the REAL support dir under XCTest too, so
    // every `swift test` run (every menubar commit's pre-commit hook) read the
    // RUNNING app's ledger, found its live chat proxies alive with matching
    // start times, and SIGTERMed them -- every open chat "stalled" whenever
    // any agent committed Swift. Tests now get a private per-process file,
    // and reconcilePlan additionally refuses to touch a proxy whose owner is
    // still alive.
    private static var path: URL {
        if NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil {
            return FileManager.default.temporaryDirectory
                .appendingPathComponent("commandem-test-\(getpid())-chat_processes.json")
        }
        return ThemeStore.supportDir.appendingPathComponent("chat_processes.json")
    }
    private static let lock = NSLock()

    private static func load() -> [Entry] {
        guard let data = try? Data(contentsOf: path),
              let entries = try? JSONDecoder().decode([Entry].self, from: data) else { return [] }
        return entries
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
                     ownerPid: me, ownerLstart: realLstart(me), preferenceKey: preferenceKey))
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

    /// The pure decision: which ledger entries are genuine orphans that must
    /// be killed. An entry is a leftover from a crashed previous launch only
    /// when its pid is CURRENTLY alive AND that live process's own start
    /// time still matches what was recorded -- a mismatch (or an empty
    /// lookup, meaning the pid is dead) means either the process already
    /// exited on its own or an unrelated process has since reused the pid;
    /// either way it is not ours to touch, only to prune from the ledger.
    /// Injectable lookup (mirrors internal/agents.reconcileStale's alive/
    /// lstart parameters) so this is unit-tested without spawning processes.
    /// An entry whose recorded OWNER (the app that spawned it) is still alive
    /// with the same start time is not an orphan -- it belongs to a running
    /// instance and is never killed, whoever calls this.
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

    /// Starts an exit-wait deadline before launching the ps child. Foundation's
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
        let deadline = DispatchTime.now() + timeout
        do { try p.run() } catch { return .failed }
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
    /// Full Entry equality preserves any replacement recorded at a reused
    /// pid between selection and write-back; uncertain/live outcomes remain.
    static func pruningConfirmedEntries(_ entries: [Entry], outcomes: [ReapOutcome]) -> [Entry] {
        let confirmed = outcomes.filter { $0.shouldPrune }.map { $0.entry }
        return entries.filter { !confirmed.contains($0) }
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
    @discardableResult
    static func reapOwnChatProxies(boundedWaitSeconds: TimeInterval = 0.3,
                                  lookupTimeout: TimeInterval = 1.0,
                                  statusLookup: (Int32, TimeInterval) -> ProcessLookupResult = {
                                      ChatProcessLedger.lookupStatus($0, timeout: $1)
                                  },
                                  signal: (Int32) -> Bool = { $0 > 0 && kill($0, SIGTERM) == 0 }) -> [Int32] {
        guard boundedWaitSeconds.isFinite, boundedWaitSeconds >= 0,
              lookupTimeout.isFinite, lookupTimeout > 0 else { return [] }
        lock.lock()
        let entries = load()
        lock.unlock()
        guard !entries.isEmpty else { return [] }
        let me = getpid()
        guard case .alive(let meStart) = statusLookup(me, lookupTimeout) else { return [] }
        let mine = ownedLiveEntries(entries: entries, selfPid: me, selfLstart: meStart,
                                    lstartLookup: { pid in
            guard case .alive(let birth) = statusLookup(pid, lookupTimeout) else { return "" }
            return birth
        })
        guard !mine.isEmpty else { return [] }

        // The polling window is shared across targets. Each lookup has its
        // own finite timeout (including selection and revalidation), so this
        // is not a claim that the entire multi-target helper takes 0.3s.
        let deadline = DispatchTime.now() + boundedWaitSeconds
        let outcomes: [ReapOutcome] = mine.map { entry in
            reapOneTarget(entry,
                          preKillLookup: { statusLookup($0, lookupTimeout) },
                          signal: signal,
                          lookupAfterSignal: { pid in
                var status = statusLookup(pid, lookupTimeout)
                while status != .dead, DispatchTime.now() < deadline {
                    Thread.sleep(forTimeInterval: 0.05)
                    status = statusLookup(pid, lookupTimeout)
                }
                return status
            })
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
                ChatTrace.note("RECOVERY-REAPED pid=\(o.entry.pid) project=\(o.entry.project) "
                               + "agent=\(o.entry.agent) (\(how); this instance's own proxy)")
            } else {
                ChatTrace.note("RECOVERY-REAP-UNRESOLVED pid=\(o.entry.pid) project=\(o.entry.project) "
                               + "agent=\(o.entry.agent) signal=\(o.signalSent ? "sent" : "not-sent") "
                               + "status=\(o.finalStatus) (left in the ledger for the next launch's "
                               + "reconciler to retry; this restart cannot confirm it exited)")
            }
            if o.possiblyInterrupted, let pref = o.entry.preferenceKey, !pref.isEmpty {
                ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: pref, agent: o.entry.agent))
            }
        }

        if outcomes.contains(where: { $0.shouldPrune }) {
            lock.lock()
            save(pruningConfirmedEntries(load(), outcomes: outcomes))
            lock.unlock()
        }
        return mine.map { $0.pid }
    }

    /// Reconciles orphaned chat proxies left by a crashed PREVIOUS instance
    /// of this app. Call exactly once, at launch, before any chat is
    /// created (so every remaining entry is necessarily a leftover, never
    /// something this instance itself just spawned). Best-effort and silent
    /// on success; logs only what it actually kills, via ChatTrace so it is
    /// visible in chat_events.log alongside the rest of the lifecycle trace.
    /// Every examined entry is pruned from the ledger regardless of outcome
    /// -- there is no "leave it for next time" case, since a future
    /// record() call only ever adds entries for THIS instance's own spawns.
    static func reconcileOrphansFromPreviousLaunch() {
        lock.lock()
        let entries = load()
        lock.unlock()
        guard !entries.isEmpty else { return }
        let toKill = reconcilePlan(entries: entries, lstartLookup: realLstart)
        for e in toKill {
            kill(e.pid, SIGTERM)
            ChatTrace.note("ORPHAN-RECONCILED pid=\(e.pid) project=\(e.project) agent=\(e.agent) "
                           + "(leftover from a crashed previous launch, terminated)")
            // The ledger only ever tracks pid LIVENESS, never turn state, so a
            // genuine orphan found still running is read conservatively as
            // "this lane's turn was plausibly in flight when the previous
            // instance died" -- marked once per (pane, agent) lane so the
            // next time that exact tab reconnects it can say so, rather than
            // silently replaying history as if nothing happened. An entry
            // from a pre-this-field ledger (preferenceKey == nil) is still
            // killed above; it just cannot be attributed to one tab.
            if let pref = e.preferenceKey, !pref.isEmpty {
                ChatInterruptedPrefs.mark(for: ChatRegistry.chatStorageKey(for: pref, agent: e.agent))
            }
        }
        lock.lock()
        var remaining = load()
        remaining.removeAll { entry in entries.contains(entry) }
        save(remaining)
        lock.unlock()
    }
}
