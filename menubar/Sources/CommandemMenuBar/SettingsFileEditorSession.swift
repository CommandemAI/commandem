import Combine
import Foundation

@MainActor
struct SettingsFileEditorEnvironment {
    let sessions: SettingsFileEditSessions
    let capture: @MainActor (String?, [String], String?, TimeInterval) async -> SettingsFileCommandResult
    let adopt: @MainActor (Data, Data) throws -> SavedSettingsAdoption

    // Tests must inject a new sessions owner, synthetic CLI and isolated adopter.
    static var live: Self {
        Self(sessions: .shared, capture: { path, args, stdin, timeout in
            let result = await CommandemExec.capture(commandemPath: path, args,
                                                      stdin: stdin, timeout: timeout)
            return SettingsFileCommandResult(exitCode: result.exitCode,
                                             stdout: Data(result.output.utf8))
        }, adopt: { next, previous in
            try PrefsSync.shared.adoptSavedSettingsJSON(next, previousJSON: previous)
        })
    }
}

@MainActor
private final class SettingsFileRuntimeBaseline {
    private var acceptedJSON: Data
    private let adopt: @MainActor (Data, Data) throws -> SavedSettingsAdoption
    init(initialJSON: Data, adopt: @escaping @MainActor (Data, Data) throws -> SavedSettingsAdoption) {
        acceptedJSON = initialJSON
        self.adopt = adopt
    }
    func acceptReload(_ next: Data) {
        acceptedJSON = next // Pure in-memory baseline assignment; no mirrors.
    }
    func apply(_ next: Data) throws -> SavedSettingsAdoption {
        let result = try adopt(next, acceptedJSON)
        acceptedJSON = next // Only after the entire synchronous adoption succeeds.
        return result
    }
}

// The generic one-entry app owner retains this typed wrapper across close/reopen.
// It keeps source identity, Reveal path and accepted JSON with the draft adapter.
@MainActor
final class SettingsFileEditorSession: SettingsFileRetainedSession {
    let fileURL: URL
    let adapter: SettingsFileAutosaveAdapter
    private let runtimeBaseline: SettingsFileRuntimeBaseline
    var hasRecoverableDraft: Bool { adapter.hasRecoverableDraft }

    // Lexical path identity only. No symlink resolution, ownership admission,
    // source relocation or hidden home/support-directory fallback is added.
    nonisolated static func fileURL(in data: Data) throws -> URL {
        struct Envelope: Decodable { let path: String }
        guard let envelope = try? JSONDecoder().decode(Envelope.self, from: data),
              let source = SettingsFileEditSource(admittedPath: envelope.path) else {
            throw SettingsFileDraftFailure.readFailed
        }
        return URL(fileURLWithPath: source.admittedPath).standardizedFileURL
    }
    nonisolated static func validateRuntimeJSON(_ data: Data, for expectedURL: URL) throws {
        try PrefsSync.validateSavedSettingsJSON(data)
        guard try fileURL(in: data) == expectedURL else { throw SettingsFileDraftFailure.readFailed }
    }

    init(fileURL: URL, initial: SettingsFileObservation, initialJSON: Data,
         cli: SettingsFileDraftCLI,
         adopt: @escaping @MainActor (Data, Data) throws -> SavedSettingsAdoption) throws {
        self.fileURL = fileURL
        let publisher = SettingsFilePublisher(path: fileURL)
        let baseline = SettingsFileRuntimeBaseline(initialJSON: initialJSON, adopt: adopt)
        runtimeBaseline = baseline
        adapter = try SettingsFileAutosaveAdapter(initial: initial, dependencies: .init(
            validate: { capturedText in await cli.validate(capturedText) },
            read: {
                try await Task.detached(priority: .utility) { try publisher.observe() }.value
            },
            publish: { expected, capturedBytes in
                try await Task.detached(priority: .utility) {
                    try publisher.publishValidated(expected: expected, bytes: capturedBytes)
                }.value
            },
            refetchRuntime: {
                let data = try await cli.runtimeJSON()
                try SettingsFileEditorSession.validateRuntimeJSON(data, for: fileURL)
                return data
            },
            applyRuntimeJSON: { try baseline.apply($0) }
        ), acceptReloadRuntimeBaseline: { baseline.acceptReload($0) })
    }
}

@MainActor
final class SettingsFileEditorState: ObservableObject {
    @Published private(set) var session: SettingsFileEditorSession?
    @Published private(set) var loading = false
    @Published private(set) var loadIssue: String?
    @Published private(set) var reloadGeneration: UInt64 = 0
    private let environment: SettingsFileEditorEnvironment
    private var lease: SettingsFileEditSessions.Lease<SettingsFileEditorSession>?
    private var observation: AnyCancellable?
    private var loadGeneration: UInt64 = 0

    init(environment: SettingsFileEditorEnvironment) { self.environment = environment }

    func attach(commandemPath: String?) async {
        guard lease == nil else { return }
        loadGeneration &+= 1
        let generation = loadGeneration
        loading = true
        loadIssue = nil
        defer { if generation == loadGeneration { loading = false } }
        do {
            // A failed/dirty session remains reachable even if CLI lookup is
            // temporarily unavailable. Never manufacture a new source in fallback.
            if let retained: SettingsFileEditSessions.Lease<SettingsFileEditorSession> =
                try environment.sessions.resumeRetained() {
                bind(retained)
                return
            }
            guard let commandemPath else { throw SettingsFileDraftFailure.validationUnavailable }
            let capture = environment.capture
            let cli = SettingsFileDraftCLI(capture: { args, stdin, timeout in
                await capture(commandemPath, args, stdin, timeout)
            })
            let discoveryJSON = try await cli.runtimeJSON()
            guard generation == loadGeneration, !Task.isCancelled else { return }
            let fileURL = try SettingsFileEditorSession.fileURL(in: discoveryJSON)
            guard let normalizedSource = SettingsFileEditSource(admittedPath: fileURL.path) else {
                throw SettingsFileDraftFailure.readFailed
            }
            let publisher = SettingsFilePublisher(path: fileURL)
            let before = try await Task.detached(priority: .utility) { try publisher.observe() }.value
            guard generation == loadGeneration, !Task.isCancelled else { return }
            let runtimeJSON = try await cli.runtimeJSON()
            try SettingsFileEditorSession.validateRuntimeJSON(runtimeJSON, for: fileURL)
            guard generation == loadGeneration, !Task.isCancelled else { return }
            let after = try await Task.detached(priority: .utility) { try publisher.observe() }.value
            guard generation == loadGeneration, !Task.isCancelled else { return }
            // Pair initial draft with runtime comparison baseline from a stable
            // bytes/presence window. No universal CAS/ABA guarantee is claimed.
            guard before.bytes == after.bytes else { throw SettingsFileDraftFailure.conflict }
            let adopt = environment.adopt
            let acquired = try environment.sessions.acquire(source: normalizedSource) {
                try SettingsFileEditorSession(fileURL: fileURL, initial: after,
                                              initialJSON: runtimeJSON, cli: cli, adopt: adopt)
            }
            bind(acquired)
        } catch SettingsFileDraftFailure.conflict {
            if generation == loadGeneration {
                loadIssue = "Saved settings changed while loading. Nothing was replaced; Retry."
            }
        } catch SettingsFileEditSessions.AdmissionFailure.retainedDifferentSource {
            if generation == loadGeneration {
                loadIssue = "Another settings draft is still open. Return to it before changing sources."
            }
        } catch {
            if generation == loadGeneration {
                // Failed initial reads are not an empty editable draft. Fixed
                // text only: no parser, CLI stderr or filesystem error is echoed.
                loadIssue = "Could not load saved settings. Nothing was replaced; Retry."
            }
        }
    }
    private func bind(_ lease: SettingsFileEditSessions.Lease<SettingsFileEditorSession>) {
        guard let session = lease.session else { return }
        self.lease = lease
        self.session = session
        observation = session.adapter.objectWillChange.sink { [weak self] _ in
            self?.objectWillChange.send()
        }
    }
    func flush() { session?.adapter.flush() }
    func retry(commandemPath: String?) async {
        if let active = session {
            let reloaded = await active.adapter.retry()
            if reloaded, session === active { reloadGeneration &+= 1 }
        } else { await attach(commandemPath: commandemPath) }
    }
    func reloadSaved() async {
        guard let active = session else { return }
        let adopted = await active.adapter.reloadSaved()
        guard adopted, session === active else { return }
        // This key is never draft/generation/status. Only a successful explicit
        // Reload reconstructs this leaf editor to seed native visible text.
        reloadGeneration &+= 1
    }
    func detach() {
        loadGeneration &+= 1
        session?.adapter.flush()
        lease?.release()
        lease = nil
        observation?.cancel()
        observation = nil
        session = nil
        loading = false
    }
}
