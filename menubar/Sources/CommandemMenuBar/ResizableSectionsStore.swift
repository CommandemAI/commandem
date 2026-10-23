import Foundation

/// One preference and one serial writer for all section splits. Call commit
/// only at completed interactions; native drag ticks never call this store.
@MainActor
final class ResizableSectionsStore {
    static let shared = ResizableSectionsStore()
    nonisolated static let key = "commandem.resizableSections"

    struct Scope: Codable, Hashable, Equatable, Sendable {
        let component: String
        let project: String?

        // Registry identity is byte-exact. Swift String's canonical Unicode
        // equality would otherwise merge two distinct registered names.
        static func == (lhs: Self, rhs: Self) -> Bool {
            guard lhs.component.utf8.elementsEqual(rhs.component.utf8) else { return false }
            switch (lhs.project, rhs.project) {
            case (nil, nil): return true
            case let (left?, right?): return left.utf8.elementsEqual(right.utf8)
            default: return false
            }
        }

        func hash(into hasher: inout Hasher) {
            hasher.combine(Data(component.utf8))
            hasher.combine(project != nil)
            if let project { hasher.combine(Data(project.utf8)) }
        }
    }

    private struct Record: Codable {
        let scope: Scope
        let states: [ResizableSectionState]
    }
    private struct Document: Codable {
        let version: Int
        let entries: [Record]
    }
    private struct Waiter {
        let scope: Scope
        let completion: ([ResizableSectionState]?) -> Void
    }

    /// These closures are accessed only on the serial worker, including injected
    /// test I/O. UserDefaults itself supports access from that worker.
    private final class Backend: @unchecked Sendable {
        let read: () -> String?
        let write: (String?) -> Void
        init(read: @escaping () -> String?, write: @escaping (String?) -> Void) {
            self.read = read; self.write = write
        }
    }

    private let worker = DispatchQueue(label: "commandem.resizable-sections", qos: .utility)
    private let backend: Backend
    private var cache: [Scope: [ResizableSectionState]] = [:]
    private var loaded = false
    private var readToken: UUID?
    private var waiters: [Waiter] = []
    private var pending: [Scope: [ResizableSectionState]] = [:]
    private var scheduledWrite: Task<Void, Never>?
    private var generation = 0
    private var resetObservers: [UUID: () -> Void] = [:]

    init(defaults: UserDefaults = TestPrefsOverride.defaults,
         read: (() -> String?)? = nil, write: ((String?) -> Void)? = nil) {
        backend = Backend(read: read ?? { defaults.string(forKey: Self.key) },
                          write: write ?? { value in
                              if let value { defaults.set(value, forKey: Self.key) }
                              else { defaults.removeObject(forKey: Self.key) }
                          })
    }

    /// Nonblocking even when cached: completion always runs later on the main
    /// actor. A commit while a physical read is pending wins over that read.
    func load(scope: Scope, completion: @escaping ([ResizableSectionState]?) -> Void) {
        if loaded {
            let ticket = generation
            Task { @MainActor [weak self] in
                await Task.yield()
                guard let self, self.generation == ticket else { completion(nil); return }
                completion(self.cache[scope])
            }
            return
        }
        waiters.append(Waiter(scope: scope, completion: completion))
        guard readToken == nil else { return }
        let token = UUID(); readToken = token
        let backend = backend
        worker.async { [weak self] in
            let values = Self.decode(backend.read())
            Task { @MainActor [weak self] in
                guard let self, self.readToken == token else { return }
                self.readToken = nil
                // cache contains interactions completed after the read began.
                self.cache = values.merging(self.cache) { _, newest in newest }
                self.loaded = true
                let callbacks = self.waiters; self.waiters.removeAll()
                for callback in callbacks { callback.completion(self.cache[callback.scope]) }
            }
        }
    }

    func commit(scope: Scope, states: [ResizableSectionState]) {
        guard Self.valid(states), cache[scope] != states else { return }
        cache[scope] = states
        pending[scope] = states
        guard scheduledWrite == nil else { return }
        // Coalesce completed interactions in this actor turn into one JSON
        // transaction. There is no elapsed-time debounce or per-tick write.
        scheduledWrite = Task { @MainActor [weak self] in
            await Task.yield()
            guard !Task.isCancelled, let self else { return }
            self.scheduledWrite = nil
            self.enqueuePendingWrite()
        }
    }

    @discardableResult
    func observeReset(_ callback: @escaping () -> Void) -> UUID {
        let id = UUID(); resetObservers[id] = callback; return id
    }
    func removeResetObserver(_ id: UUID) { resetObservers.removeValue(forKey: id) }

    func reset() {
        generation += 1
        scheduledWrite?.cancel(); scheduledWrite = nil
        pending.removeAll(); cache.removeAll(); loaded = true; readToken = nil
        let callbacks = waiters; waiters.removeAll()
        for callback in callbacks { callback.completion(nil) }
        // Serialized after any physical write already in flight, so an old
        // write cannot resurrect state after reset. Later commits follow it.
        let backend = backend
        worker.async { backend.write(nil) }
        for callback in Array(resetObservers.values) { callback() }
    }

    /// Drain pending transactions without blocking the main actor. Also useful
    /// for bounded host verification; ordinary UI callers never need to wait.
    func flushForTesting() async {
        scheduledWrite?.cancel(); scheduledWrite = nil
        enqueuePendingWrite()
        await withCheckedContinuation { continuation in
            worker.async { continuation.resume() }
        }
    }

    private func enqueuePendingWrite() {
        guard !pending.isEmpty else { return }
        let changes = pending; pending.removeAll()
        let backend = backend
        worker.async {
            var values = Self.decode(backend.read())
            let previous = values
            values.merge(changes) { _, newest in newest }
            guard values != previous, let encoded = Self.encode(values) else { return }
            backend.write(encoded)
        }
    }

    nonisolated private static func valid(_ states: [ResizableSectionState]) -> Bool {
        guard states.count <= 32, Set(states.map(\.id)).count == states.count else { return false }
        return states.allSatisfy {
            !$0.id.isEmpty && $0.fraction.isFinite && $0.fraction > 0 && $0.fraction <= 1
                && $0.restoreFraction.isFinite && $0.restoreFraction > 0 && $0.restoreFraction <= 1
        }
    }

    nonisolated private static func decode(_ raw: String?) -> [Scope: [ResizableSectionState]] {
        guard let raw, raw.utf8.count <= 1024 * 1024,
              let document = try? JSONDecoder().decode(Document.self, from: Data(raw.utf8)),
              document.version == 1, document.entries.count <= 512 else { return [:] }
        var result: [Scope: [ResizableSectionState]] = [:]
        for entry in document.entries where valid(entry.states) && !entry.scope.component.isEmpty {
            result[entry.scope] = entry.states
        }
        return result
    }

    nonisolated private static func encode(_ values: [Scope: [ResizableSectionState]]) -> String? {
        let entries = values.map { Record(scope: $0.key, states: $0.value) }.sorted {
            if !$0.scope.component.utf8.elementsEqual($1.scope.component.utf8) {
                return $0.scope.component.utf8.lexicographicallyPrecedes($1.scope.component.utf8)
            }
            if ($0.scope.project == nil) != ($1.scope.project == nil) { return $0.scope.project == nil }
            return ($0.scope.project ?? "").utf8.lexicographicallyPrecedes(($1.scope.project ?? "").utf8)
        }
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        guard entries.count <= 512, let data = try? encoder.encode(Document(version: 1, entries: entries)),
              data.count <= 1024 * 1024 else { return nil }
        return String(decoding: data, as: UTF8.self)
    }
}
