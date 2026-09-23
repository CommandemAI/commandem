import Foundation

// CommandemBoard reads `commandem board <project> --json` -- the cross-project
// message board scoped to one project's thread (notes to/from it + broadcasts).
// The shell owns no logic: the Go core computes the thread; this decodes it.
enum CommandemBoard {
    // Mirrors internal/board.Message. Additive/tolerant: an unknown field is
    // ignored, a dropped numeric/string defaults rather than blanking the pane.
    struct Message: Decodable, Equatable, Identifiable {
        let id: String
        var from: String = ""
        let to: String
        var kind: String = "note"
        let body: String
        let at: String
        var read: Bool = false

        enum CodingKeys: String, CodingKey {
            case id, from, to, kind, body, at, read
        }

        init(id: String, from: String = "", to: String,
             kind: String = "note", body: String, at: String,
             read: Bool = false) {
            self.id = id
            self.from = from
            self.to = to
            self.kind = kind
            self.body = body
            self.at = at
            self.read = read
        }

        /// Go omits false/empty values (`read`, owner `from`, and the default
        /// kind) from board JSON. Synthesized Decodable treats those missing
        /// non-optional keys as an error, which used to discard the entire
        /// unread response and leave Clear Board disabled. Decode the wire
        /// contract explicitly and retain the same domain defaults.
        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decode(String.self, forKey: .id)
            from = try values.decodeIfPresent(String.self, forKey: .from) ?? ""
            to = try values.decode(String.self, forKey: .to)
            kind = try values.decodeIfPresent(String.self, forKey: .kind) ?? "note"
            body = try values.decode(String.self, forKey: .body)
            at = try values.decode(String.self, forKey: .at)
            read = try values.decodeIfPresent(Bool.self, forKey: .read) ?? false
        }

        // A note from the owner (no sender project) reads as (owner request).
        var sender: String { from.isEmpty ? "you" : from }
    }

    private struct Report: Decodable {
        let scope: String
        let messages: [Message]
    }

    // list returns a project's thread newest-first, or nil on failure (the pane
    // keeps its last value rather than blanking).
    static func list(commandemPath: String?, project: String) async -> [Message]? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath, ["board", project, "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = decodeJSON(Report.self, from: data, context: "board")
        else { return nil }
        return rep.messages
    }

    // fleet returns the whole board (all projects), newest-first, for the home
    // fleet-wide Messages section. nil on failure (caller keeps its last value).
    static func fleet(commandemPath: String?, limit: Int = 12) async -> [Message]? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath, ["board", "--json", "-n", "\(limit)"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = decodeJSON(Report.self, from: data, context: "board-fleet")
        else { return nil }
        return rep.messages
    }

    // unreadCount is the badge number for a project: its unread inbound notes.
    static func unreadCount(commandemPath: String?, project: String) async -> Int {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath, ["board", project, "--unread", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = decodeJSON(Report.self, from: data, context: "board-unread")
        else { return 0 }
        return rep.messages.count
    }

    // The unified Notifications pane reads the same workspace-scoped unread
    // set that Clear all will mark. Keeping this command shape beside the clear
    // command prevents the two surfaces from silently disagreeing about scope.
    static let unreadArgs = ["board", "--unread", "--json"]

    static func unread(commandemPath: String?) async -> [Message]? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath, unreadArgs)
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = decodeJSON(Report.self, from: data, context: "board-unread-fleet")
        else { return nil }
        return rep.messages
    }

    // The Home Messages card's fleet-wide clear operation. The Go verb owns
    // active-workspace scoping and durable read state; returning the exact ids
    // lets Home update only what the CLI actually marked instead of pretending
    // every cached row succeeded.
    static let markAllReadArgs = ["board", "--unread", "--mark-read", "--json"]

    static func markAllRead(commandemPath: String?) async -> Set<String>? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath, markAllReadArgs)
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = decodeJSON(Report.self, from: data, context: "board-mark-all-read")
        else { return nil }
        return Set(rep.messages.map(\.id))
    }

    static func applyingReadIDs(_ ids: Set<String>,
                                to messages: [Message]) -> [Message] {
        messages.map { message in
            var next = message
            if ids.contains(next.id) { next.read = true }
            return next
        }
    }

    // A broadcast or owner-addressed note belongs to the sender's board. A
    // project-addressed note belongs to the recipient's board. nil means the
    // owner posted an unscoped note, for which there is no project to open.
    static func targetProject(for message: Message) -> String? {
        let recipient = message.to.trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        if recipient == "all" || ["you", "me", "owner", "self"].contains(recipient) {
            return message.sender == "you" ? nil : message.sender
        }
        return recipient.isEmpty ? nil : message.to
    }
}
