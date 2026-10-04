import Foundation
import Observation

typealias NotesCommandRunner = @Sendable ([String]) async -> CommandemExec.Result

/// Command forwarding only: the existing CLI remains the scratchpad store.
@MainActor @Observable
final class CommandemNotes {
    static let saveFailure = "Saving the private note was not confirmed. Your draft is kept. Refresh notes before trying again to avoid a duplicate."
    static let clearFailure = "Clearing private notes was not confirmed. The last loaded notes and your draft are kept. Refresh notes before trying again."
    static let loadFailure = "Could not refresh private notes. The last loaded notes and your draft are kept."
    static let contractFailure = "The private notes response did not match this project. The last loaded notes and your draft are kept."
    struct Note: Decodable, Equatable { let ts: String; let text: String }
    private struct Envelope: Decodable {
        let schemaVersion: Int
        let project: String
        let notes: [Note]
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version"
            case project, notes
        }
    }

    let project: String
    private(set) var notes: [Note] = []
    var draft = "" { didSet { draftRevision += 1 } }
    private(set) var busy = false
    private(set) var loaded = false
    private(set) var error: String?
    @ObservationIgnored private var draftRevision = 0
    @ObservationIgnored private let runner: NotesCommandRunner?
    @ObservationIgnored private var commandemPath: String?

    init(project: String, commandemPath: String?, runner: NotesCommandRunner? = nil) {
        self.project = project
        self.commandemPath = commandemPath
        self.runner = runner
    }

    func updateCommandemPath(_ path: String?) { commandemPath = path }

    private func run(_ args: [String]) async -> CommandemExec.Result {
        if let runner { return await runner(args) }
        return await CommandemExec.capture(commandemPath: commandemPath, args)
    }

    /// Guard synchronously, before scheduling work, against Return/button bursts.
    @discardableResult
    func add() -> Task<Void, Never>? {
        let outgoing = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !busy, !outgoing.isEmpty else { return nil }
        let submittedRevision = draftRevision
        busy = true; error = nil
        return Task {
            defer { busy = false }
            // A note that spells a flag is still text, never an operation.
            let result = await run(["notes", project, "--", outgoing])
            guard result.ok else {
                error = Self.saveFailure
                return
            }
            // An edit-then-revert is also a new draft, not ours to consume.
            if draftRevision == submittedRevision { draft = "" }
            await readNotes()
        }
    }

    @discardableResult
    func clear() -> Task<Void, Never>? {
        guard !busy else { return nil }
        busy = true; error = nil
        return Task {
            defer { busy = false }
            let result = await run(["notes", project, "--clear"])
            guard result.ok else {
                error = Self.clearFailure
                return
            }
            notes = []; loaded = true
            await readNotes()
        }
    }

    /// Retry is a read, never a replay of an uncertain append/delete.
    func reload() async {
        guard !busy else { return }
        busy = true; error = nil
        defer { busy = false }
        await readNotes()
    }

    private func readNotes() async {
        let result = await run(["notes", project, "--json"])
        guard result.ok else {
            error = Self.loadFailure
            return
        }
        guard let data = result.output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(Envelope.self, from: data),
              envelope.schemaVersion == 1, envelope.project == project else {
            error = Self.contractFailure
            return
        }
        notes = envelope.notes
        loaded = true
        error = nil
    }
}
