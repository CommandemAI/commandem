import Foundation

// Cross-project @ mentions (owner request 2026-11-28, Mission m-c34c201d).
// Typing `@` also lists live chats from OTHER projects by their permanent
// @name (e.g. @pathem-claude), captioned "Pathem, Claude", after this
// project's own entries. A message that starts with one is relayed through the
// existing named announce path (`announce --to @name`), the same store-and-
// deliver note the CLI sends; it is never sent to the current chat.
//
// Render-path rule: the composer only reads MentionDirectory's in-memory
// copy. The ledger read (`announce --lanes --json`) runs off the main thread
// with a deadline, is cached, and is single-flight.

struct MentionLane: Equatable, Sendable {
    let project: String
    let agent: String
    let names: [String]
}

actor CrossProjectLaneReader {
    typealias Capture = @Sendable (String, [String], TimeInterval) async -> (ok: Bool, output: String)
    static let shared = CrossProjectLaneReader()
    static let arguments = ["announce", "--lanes", "--json"]
    static let captureTimeout: TimeInterval = 8
    static let cacheTTL: TimeInterval = 10

    private struct Row: Decodable {
        let project: String
        let agent: String
        let names: [String]?
    }
    private struct Envelope: Decodable {
        let schemaVersion: Int
        let lanes: [Row]
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", lanes }
    }

    private let capture: Capture
    private var cache: (lanes: [MentionLane]?, at: Date)?
    private var flight: Task<[MentionLane]?, Never>?

    init(capture: Capture? = nil) {
        self.capture = capture ?? { path, args, timeout in
            let r = await CommandemExec.capture(commandemPath: path, args, timeout: timeout)
            return (r.ok && r.exitCode == 0, r.output)
        }
    }

    /// nil when the ledger is unreadable; callers then keep no cross-project rows.
    func lanes(commandemPath: String, force: Bool = false) async -> [MentionLane]? {
        if let flight { return await flight.value }
        if !force, let cache, Date().timeIntervalSince(cache.at) < Self.cacheTTL { return cache.lanes }
        let capture = self.capture
        let task = Task.detached(priority: .utility) { () -> [MentionLane]? in
            let r = await capture(commandemPath, Self.arguments, Self.captureTimeout)
            return Self.decode(r.ok ? r.output : nil)
        }
        flight = task
        let result = await task.value
        flight = nil
        cache = (result, Date())
        return result
    }

    nonisolated static func decode(_ output: String?) -> [MentionLane]? {
        guard let output, output.utf8.count <= 2_097_152,
              let env = try? JSONDecoder().decode(Envelope.self, from: Data(output.utf8)),
              env.schemaVersion == 1, env.lanes.count <= 512 else { return nil }
        return env.lanes.map { MentionLane(project: $0.project, agent: $0.agent, names: $0.names ?? []) }
    }
}

enum CrossProjectMention {
    /// Rows for live lanes of other projects. Only lanes with a registered
    /// permanent @name are offered (a provider@UUID address changes per session
    /// and is not a handle). A name already used wins once, first lane first.
    /// `includeCurrent` is for the Admiral chat: it has no pane of its own, so
    /// its host project's lanes (commandem-claude-1, ...) are offered too,
    /// straight from the ledger; the Admiral's own name is never offered.
    static func entries(lanes: [MentionLane], currentProject: String, includeCurrent: Bool = false) -> [MentionEntry] {
        let mine = Data(currentProject.utf8)
        var seen = Set<String>()
        var out: [MentionEntry] = []
        for lane in lanes where (includeCurrent || Data(lane.project.utf8) != mine) && !lane.project.isEmpty {
            for name in lane.names.sorted()
            where !(includeCurrent && name.lowercased() == MentionCommands.admiralHandle) && seen.insert(name).inserted {
                out.append(MentionEntry(handle: name, kind: .lane, agent: lane.agent,
                                        detail: "\(lane.project), \(ChatAgentPrefs.label(lane.agent))",
                                        project: lane.project))
            }
        }
        return out
    }

    /// A message that STARTS with a cross-project handle and has a body.
    static func parse(_ text: String, entries: [MentionEntry]) -> (entry: MentionEntry, message: String)? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.hasPrefix("@") else { return nil }
        let handle = trimmed.dropFirst().prefix { !$0.isWhitespace && $0 != ":" && $0 != "," }.lowercased()
        guard let entry = entries.first(where: { $0.kind == .lane && $0.handle.lowercased() == handle }) else { return nil }
        let rest = trimmed.dropFirst(handle.count + 1).drop { $0.isWhitespace || $0 == ":" || $0 == "," }
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return rest.isEmpty ? nil : (entry, rest)
    }

    /// The named announce argv: same path as `announce --to @name` in a shell.
    static func announceArguments(entry: MentionEntry, message: String, key: String = UUID().uuidString) -> [String] {
        ["announce", "--to", "@" + entry.handle, "--yes", "--as-owner", "--idempotency-key", key,
         "--", entry.project ?? "", message]
    }

    static let sendTimeout: TimeInterval = 15

    /// Stage the note, bounded. Returns the notice to show the owner.
    static func send(entry: MentionEntry, message: String, commandemPath: String?,
                     capture: @Sendable (String, [String], TimeInterval) async -> (ok: Bool, output: String)
                         = { p, a, t in
                             let r = await CommandemExec.capture(commandemPath: p, a, timeout: t)
                             let text = r.output.isEmpty ? r.stderr : r.output
                             return (r.ok && r.exitCode == 0, text)
                         }) async -> (ok: Bool, notice: String) {
        let who = "@\(entry.handle) (\(entry.detail))"
        guard let path = commandemPath, !path.isEmpty else {
            return (false, "Could not send to \(who): commandem is not available. Your draft is back.")
        }
        let r = await capture(path, announceArguments(entry: entry, message: message), sendTimeout)
        let first = r.output.split(whereSeparator: \.isNewline).first.map(String.init) ?? ""
        if r.ok {
            return (true, "Sent to \(who). " + (first.isEmpty ? "It arrives as that chat's next turn." : first))
        }
        let why = first.isEmpty ? "no answer within \(Int(sendTimeout)) seconds" : first
        return (false, "Could not send to \(who): \(why). Your draft is back.")
    }
}
