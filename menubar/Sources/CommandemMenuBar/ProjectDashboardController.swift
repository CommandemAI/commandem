// Generic UI lifetime/cache orchestration; no wire decoding, argv or Go joins.
import Combine
import Foundation

@MainActor
final class ProjectDashboardController<Value: Equatable & Sendable>: ObservableObject {
    /// Caller supplies an already resolved context. mountID is a UI lifetime
    /// fence, never proof of registry, process or business authority.
    struct Context: Equatable, Sendable {
        let project: String
        let executable: String
        let mountID: UUID

        static func == (lhs: Self, rhs: Self) -> Bool {
            lhs.project.utf8.elementsEqual(rhs.project.utf8)
                && lhs.executable.utf8.elementsEqual(rhs.executable.utf8)
                && lhs.mountID == rhs.mountID
        }
    }

    struct Request: Equatable, Sendable {
        let id: UUID
        let context: Context
        let generation: UUID
    }

    enum Failure: Equatable, Sendable { case loadFailed, cancelled }
    enum Outcome: Sendable { case value(Value), failure(Failure) }
    enum Completion: Sendable {
        /// An injected assertion about the loader's lifetime, NOT real-process
        /// evidence. A production adapter must independently qualify this fact.
        case closed(Outcome)
        /// Keep the logical request slot occupied. No retry or replacement is
        /// admitted, even if the async loader itself has already returned.
        case unresolved
    }
    enum Phase: Equatable { case idle, loading, waitingCleanup }
    typealias Loader = @Sendable (Request) async -> Completion

    struct Counts: Equatable {
        var refreshDemands = 0
        var coalescedDemands = 0
        var scheduledRequests = 0
        var loaderCalls = 0
        var returnedLoads = 0
        var cancellationRequests = 0
        var cacheHits = 0
        // Counts assignments of accepted Value, not every Combine emission.
        var valuePublications = 0
        var staleCompletions = 0
    }

    @Published private(set) var context: Context?
    @Published private(set) var value: Value?
    @Published private(set) var failure: Failure?
    @Published private(set) var phase = Phase.idle
    @Published private(set) var isVisible = false

    private(set) var counts = Counts()
    private(set) var inFlightRequest: Request?
    private(set) var currentTask: Task<Void, Never>?
    private(set) var hasPendingRefresh = false
    private let loader: Loader
    private var generation = UUID()
    private var dirty = true

    init(loader: @escaping Loader) { self.loader = loader }

    func configure(_ next: Context?) {
        guard context != next else { return }
        retirePublication()
        context = next
        // A different exact context must never display another context's cache
        // or error, even when a project name later changes back (ABA).
        if value != nil { value = nil }
        if failure != nil { failure = nil }
        dirty = true
        pump()
    }

    func deactivate() {
        if isVisible { isVisible = false }
        retirePublication()
        context = nil
        if value != nil { value = nil }
        if failure != nil { failure = nil }
        dirty = true
    }

    func setVisible(_ visible: Bool) {
        guard isVisible != visible else { return }
        isVisible = visible
        if visible { pump() }
        else { retirePublication() }
    }

    /// Root forwards relevant existing-stream changes. This creates no stream,
    /// observer, timer, per-row task, filesystem read or preferences operation.
    func invalidate() {
        counts.refreshDemands += 1
        dirty = true
        pump()
    }

    /// Explicit Refresh and stream invalidation share the same bounded path.
    func refresh() { invalidate() }

    private func retirePublication() {
        generation = UUID()
        hasPendingRefresh = false
        if inFlightRequest != nil {
            dirty = true
            counts.cancellationRequests += 1
            currentTask?.cancel()
            phase = .waitingCleanup
        } else { phase = .idle }
    }

    private func pump() {
        guard isVisible, let context else { return }
        if inFlightRequest != nil {
            if dirty {
                counts.coalescedDemands += 1
                hasPendingRefresh = true // one bit, latest context only
            }
            return
        }
        guard dirty else {
            if value != nil { counts.cacheHits += 1 }
            return
        }
        dirty = false
        hasPendingRefresh = false
        let request = Request(id: UUID(), context: context, generation: generation)
        inFlightRequest = request
        counts.scheduledRequests += 1
        phase = .loading
        let loader = self.loader
        currentTask = Task { [weak self] in
            guard self != nil else { return }
            if Task.isCancelled {
                self?.complete(.closed(.failure(.cancelled)), request: request, invoked: false)
                return
            }
            self?.counts.loaderCalls += 1
            let completion = await loader(request)
            self?.complete(completion, request: request, invoked: true)
        }
    }

    private func complete(_ completion: Completion, request: Request, invoked: Bool) {
        guard inFlightRequest?.id == request.id else { return }
        if invoked { counts.returnedLoads += 1 }
        guard case .closed(let outcome) = completion else {
            phase = .waitingCleanup
            return // completed Task is deliberately retained as a held slot
        }
        inFlightRequest = nil
        currentTask = nil
        phase = .idle
        if isVisible, generation == request.generation, context == request.context {
            switch outcome {
            case .value(let next):
                if value != next {
                    counts.valuePublications += 1
                    value = next
                } else { counts.cacheHits += 1 }
                if failure != nil { failure = nil }
            case .failure(let next):
                dirty = true // no automatic retry; a future explicit demand may retry
                if failure != next { failure = next }
            }
        } else { counts.staleCompletions += 1 }
        let pending = hasPendingRefresh
        hasPendingRefresh = false
        if pending, isVisible, context != nil {
            dirty = true
            pump()
        }
    }

    // Request cancellation only. Neither deinit nor Task cancellation proves
    // physical process closure or solves escaped work outside this owner.
    deinit { currentTask?.cancel() }
}
