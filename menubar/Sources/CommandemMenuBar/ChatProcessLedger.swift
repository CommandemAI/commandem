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
    }

    private static let path: URL = ThemeStore.supportDir.appendingPathComponent("chat_processes.json")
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
    static func record(pid: Int32, project: String, agent: String) {
        let start = realLstart(pid)
        guard !start.isEmpty else { return } // pid already gone; nothing to track
        lock.lock(); defer { lock.unlock() }
        var entries = load()
        entries.removeAll { $0.pid == pid } // a recycled pid replacing a stale entry
        entries.append(Entry(pid: pid, lstart: start, project: project, agent: agent))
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
    static func reconcilePlan(entries: [Entry], lstartLookup: (Int32) -> String) -> [Entry] {
        entries.filter { entry in
            let current = lstartLookup(entry.pid)
            return !current.isEmpty && current == entry.lstart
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
        }
        lock.lock()
        var remaining = load()
        remaining.removeAll { entry in entries.contains(entry) }
        save(remaining)
        lock.unlock()
    }
}
