import AVFoundation
import Combine
import Foundation

/// Owned values cross the producer boundary; AVSpeech objects never do.
struct SpeechVoiceValue: Sendable, Equatable {
    let identifier: String
    let name: String
    let language: String
}

enum SpeechVoiceCatalogState: Sendable, Equatable {
    case notLoaded
    case loading(previous: [SpeechVoiceValue]?)
    case loaded([SpeechVoiceValue])

    /// Nil means unverified. An empty array means a completed, empty list.
    var lastLoadedValues: [SpeechVoiceValue]? {
        switch self {
        case .notLoaded: return nil
        case .loading(let previous): return previous
        case .loaded(let values): return values
        }
    }

    var isLoading: Bool {
        if case .loading = self { return true }
        return false
    }
}

/// App-lifetime physical ownership, separate from any Settings presentation.
/// A blocked platform call remains leased: detaching is not cancellation.
@MainActor
final class SpeechVoiceCatalog: ObservableObject {
    typealias Provider = @Sendable () -> [SpeechVoiceValue]

    static let shared = SpeechVoiceCatalog()

    /// Resolve snapshot admission for each presentation, even if the live owner
    /// was already initialized. Do not evaluate the live factory in this branch.
    /// The default snapshot is unverified; it is not an OS empty-list result.
    static func defaultForPresentation(
        snapshotting: Bool = isSnapshotting,
        liveCatalog: @MainActor () -> SpeechVoiceCatalog = { .shared }
    ) -> SpeechVoiceCatalog {
        guard !snapshotting else { return readOnlySnapshot(state: .notLoaded) }
        return liveCatalog()
    }

    @Published private(set) var state: SpeechVoiceCatalogState
    let isReadOnly: Bool
    var isReadPending: Bool { physicalLease != nil }

    private let provider: Provider
    private let worker = DispatchQueue(label: "commandem.speech-voice-catalog", qos: .utility)
    private var cachedValues: [SpeechVoiceValue]?
    private var physicalLease: UUID?
    private var isPublishing = false
    private var pendingPublications: [SpeechVoiceCatalogState] = []
    private var subscriptions: [ObjectIdentifier: Subscription] = [:]

    private final class Subscription {
        weak var session: SpeechVoiceCatalogSession?
        let ticket: UUID

        init(session: SpeechVoiceCatalogSession, ticket: UUID) {
            self.session = session
            self.ticket = ticket
        }
    }

    init(provider: @escaping Provider = { SpeechVoiceCatalog.enumerateVoices() }) {
        self.provider = provider
        state = .notLoaded
        isReadOnly = false
    }

    private init(state: SpeechVoiceCatalogState, provider: @escaping Provider) {
        self.provider = provider
        self.state = state
        cachedValues = state.lastLoadedValues
        isReadOnly = true
    }

    /// A rendered fixture, not an OS result or a real pending physical read.
    /// The optional spy makes the zero-producer boundary executable in tests.
    static func readOnlySnapshot(
        state: SpeechVoiceCatalogState,
        provider: @escaping Provider = { [] }
    ) -> SpeechVoiceCatalog {
        SpeechVoiceCatalog(state: state, provider: provider)
    }

    func makeSession() -> SpeechVoiceCatalogSession {
        SpeechVoiceCatalogSession(catalog: self)
    }

    fileprivate func attach(_ session: SpeechVoiceCatalogSession, ticket: UUID) {
        // A presentation may deallocate without an onDisappear callback. Keep
        // weak registrations bounded even when the physical read never returns.
        compactSubscriptions()
        subscriptions[ObjectIdentifier(session)] = Subscription(session: session, ticket: ticket)
        session.receive(state, ticket: ticket)
        if case .notLoaded = state { beginRead() }
    }

    fileprivate func detach(_ session: SpeechVoiceCatalogSession, ticket: UUID) {
        let key = ObjectIdentifier(session)
        guard subscriptions[key]?.ticket == ticket else { return }
        subscriptions.removeValue(forKey: key)
    }

    fileprivate func refresh(_ session: SpeechVoiceCatalogSession, ticket: UUID) -> Bool {
        guard subscriptions[ObjectIdentifier(session)]?.ticket == ticket,
              session.isLive, !isReadOnly, physicalLease == nil else { return false }
        return beginRead()
    }

    @discardableResult
    private func beginRead() -> Bool {
        guard !isReadOnly, physicalLease == nil else { return false }
        let lease = UUID()
        physicalLease = lease
        publish(.loading(previous: cachedValues))
        let provider = self.provider
        // This explicit dispatch is the observed render-boundary change. A Task
        // alone would not establish where synchronous enumeration executes.
        worker.async { [self, provider] in
            let values = provider().sorted { lhs, rhs in
                if lhs.language != rhs.language {
                    return lhs.language.localizedStandardCompare(rhs.language) == .orderedAscending
                }
                return lhs.name.localizedStandardCompare(rhs.name) == .orderedAscending
            }
            Task { @MainActor [self] in self.finish(values, lease: lease) }
        }
        return true
    }

    private func finish(_ values: [SpeechVoiceValue], lease: UUID) {
        // A stale return must never release another worker's physical ownership.
        guard !isReadOnly, physicalLease == lease else { return }
        physicalLease = nil
        cachedValues = values
        publish(.loaded(values))
    }

    private func publish(_ next: SpeechVoiceCatalogState) {
        // @Published notifies synchronously before assignment. A subscriber may
        // start the next read from loaded(A); serialize its loading(B) event
        // after A's complete owner/session broadcast so A cannot overwrite B.
        pendingPublications.append(next)
        guard !isPublishing else { return }
        isPublishing = true
        defer { isPublishing = false }
        while !pendingPublications.isEmpty {
            let value = pendingPublications.removeFirst()
            state = value
            let current = subscriptions
            for (key, subscription) in current {
                guard let session = subscription.session else {
                    if subscriptions[key]?.ticket == subscription.ticket {
                        subscriptions.removeValue(forKey: key)
                    }
                    continue
                }
                session.receive(value, ticket: subscription.ticket)
            }
        }
    }

    private func compactSubscriptions() {
        subscriptions = subscriptions.filter { $0.value.session != nil }
    }

    nonisolated private static func enumerateVoices() -> [SpeechVoiceValue] {
        // This is synchronous and nonthrowing; no deadline or cancellation is
        // invented. Projection occurs here while the AVSpeech objects are local.
        AVSpeechSynthesisVoice.speechVoices().map {
            SpeechVoiceValue(identifier: $0.identifier, name: $0.name, language: $0.language)
        }
    }
}

/// A presentation subscription may retire while its owner's producer is held.
@MainActor
final class SpeechVoiceCatalogSession: ObservableObject {
    @Published private(set) var state: SpeechVoiceCatalogState
    @Published private(set) var isLive = false
    var canRefresh: Bool { isLive && !catalog.isReadOnly && !catalog.isReadPending }

    private let catalog: SpeechVoiceCatalog
    private var ticket: UUID?
    private var stopGeneration = 0

    fileprivate init(catalog: SpeechVoiceCatalog) {
        self.catalog = catalog
        state = catalog.state
    }

    func start() {
        // A disappear/reappear within one turn: the pending deferred stop
        // belongs to the view instance that is coming back. Cancel it first.
        stopGeneration += 1
        guard !isLive else { return }
        let next = UUID()
        ticket = next
        isLive = true
        catalog.attach(self, ticket: next)
    }

    func stop() {
        guard let retired = ticket else { return }
        ticket = nil
        isLive = false
        catalog.detach(self, ticket: retired)
    }

    /// `stop()` for `.onDisappear`: `isLive` is @Published, so writing it
    /// inside a layout pass can raise AppKit's "layout requested while layout
    /// in progress". Runs on the next main-queue turn, and only if this is
    /// still the same subscription: `start()` (even a no-op one on a live session)
    /// bumps `stopGeneration` and so cancels a pending deferral.
    func stopDeferred() {
        guard let retired = ticket else { return }
        stopGeneration += 1
        let generation = stopGeneration
        Task { @MainActor [weak self] in
            guard let self, self.stopGeneration == generation, self.ticket == retired else { return }
            self.stop()
        }
    }

    @discardableResult
    func refresh() -> Bool {
        guard isLive, let ticket else { return false }
        return catalog.refresh(self, ticket: ticket)
    }

    fileprivate func receive(_ next: SpeechVoiceCatalogState, ticket expected: UUID) {
        guard isLive, ticket == expected else { return }
        state = next
    }
}
