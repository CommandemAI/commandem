import Combine
import Foundation

/// Visible ownership is token-scoped: one Roadmap placement disappearing must
/// not hide another placement. This service publishes nothing to parent panes.
@MainActor
final class ProjectNewsSessions {
    static let shared = ProjectNewsSessions()
    static let maximumSessions = 2 // includes physically retiring readers
    static let maximumVisibleSubscriptions = 16
    /// The most rows the production reader ever asks the backend for.
    /// Raised from the original 5 (coordinator review, 2026-10-22): a
    /// half-pane news region can now be tall enough to actually need more
    /// than 5 rows (`ProjectNewsCard.maxRows`), and asking for only 5 would
    /// leave it showing the same 5 rows with empty space below them no
    /// matter how much room `ProjectNewsAllocation.height` gives it. ONLY
    /// `.shared`'s default factory below uses this -- every test fixture
    /// constructs its OWN `ProjectNewsSessions(makeReader:)` with an
    /// explicit reader, so this is scoped to the real app, not the test
    /// suite's many hardcoded `limit == 5` assertions.
    static let newsRowLimit = 20

    typealias ReaderFactory = (_ executable: String, _ project: String) -> ProjectNewsReader

    enum Unavailable: Equatable { case missingExecutable, invalidRequest, busy }
    enum Acquisition {
        case subscribed(Subscription)
        case unavailable(Unavailable)
    }

    struct Subscription: Identifiable {
        let id: UUID
        let reader: ProjectNewsReader
        fileprivate let ownerID: UUID
        fileprivate let entryID: UUID
        fileprivate let key: Key
    }

    /// Swift String Hashable treats canonical Unicode spellings as equal;
    /// registry project names and already-resolved executable paths do not.
    fileprivate struct Key: Hashable {
        let project: Data
        let executable: Data
    }

    private final class Entry {
        let id = UUID()
        let reader: ProjectNewsReader
        var tokens = Set<UUID>()
        var phaseObservation: AnyCancellable?
        init(reader: ProjectNewsReader) { self.reader = reader }
    }

    private let ownerID = UUID()
    private let makeReader: ReaderFactory
    private var entries: [Key: Entry] = [:]

    // Derived diagnostics are intentionally not observable or stored in defaults.
    var storedSessionCount: Int { entries.count }
    var retiringSessionCount: Int { entries.values.filter { $0.tokens.isEmpty }.count }
    var visibleSubscriptionCount: Int { entries.values.reduce(0) { $0 + $1.tokens.count } }

    init(makeReader: ReaderFactory? = nil) {
        self.makeReader = makeReader ?? { executable, _ in
            ProjectNewsReader(executable: executable, limit: Self.newsRowLimit)
        }
    }

    /// Busy is an immediate, mount-local refusal. No waiter, timer, queue or
    /// hidden reader is retained; the visible consumer may explicitly retry.
    func acquire(project: String, executable: String?) -> Acquisition {
        guard let executable else { return .unavailable(.missingExecutable) }
        guard !project.isEmpty, !project.contains("\0"),
              executable.hasPrefix("/"), !executable.contains("\0") else {
            return .unavailable(.invalidRequest)
        }
        guard visibleSubscriptionCount < Self.maximumVisibleSubscriptions else { return .unavailable(.busy) }
        let key = Key(project: Data(project.utf8), executable: Data(executable.utf8))
        let entry: Entry
        if let existing = entries[key] {
            entry = existing
        } else {
            guard entries.count < Self.maximumSessions else { return .unavailable(.busy) }
            entry = Entry(reader: makeReader(executable, project))
            entries[key] = entry
        }
        let token = UUID()
        let wasEmpty = entry.tokens.isEmpty
        entry.tokens.insert(token)
        if entry.phaseObservation == nil {
            let entryID = entry.id
            entry.phaseObservation = entry.reader.$phase.sink { [weak self] emittedPhase in
                self?.evictIfClosed(key: key, entryID: entryID, emittedPhase: emittedPhase)
            }
            entry.reader.activate(project)
        }
        // Reopening a retiring entry uses the same reader. Its existing task
        // and one-bit pending intent continue to own physical cleanup.
        if wasEmpty { entry.reader.setVisible(true) }
        return .subscribed(Subscription(id: token, reader: entry.reader,
            ownerID: ownerID, entryID: entry.id, key: key))
    }

    /// Copies and duplicate releases are harmless; a token belongs to exactly
    /// one coordinator and one entry incarnation.
    func release(_ subscription: Subscription) {
        guard subscription.ownerID == ownerID,
              let entry = entries[subscription.key], entry.id == subscription.entryID,
              entry.tokens.remove(subscription.id) != nil else { return }
        guard entry.tokens.isEmpty else { return }
        // Mutate ownership first: setVisible may synchronously emit idle and
        // evict this entry through its phase observer.
        entry.reader.setVisible(false)
        evictIfClosed(key: subscription.key, entryID: entry.id, emittedPhase: entry.reader.phase)
    }

    private func evictIfClosed(key: Key, entryID: UUID, emittedPhase: ProjectNewsReader.Phase) {
        guard emittedPhase == .idle, let entry = entries[key], entry.id == entryID,
              entry.tokens.isEmpty, entry.reader.currentTask == nil else { return }
        // @Published emits in willSet. Consume the phase argument; Reader
        // clears currentTask before emitting idle after actual cleanup.
        entries.removeValue(forKey: key)
        entry.phaseObservation?.cancel()
        entry.phaseObservation = nil
    }
}

/// Plain-language per-reason copy for the region's top-level fallback state
/// (no session acquired yet -- distinct from `ProjectNewsReader.Unavailable`,
/// the richer per-refresh-failure enum the loaded card's `status` text
/// already names in full). No raw case name/code ever reaches the user; no
/// em dash (project style).
extension ProjectNewsSessions.Unavailable {
    var copy: String {
        switch self {
        case .missingExecutable: return "Commandem isn't available yet."
        case .invalidRequest: return "This project can't be read right now."
        case .busy: return "News reader is busy. Try again in a moment."
        }
    }
}
