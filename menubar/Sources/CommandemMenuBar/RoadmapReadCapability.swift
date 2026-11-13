import Foundation

/// An older CLI rejects new flags before it can return a roadmap. Share one
/// bounded help read per observed executable revision, including concurrent
/// consumers. Stat identity is checked on reading intents, never render bodies.
actor RoadmapReadCapability {
    typealias Probe = @Sendable (String) async -> CommandemExec.Result
    typealias Identity = @Sendable (String) -> String?
    private let probe: Probe
    private let inspect: Identity
    private struct Entry {
        let identity: String
        let task: Task<Bool, Never>
    }
    private var pending: [String: Entry] = [:]

    init(probe: @escaping Probe = { path in
        await CommandemExec.capture(commandemPath: path, ["roadmap", "--help"], timeout: 5)
    }, inspect: @escaping Identity = { ChatHistoryExecutableIdentity.inspect($0)?.identity }) {
        self.probe = probe
        self.inspect = inspect
    }

    nonisolated static func advertisesPartialRead(_ result: CommandemExec.Result) -> Bool {
        guard result.ok else { return false }
        return result.output.split(separator: "\n").contains { line in
            line.split(whereSeparator: \.isWhitespace).first == "--partial-ok"
        }
    }

    func supportsPartialRead(commandemPath: String?) async -> Bool {
        guard let commandemPath, !commandemPath.isEmpty else { return false }
        guard let identity = inspect(commandemPath) else {
            pending[commandemPath] = nil
            return false
        }
        let task: Task<Bool, Never>
        if let cached = pending[commandemPath], cached.identity == identity {
            task = cached.task
        } else {
            let probe = self.probe
            task = Task { Self.advertisesPartialRead(await probe(commandemPath)) }
            pending[commandemPath] = Entry(identity: identity, task: task)
        }
        let supported = await task.value
        // A normal in-place install/downgrade must not inherit the prior
        // executable's advertised flags. Metadata is evidence at this task
        // boundary, not an immutable executable lease or a content hash.
        guard inspect(commandemPath) == identity else { return false }
        return supported
    }
}

enum FleetRoadmapRead {
    static let capability = RoadmapReadCapability()

    static func arguments(board: Bool, partialSupported: Bool) -> [String] {
        ["roadmap"] + (board ? ["--board"] : []) + ["--json"]
            + (partialSupported ? ["--partial-ok"] : [])
    }

    static func capture(commandemPath: String?, board: Bool) async -> CommandemExec.Result {
        let supported = await capability.supportsPartialRead(commandemPath: commandemPath)
        return await CommandemExec.capture(commandemPath: commandemPath,
            arguments(board: board, partialSupported: supported), timeout: 30)
    }

    static func partialMessage(_ errors: [String: String]) -> String? {
        guard !errors.isEmpty else { return nil }
        let details = errors.sorted { $0.key < $1.key }
            .map { "\($0.key): \($0.value)" }.joined(separator: " · ")
        return "Roadmap is partial: \(details)"
    }
}
