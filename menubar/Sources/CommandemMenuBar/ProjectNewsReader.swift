import Combine
import Foundation
import ProjectNewsContract

/// Publication identity belongs to a frozen snapshot, not a legacy event ID.
/// Neither identity nor snapshot equality is an authorization or checkpoint.
struct ProjectNewsRow: Equatable, Identifiable {
    struct ID: Hashable { let snapshot: String; let index: Int }
    let id: ID
    let event: ProjectNewsEvent
}

struct ProjectNewsSnapshot: Equatable {
    let response: ProjectNewsResponse
    let rows: [ProjectNewsRow]

    init(response: ProjectNewsResponse) {
        self.response = response
        rows = (response.events ?? []).enumerated().map {
            ProjectNewsRow(id: .init(snapshot: response.snapshotId, index: $0.offset), event: $0.element)
        }
    }
}

/// Presentation-independent reader. This unit deliberately mounts no Roadmap
/// views: preserving its frozen rows is not yet proof of an on-screen anchor.
@MainActor
final class ProjectNewsReader: ObservableObject {
    typealias Runner = @Sendable (_ executable: String, _ project: String, _ limit: Int) async -> ProjectNewsTransport.Result
    typealias Sleeper = @Sendable (_ nanoseconds: UInt64) async throws -> Void

    enum Phase: Equatable { case idle, loading, waitingCleanup }
    enum Unavailable: String, Equatable {
        case busy, unavailable, cancelled, deadline, incompatibleResponse
    }

    @Published private(set) var project: String?
    @Published private(set) var displayed: ProjectNewsSnapshot?
    @Published private(set) var staged: ProjectNewsSnapshot?
    @Published private(set) var unavailable: Unavailable?
    @Published private(set) var checkedAt: Date?
    @Published private(set) var phase = Phase.idle
    @Published private(set) var visible = false

    private(set) var currentTask: Task<Void, Never>?
    private let executable: String?
    private let limit: Int
    private let runner: Runner
    private let sleep: Sleeper
    private let now: () -> Date
    private var generation = UUID()
    private var readTicket: UUID?
    private var pending = false
    private var poll: Task<Void, Never>?
    private var refreshNanoseconds: UInt64 = 15_000_000_000

    init(executable: String?, limit: Int = 5,
         runner: Runner? = nil,
         sleep: @escaping Sleeper = { try await Task.sleep(nanoseconds: $0) },
         now: @escaping () -> Date = Date.init) {
        self.executable = executable; self.limit = limit
        self.runner = runner ?? { executable, project, limit in
            await ProjectNewsTransport.read(executable: executable, project: project, limit: limit)
        }
        self.sleep = sleep; self.now = now
    }

    /// Project changes retire publication immediately; physical cleanup still
    /// owns currentTask/readTicket until the receiving operation closes.
    func activate(_ project: String) {
        guard !Self.sameProject(self.project, project) else { return }
        retirePublication()
        self.project = project
        displayed = nil; staged = nil; unavailable = nil; checkedAt = nil
        refreshNanoseconds = 15_000_000_000
        if visible { refresh() }
    }

    func deactivate() {
        visible = false
        retirePublication()
        project = nil; displayed = nil; staged = nil; unavailable = nil; checkedAt = nil
    }

    func setVisible(_ visible: Bool) {
        guard self.visible != visible else { return }
        self.visible = visible
        if visible { refresh() }
        else { retirePublication() }
    }

    @discardableResult
    func refresh() -> Task<Void, Never>? {
        guard visible, let project else { return nil }
        poll?.cancel(); poll = nil
        if let currentTask {
            pending = true // one bit, never one new task per request
            return currentTask
        }
        guard let executable, !project.isEmpty, !project.contains("\0"), (1...50).contains(limit) else {
            unavailable = .unavailable
            return nil
        }
        pending = false
        phase = .loading
        let ticket = UUID(), generation = self.generation, runner = self.runner, limit = self.limit
        readTicket = ticket
        let work = Task { [weak self] in
            let result = await runner(executable, project, limit)
            self?.complete(result, project: project, generation: generation, ticket: ticket)
        }
        currentTask = work
        return work
    }

    func applyStaged() {
        guard let staged else { return }
        displayed = staged
        self.staged = nil
    }

    private func retirePublication() {
        generation = UUID()
        pending = false
        poll?.cancel(); poll = nil
        currentTask?.cancel()
        phase = currentTask == nil ? .idle : .waitingCleanup
    }

    private func complete(_ result: ProjectNewsTransport.Result, project: String,
                          generation: UUID, ticket: UUID) {
        guard readTicket == ticket else { return }
        // A runner result claiming unresolved resources cannot retire a lease.
        // Production transport never returns one. Keep this reader blocked
        // rather than treating a broken injected/changed runner as cleanup.
        guard result.closed else { phase = .waitingCleanup; return }
        readTicket = nil; currentTask = nil; phase = .idle
        if self.generation == generation && Self.sameProject(self.project, project) && visible {
            checkedAt = now()
            receive(result, project: project)
        }
        if pending && visible {
            pending = false
            refresh()
        } else {
            schedulePoll()
        }
    }

    private func receive(_ result: ProjectNewsTransport.Result, project: String) {
        guard result.failure == nil else {
            switch result.failure {
            case .busy: unavailable = .busy
            case .cancelled: unavailable = .cancelled
            case .deadline: unavailable = .deadline
            default: unavailable = .unavailable
            }
            return
        }
        guard result.exitCode == 0 else {
            if let value = try? JSONDecoder().decode(ProjectNewsUnavailable.self, from: result.output),
               Self.sameProject(value.project, project) || value.project.isEmpty {
                unavailable = value.reasonCode == "busy" ? .busy : .unavailable
            } else { unavailable = .incompatibleResponse }
            return
        }
        guard let value = try? JSONDecoder().decode(ProjectNewsResponse.self, from: result.output),
              Self.sameProject(value.project, project), value.coverage == "recent_retained_snapshot",
              value.older == "not_supported", !value.snapshotId.isEmpty,
              value.limit == Int64(limit), value.gitCommitLimit == 10,
              let events = value.events, value.count == Int64(events.count),
              events.count <= limit, events.allSatisfy({ Self.sameProject($0.project, project) }),
              value.refreshMs > 0 else {
            unavailable = .incompatibleResponse
            return
        }
        // Clamp before multiplication, preserving Int64 decoder guarantees.
        refreshNanoseconds = UInt64(min(60_000, max(15_000, value.refreshMs))) * 1_000_000
        unavailable = nil
        let snapshot = ProjectNewsSnapshot(response: value)
        if displayed == nil { displayed = snapshot }
        else if displayed?.response.snapshotId == value.snapshotId {
            // The freshest observation says the displayed tree is current.
            // Do not churn rows or retain an older staged alternative.
            staged = nil
        } else { staged = snapshot }
    }

    /// Registry names are exact UTF8 identities. Swift String equality folds
    /// canonical Unicode spellings that the Go registry keeps distinct.
    private static func sameProject(_ lhs: String?, _ rhs: String) -> Bool {
        guard let lhs else { return false }
        return lhs.utf8.elementsEqual(rhs.utf8)
    }

    private func schedulePoll() {
        guard visible, project != nil, currentTask == nil, poll == nil else { return }
        let generation = self.generation, sleep = self.sleep, duration = refreshNanoseconds
        poll = Task { [weak self] in
            do { try await sleep(duration) } catch { return }
            guard !Task.isCancelled, let self, self.visible, self.generation == generation else { return }
            self.poll = nil
            self.refresh()
        }
    }

    deinit { poll?.cancel(); currentTask?.cancel() }
}
