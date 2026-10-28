import Combine
import Foundation

struct SettingsFileDraft: Equatable {
    let text: String
    let generation: UInt64
}

enum SettingsFileObservation: Equatable, Sendable {
    case absent
    case regular(bytes: Data, version: Data)
    var bytes: Data? {
        if case let .regular(bytes, _) = self { return bytes }
        return nil
    }
}

enum SettingsFileDraftFailure: Error, LocalizedError {
    case invalidTOML, invalidValues, tooLarge, validationUnavailable, superseded
    case busy, readFailed, conflict, publicationUncertain, applyFailed
    var errorDescription: String? {
        switch self {
        case .invalidTOML: return "Draft has invalid TOML or field types."
        case .invalidValues: return "Draft has invalid preference values."
        case .tooLarge: return "Draft exceeds the 16 MiB validation limit."
        case .validationUnavailable: return "Could not validate. Your draft is kept; Retry."
        case .superseded: return "A newer draft is waiting."
        case .busy: return "Settings are busy. Your draft is kept; Retry."
        case .readFailed: return "Could not read saved settings. Your draft is kept; Retry."
        case .conflict: return "Saved settings changed. Your draft is kept; Reload saved or Retry."
        case .publicationUncertain: return "Could not confirm the save. Your draft is kept; Retry."
        case .applyFailed: return "Saved, but could not apply. Your draft is kept; Retry."
        }
    }
}

enum SettingsFileDraftValidation {
    case valid
    case rejected(SettingsFileDraftFailure)
}

@MainActor
struct SettingsFileAutosaveDependencies {
    let validate: @MainActor (String) async -> SettingsFileDraftValidation
    let read: @MainActor () async throws -> SettingsFileObservation
    let publish: @MainActor (SettingsFileObservation, Data) async throws -> SettingsFileObservation
    let refetchRuntime: @MainActor () async throws -> Data
    let applyRuntimeJSON: @MainActor (Data) throws -> SavedSettingsAdoption
}

@MainActor
private final class SettingsFileAutosaveContext {
    var latestGeneration: UInt64 = 0
    private(set) var accepted: SettingsFileObservation
    private(set) var appliedGeneration: UInt64?
    private(set) var adoption: SavedSettingsAdoption?
    private var publicationUncertain = false
    let dependencies: SettingsFileAutosaveDependencies

    init(initial: SettingsFileObservation, dependencies: SettingsFileAutosaveDependencies) {
        accepted = initial
        self.dependencies = dependencies
    }
    private func requireCurrent(_ draft: SettingsFileDraft) throws {
        guard draft.generation == latestGeneration else { throw SettingsFileDraftFailure.superseded }
    }
    private func publicationFailure(_ error: Error) -> SettingsFileDraftFailure {
        guard let store = error as? SettingsFileStoreFailure else { return .publicationUncertain }
        switch store {
        case .busy: return .busy
        case .conflict: return .conflict
        case .readFailed: return .readFailed
        case .publicationUncertain: return .publicationUncertain
        }
    }
    func adoptObserved(_ observation: SettingsFileObservation, generation: UInt64) {
        accepted = observation
        latestGeneration = generation
        publicationUncertain = false
        appliedGeneration = nil
        adoption = nil
    }
    func write(_ draft: SettingsFileDraft) async throws {
        try requireCurrent(draft)
        let validation = await dependencies.validate(draft.text)
        try requireCurrent(draft)
        if case let .rejected(reason) = validation { throw reason }
        let bytes = Data(draft.text.utf8)
        let observed: SettingsFileObservation
        do { observed = try await dependencies.read() }
        catch { throw SettingsFileDraftFailure.readFailed }
        try requireCurrent(draft)
        if observed != accepted {
            guard publicationUncertain, observed.bytes == bytes else { throw SettingsFileDraftFailure.conflict }
            accepted = observed
            publicationUncertain = false
        }
        if observed.bytes != bytes {
            let published: SettingsFileObservation
            do { published = try await dependencies.publish(observed, bytes) }
            catch {
                let failure = publicationFailure(error)
                if case .publicationUncertain = failure { publicationUncertain = true }
                throw failure
            }
            guard published.bytes == bytes else {
                publicationUncertain = true
                throw SettingsFileDraftFailure.publicationUncertain
            }
            // Publication may finish after typing advances. Keep its actual
            // store version before allowing the latest serial intent to run.
            accepted = published
            publicationUncertain = false
        }
        try requireCurrent(draft)
        let runtime: Data
        do { runtime = try await dependencies.refetchRuntime() }
        catch { throw SettingsFileDraftFailure.applyFailed }
        try requireCurrent(draft)
        let confirmed: SettingsFileObservation
        do { confirmed = try await dependencies.read() }
        catch { throw SettingsFileDraftFailure.applyFailed }
        try requireCurrent(draft)
        guard confirmed == accepted else { throw SettingsFileDraftFailure.conflict }
        do { adoption = try dependencies.applyRuntimeJSON(runtime) }
        catch { throw SettingsFileDraftFailure.applyFailed }
        appliedGeneration = draft.generation
    }
}

// The session owner keeps this object beyond sheet/window disappearance. No
// local draft is written to UserDefaults, a sidecar, logs, or a provider turn.
@MainActor
final class SettingsFileAutosaveAdapter: ObservableObject {
    let controller: SettingsAutosaveController<SettingsFileDraft>
    private let context: SettingsFileAutosaveContext
    private var controllerObservation: AnyCancellable?
    private let acceptReloadRuntimeBaseline: (@MainActor (Data) -> Void)?
    @Published private var reloadIssue: (generation: UInt64, message: String)?

    // Legacy source/API: no extra runtime refetch during Reload.
    convenience init(initial: SettingsFileObservation, scheduler: (any SettingsAutosaveScheduling)? = nil,
                     dependencies: SettingsFileAutosaveDependencies) throws {
        try self.init(initial: initial, scheduler: scheduler, dependencies: dependencies,
                      reloadBaselineCallback: nil)
    }
    // Explicit callback initializer only; no defaulted trailing closure that
    // could change existing initializer inference. Caller supplies a nonthrowing
    // baseline-only assignment, never an app-mirror application.
    convenience init(initial: SettingsFileObservation, scheduler: (any SettingsAutosaveScheduling)? = nil,
                     dependencies: SettingsFileAutosaveDependencies,
                     acceptReloadRuntimeBaseline: @escaping @MainActor (Data) -> Void) throws {
        try self.init(initial: initial, scheduler: scheduler, dependencies: dependencies,
                      reloadBaselineCallback: acceptReloadRuntimeBaseline)
    }
    private init(initial: SettingsFileObservation, scheduler: (any SettingsAutosaveScheduling)?,
                 dependencies: SettingsFileAutosaveDependencies,
                 reloadBaselineCallback: (@MainActor (Data) -> Void)?) throws {
        acceptReloadRuntimeBaseline = reloadBaselineCallback
        let text = try Self.decode(initial)
        let context = SettingsFileAutosaveContext(initial: initial, dependencies: dependencies)
        self.context = context
        controller = SettingsAutosaveController(initialValue: SettingsFileDraft(text: text, generation: 0),
            debounce: 0.4, scheduler: scheduler, writer: { try await context.write($0) })
        controllerObservation = controller.objectWillChange.sink { [weak self] _ in self?.objectWillChange.send() }
    }
    private static func decode(_ observation: SettingsFileObservation) throws -> String {
        switch observation {
        case .absent: return ""
        case let .regular(bytes, _):
            guard let text = String(data: bytes, encoding: .utf8) else { throw SettingsFileDraftFailure.readFailed }
            return text
        }
    }
    var draft: String { controller.draft.text }
    var phase: SettingsAutosavePhase { controller.phase }
    var hasUnsavedChanges: Bool { controller.hasUnsavedChanges }
    var hasRecoverableDraft: Bool { hasUnsavedChanges || currentReloadIssue != nil }
    var isWriterInFlight: Bool { controller.isWriterInFlight }
    var canReload: Bool { !isWriterInFlight }
    private var currentReloadIssue: String? {
        guard reloadIssue?.generation == context.latestGeneration else { return nil }
        return reloadIssue?.message
    }
    var errorMessage: String? { currentReloadIssue ?? controller.errorMessage }
    var statusMessage: String {
        if let errorMessage { return errorMessage }
        switch phase {
        case .editing: return "Editing…"
        case .saving: return "Saving…"
        case .failed: return "Could not save. Your draft is kept; Retry."
        case .saved:
            if context.appliedGeneration == context.latestGeneration, let adoption = context.adoption {
                return adoption.statusMessage
            }
            return "Loaded saved settings."
        }
    }
    func edit(_ text: String) {
        guard text != draft else { return }
        reloadIssue = nil
        context.latestGeneration &+= 1
        controller.edit(SettingsFileDraft(text: text, generation: context.latestGeneration), kind: .text)
    }
    func flush() { controller.flush() }
    @discardableResult
    func retry() async -> Bool {
        if currentReloadIssue != nil { return await reloadSaved() }
        controller.retry()
        return false
    }
    @discardableResult
    func reloadSaved() async -> Bool {
        let revision = controller.revision
        let generation = context.latestGeneration
        guard !isWriterInFlight else { return false }
        let fresh: SettingsFileObservation
        let text: String
        let runtimeBaseline: Data?
        do {
            fresh = try await context.dependencies.read()
            text = try Self.decode(fresh)
            guard generation == context.latestGeneration, revision == controller.revision,
                  !isWriterInFlight else { return false }
            if acceptReloadRuntimeBaseline != nil {
                // The configured UI refetch validates the complete typed JSON
                // before returning. No defaults or runtime mirrors are applied.
                let runtime = try await context.dependencies.refetchRuntime()
                guard generation == context.latestGeneration, revision == controller.revision,
                      !isWriterInFlight else { return false }
                let confirmed = try await context.dependencies.read()
                guard generation == context.latestGeneration, revision == controller.revision,
                      !isWriterInFlight else { return false }
                guard confirmed.bytes == fresh.bytes else {
                    reloadIssue = (generation, SettingsFileDraftFailure.conflict.localizedDescription)
                    return false
                }
                runtimeBaseline = runtime
            } else {
                runtimeBaseline = nil
            }
        } catch {
            if generation == context.latestGeneration {
                reloadIssue = (generation, SettingsFileDraftFailure.readFailed.localizedDescription)
            }
            return false
        }
        guard generation == context.latestGeneration, revision == controller.revision, !isWriterInFlight else { return false }
        let next = generation &+ 1
        guard controller.adoptObservedValue(SettingsFileDraft(text: text, generation: next), ifRevision: revision) else { return false }
        context.adoptObserved(fresh, generation: next)
        // All final commits are synchronous with no await. The optional hook
        // advances only in-memory typed comparison baseline, never app mirrors.
        if let runtimeBaseline { acceptReloadRuntimeBaseline?(runtimeBaseline) }
        reloadIssue = nil
        return true
    }
}
