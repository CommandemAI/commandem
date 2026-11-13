import Foundation

/// Runtime membership/lifetime rows and each exact owner's last idle cohort.
/// Relaunch sampling reads the cohort; no state is persisted or used by freeze recovery.
enum RelaunchChatInventory {
    private static let store = Store()
    static func publish(_ rows: [(key: String, chat: RelaunchGuardChat)]) { store.publish(rows) }
    static func update(key: String, chat: RelaunchGuardChat) { store.update(key: key, chat: chat) }
    static func observedSnapshot() -> [RelaunchGuardChat]? { store.observedSnapshot() }
    static func recordIdleBaseline(chatID: String, baseline: RelaunchIdleBaseline.Baseline) -> Bool {
        store.recordIdleBaseline(chatID: chatID, baseline: baseline)
    }
    static func idleBaseline(chatID: String) -> RelaunchIdleBaseline.Baseline? { store.idleBaseline(chatID: chatID) }

    #if DEBUG
    static func snapshotForTesting() -> Store.SnapshotForTesting { store.snapshotForTesting() }

    /// A registry fixture must not prune the surrounding worker's saved idle cohorts. Publication of
    /// only its new membership would otherwise destroy those baselines even after rows were restored.
    @MainActor static func withRestoredStateForTesting<Result>(
        _ body: @MainActor () async throws -> Result
    ) async rethrows -> Result {
        let previous = store.snapshotForTesting()
        defer { store.restoreForTesting(previous) }
        return try await body()
    }
    #endif

    final class Store: @unchecked Sendable {
        private let lock = NSLock()
        private var rows: [String: RelaunchGuardChat]?
        private var idleBaselines: [String: RelaunchIdleBaseline.Baseline] = [:]

        #if DEBUG
        struct SnapshotForTesting: Equatable {
            fileprivate let rows: [String: RelaunchGuardChat]?
            fileprivate let idleBaselines: [String: RelaunchIdleBaseline.Baseline]
        }
        func snapshotForTesting() -> SnapshotForTesting {
            lock.lock(); defer { lock.unlock() }
            return .init(rows: rows, idleBaselines: idleBaselines)
        }
        func restoreForTesting(_ snapshot: SnapshotForTesting) {
            lock.lock(); defer { lock.unlock() }
            rows = snapshot.rows
            idleBaselines = snapshot.idleBaselines
        }
        #endif

        private func contentFree(_ chat: RelaunchGuardChat) -> RelaunchGuardChat {
            .init(id: chat.id, label: "", agent: chat.agent, busy: chat.busy,
                  live: chat.live, pid: chat.pid, willDetach: chat.willDetach)
        }
        func publish(_ members: [(key: String, chat: RelaunchGuardChat)]) {
            lock.lock(); defer { lock.unlock() }
            guard members.count <= 4096, members.allSatisfy({ !$0.key.isEmpty }),
                  Set(members.map(\.key)).count == members.count else {
                rows = nil; idleBaselines.removeAll(); return
            }
            rows = Dictionary(uniqueKeysWithValues: members.map { ($0.key, contentFree($0.chat)) })
            pruneIdleBaselines()
        }
        func update(key: String, chat: RelaunchGuardChat) {
            lock.lock(); defer { lock.unlock() }
            guard rows?[key] != nil else { return }
            rows?[key] = contentFree(chat)
            pruneIdleBaselines()
        }
        func recordIdleBaseline(chatID: String, baseline: RelaunchIdleBaseline.Baseline) -> Bool {
            lock.lock(); defer { lock.unlock() }
            guard let rows else { return false }
            let owners = rows.values.filter { $0.id == chatID }
            guard owners.count == 1, let owner = owners.first,
                  owner.live, !owner.busy, owner.pid == baseline.proxy.pid,
                  baseline.proxy.valid, baseline.primary.valid,
                  baseline.descendants.contains(baseline.primary),
                  baseline.descendants.count <= RelaunchIdleBaseline.maximumDescendants,
                  baseline.descendants.allSatisfy(\.valid),
                  idleBaselines[chatID] != nil || idleBaselines.count < 128 else { return false }
            // Exact coordinator rule: EACH successful turn-end replaces the
            // full cohort. This is not a monotonic/intersection interpretation.
            idleBaselines[chatID] = baseline
            return true
        }
        func idleBaseline(chatID: String) -> RelaunchIdleBaseline.Baseline? {
            lock.lock(); defer { lock.unlock() }
            guard let rows, rows.values.filter({ $0.id == chatID && $0.live }).count == 1 else { return nil }
            return idleBaselines[chatID]
        }
        private func pruneIdleBaselines() {
            let current = Set((rows ?? [:]).values.filter(\.live).map(\.id))
            idleBaselines = idleBaselines.filter { current.contains($0.key) }
        }
        func observedSnapshot() -> [RelaunchGuardChat]? {
            lock.lock(); defer { lock.unlock() }
            return rows?.sorted { $0.key < $1.key }.map(\.value)
        }
    }
}
