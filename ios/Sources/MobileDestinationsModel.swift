import CollaborationSyncContract
import Combine
import Foundation

/// Ephemeral scope proof, never a credential store or display model. Data keeps
/// canonically equivalent Swift Strings distinct when their wire bytes differ.
struct MobileDestinationsContext: Equatable, Hashable, Sendable, CustomDebugStringConvertible {
    private let profileID: Data?
    private let baseURL: Data
    let configured: Bool
    let demo: Bool
    private let credentialFingerprint: Data

    init(profileID: String?, baseURL: String, configured: Bool, demo: Bool, credentialFingerprint: Data) {
        self.profileID = profileID.map { Data($0.utf8) }
        self.baseURL = Data(baseURL.utf8)
        self.configured = configured
        self.demo = demo
        self.credentialFingerprint = credentialFingerprint
    }

    var debugDescription: String { "MobileDestinationsContext(redacted)" }
}

@MainActor
protocol MobileDestinationsServing: AnyObject {
    var destinationsContext: MobileDestinationsContext { get }
    func savedDestinations() async throws -> CollaborationSyncEnvelope
}

struct MobileDestinationRow: Identifiable {
    // Snapshot position is only a rendering key; it is not a persisted identity.
    let id: Int
    let bindingID: String?
    let identityAvailable: Bool
    let explanation: String?
    let provider: String?
    let account: String?
    let profile: String?
    let container: String?
    let direction: String?
    let authority: String?
    let credentialConfigured: Bool?
    let capabilityRevision: String?
    let updatedAt: String?
    let adapter: CollaborationAdapterRecord?
    let health: CollaborationSyncHealth?
    let healthExplanation: String?
}

@MainActor
final class MobileDestinationsModel: ObservableObject {
    enum State: Equatable { case idle, loading, ready, empty, unavailable, failed, stale }
    static let displayLimit = 80

    @Published private(set) var state: State = .idle
    @Published private(set) var loading = false
    @Published private(set) var rows: [MobileDestinationRow] = []
    @Published private(set) var matchingCount = 0
    @Published private(set) var unassociatedCount = 0
    @Published private(set) var lastRefresh: Date?
    @Published private(set) var errorMessage: String?
    @Published private(set) var demo = false
    var bounded: Bool { matchingCount > Self.displayLimit }

    private struct Scope: Equatable {
        let context: MobileDestinationsContext
        let project: Data
    }
    private var scope: Scope?
    private var generation: UInt64 = 0

    func reset() {
        generation &+= 1
        scope = nil
        clear()
        state = .idle
    }

    func refresh(_ service: any MobileDestinationsServing, projectName: String) async {
        generation &+= 1
        let requestGeneration = generation
        let captured = Scope(context: service.destinationsContext, project: Data(projectName.utf8))
        if scope != captured { clear() }
        scope = captured
        demo = captured.context.demo
        guard captured.context.configured || captured.context.demo else {
            state = .unavailable
            errorMessage = "Connect to a Mac to inspect saved destinations."
            return
        }
        let previousState = state
        loading = true
        if lastRefresh == nil { state = .loading }
        errorMessage = nil
        do {
            let envelope = try await service.savedDestinations()
            guard accept(requestGeneration, captured, service) else { return }
            guard !Task.isCancelled else { finishCancellation(previousState); return }
            guard let snapshot = envelope.collaborationSync,
                  snapshot.availability.first(where: { $0.action == .bindings })?.available == true else {
                clear()
                state = .unavailable
                errorMessage = "Saved destination metadata is unavailable on this Mac."
                return
            }
            project(snapshot, selectedProject: captured.project)
            lastRefresh = Date()
            loading = false
            if matchingCount > 0 { state = .ready }
            else if unassociatedCount > 0 {
                state = .unavailable
                errorMessage = "Some saved records have no project identity; an empty result cannot be verified."
            } else { state = .empty }
        } catch {
            guard accept(requestGeneration, captured, service) else { return }
            guard !Task.isCancelled, !(error is CancellationError) else { finishCancellation(previousState); return }
            loading = false
            errorMessage = Self.message(for: error)
            if lastRefresh != nil { state = .stale }
            else if case APIError.status(404) = error { state = .unavailable }
            else { state = .failed }
        }
    }

    private func accept(_ requestGeneration: UInt64, _ captured: Scope, _ service: any MobileDestinationsServing) -> Bool {
        // A reset/superseding read owns all published state, including loading.
        guard requestGeneration == generation, scope == captured else { return false }
        guard service.destinationsContext == captured.context else {
            scope = nil
            clear()
            state = .unavailable
            errorMessage = "The connection changed. Refresh to inspect its saved destinations."
            return false
        }
        return true
    }

    private func finishCancellation(_ previousState: State) {
        loading = false
        state = lastRefresh == nil ? .idle : previousState
    }

    private func clear() {
        rows = []
        matchingCount = 0
        unassociatedCount = 0
        lastRefresh = nil
        errorMessage = nil
        loading = false
        demo = false
    }

    private func project(_ snapshot: CollaborationSyncSnapshot, selectedProject: Data) {
        // Duplicate evidence is global and precedes both filtering and bounds.
        let identities = Dictionary(grouping: snapshot.bindings.compactMap { nonempty($0.binding?.id) }, by: { Data($0.utf8) })
        let health = Dictionary(grouping: snapshot.health, by: { Data($0.bindingID.utf8) })
        unassociatedCount = snapshot.bindings.filter { nonempty($0.binding?.localProjectID) == nil }.count
        let matches = snapshot.bindings.enumerated().filter {
            guard let project = nonempty($0.element.binding?.localProjectID) else { return false }
            return Data(project.utf8) == selectedProject
        }
        matchingCount = matches.count
        rows = matches.prefix(Self.displayLimit).map { index, record in
            let binding = record.binding
            let bindingID = nonempty(binding?.id)
            let duplicates = bindingID.map { identities[Data($0.utf8)]?.count ?? 0 } ?? 0
            let complete = bindingID != nil && nonempty(binding?.connection?.provider) != nil
                && nonempty(binding?.connection?.account) != nil && nonempty(binding?.connection?.profile) != nil
                && nonempty(binding?.remoteContainer) != nil && nonempty(binding?.direction) != nil
                && nonempty(binding?.authority) != nil
            let usable = complete && duplicates == 1
            let candidates = usable ? health[bindingID.map { Data($0.utf8) } ?? Data()] ?? [] : []
            let status = candidates.count == 1 && validHealth(candidates[0]) ? candidates[0] : nil
            let provider = usable ? binding?.connection?.provider : nil
            let adapter = provider.flatMap { value in
                snapshot.productAdapters.first { Data($0.id.utf8) == Data(value.utf8) }
            }
            return MobileDestinationRow(id: index, bindingID: bindingID, identityAvailable: usable,
                explanation: usable ? nil : (duplicates > 1 ? "Ambiguous saved binding identity; joined metadata is unavailable." : "Saved binding identity is incomplete; joined metadata is unavailable."),
                provider: provider, account: usable ? binding?.connection?.account : nil,
                profile: usable ? binding?.connection?.profile : nil, container: usable ? binding?.remoteContainer : nil,
                direction: usable ? binding?.direction : nil, authority: usable ? binding?.authority : nil,
                credentialConfigured: usable ? record.credentialConfigured : nil,
                capabilityRevision: usable ? record.capabilityRevision : nil, updatedAt: usable ? record.updatedAt : nil,
                adapter: adapter, health: status,
                healthExplanation: status != nil ? nil : (candidates.count > 1 ? "Ambiguous health records; status is unavailable." : "Current health evidence is unavailable."))
        }
    }

    private func nonempty(_ value: String?) -> String? {
        guard let value, !value.isEmpty else { return nil }
        return value
    }

    private func validHealth(_ health: CollaborationSyncHealth) -> Bool {
        !health.state.isEmpty && !health.updatedAt.isEmpty && health.queued >= 0 && health.retrying >= 0
            && health.failed >= 0 && health.pendingInbox >= 0 && health.pendingConflicts >= 0
    }

    private static func message(for error: Error) -> String {
        switch error {
        case APIError.status(401): return "The Mac rejected this connection's token. Reconnect before refreshing."
        case APIError.status(404): return "This Mac does not expose the saved destination catalog."
        case APIError.status(500): return "The Mac could not validate its saved destination catalog."
        case is DecodingError, is CollaborationSyncContractError: return "The Mac returned incompatible saved destination metadata."
        default: return "Saved destinations could not be refreshed. Check the connection and try again."
        }
    }
}
