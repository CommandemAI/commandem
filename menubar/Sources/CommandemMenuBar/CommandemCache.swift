import Foundation

// CommandemCache is a process-wide, TTL / stale-while-revalidate cache for the
// results of `commandem <verb> --json` fetches. Detail panes carry
// `.id(project.name)`, so switching tabs OR projects tears the pane down and
// re-fires its `.task` -- re-spawning the verb from scratch every time. Routing
// a fetch through this cache makes a repeat open paint INSTANTLY: within the
// fresh window the subprocess is skipped entirely; after it, the cached value
// still serves while a refetch revalidates.
//
// Keyed by a string -- a project name for per-project verbs (stats/sessions/
// config/roadmap/health), or "" for a whole-registry verb (usage/history/
// queue). NSLock-guarded and FIFO-bounded so it can't grow without limit.
// Display-only: claude/the CLI remain the source of truth. Generalizes
// SessionGraphCache (which predates this and keeps its own copy).
final class CommandemCache<Value> {
    private struct Entry { let value: Value; let at: Date }
    private var store: [String: Entry] = [:]
    private var order: [String] = []
    private let lock = NSLock()
    private let freshWindow: TimeInterval
    private let limit: Int

    init(freshWindow: TimeInterval = 30, limit: Int = 64) {
        self.freshWindow = freshWindow
        self.limit = limit
    }

    // cached returns (value, fresh). fresh == true means the entry is within the
    // TTL, so the caller may skip the refetch entirely; otherwise serve it but
    // revalidate in the background.
    func cached(_ key: String) -> (value: Value, fresh: Bool)? {
        lock.lock(); defer { lock.unlock() }
        guard let e = store[key] else { return nil }
        return (e.value, Date().timeIntervalSince(e.at) < freshWindow)
    }

    func set(_ key: String, _ value: Value) {
        lock.lock(); defer { lock.unlock() }
        if store[key] == nil { order.append(key) }
        store[key] = Entry(value: value, at: Date())
        if store.count > limit {
            let drop = order.removeFirst()
            store.removeValue(forKey: drop)
        }
    }

    // invalidate drops a key so the next fetch misses -- what a Refresh button
    // wants (force fresh) alongside re-firing the pane's .task.
    func invalidate(_ key: String) {
        lock.lock(); defer { lock.unlock() }
        store.removeValue(forKey: key)
    }
}
