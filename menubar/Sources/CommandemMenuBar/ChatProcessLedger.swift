import Foundation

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
