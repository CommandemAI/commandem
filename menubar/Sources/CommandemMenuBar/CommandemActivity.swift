import Foundation

// CommandemActivity reads `commandem activity --json` -- the cross-project news
// feed of commits, agent runs, check transitions, and deploys, newest-first,
// each event carrying its LOCAL comments. Read-only fetch + a comment writer
// that shells `commandem comment`. The Go core owns aggregation + the comment
// store; this is pure transport (the "shell owns no business logic" contract).
enum CommandemActivity {
    struct Comment: Decodable, Equatable, Identifiable {
        let id: String
        let text: String
        let project: String
        let ts: String
    }

    struct Event: Decodable, Equatable, Identifiable {
        let id: String
        let kind: String      // commit | run | check | deploy | instruction_change
        let project: String
        let ts: String
        let title: String
        let detail: String?
        let ok: Bool?
        let url: String?      // web view (GitHub commit page) when derivable
        let comments: [Comment]?
        // Additive, optional (absent on an older `commandem` binary -- a
        // missing field never blanks the row, it just falls back to the
        // Conventional-Commits heuristic; see ActivitySignificance). The Go
        // lane sends "feature" | "maintenance" | "attention"; an unknown or
        // absent value decodes to nil rather than failing the whole event.
        let significance: String?
        // Additive, optional: other project names a commit was deduplicated
        // across (a change landed in more than one tracked repo).
        let alsoIn: [String]?
        // Additive, optional, instruction_change only: the change was written by
        // an agent run, a dependency install or a third-party clone and is not
        // accepted yet (offer Accept); trustFile names a cloned file the owner
        // can mark as their own (offer Trust). Absent = a quiet entry.
        let needsReview: Bool?
        let trustFile: String?

        enum CodingKeys: String, CodingKey {
            case id, kind, project, ts, title, detail, ok, url, comments, significance
            case alsoIn = "also_in"
            case needsReview = "needs_review"
            case trustFile = "trust_file"
        }

        // A `let` stored property with a default-value initializer is
        // dropped from Swift's IMPLICIT memberwise initializer entirely
        // (not merely given a default argument) -- so every existing
        // fixture/call site built before these two fields existed needs
        // this explicit initializer to keep compiling unchanged.
        init(id: String, kind: String, project: String, ts: String, title: String,
             detail: String?, ok: Bool?, url: String?, comments: [Comment]?,
             significance: String? = nil, alsoIn: [String]? = nil,
             needsReview: Bool? = nil, trustFile: String? = nil) {
            self.id = id; self.kind = kind; self.project = project; self.ts = ts; self.title = title
            self.detail = detail; self.ok = ok; self.url = url; self.comments = comments
            self.significance = significance; self.alsoIn = alsoIn
            self.needsReview = needsReview; self.trustFile = trustFile
        }
    }

    private struct Envelope: Decodable { let events: [Event] }

    // Newest first. nil = the command failed (vs [] for "no activity yet").
    static func recent(commandemPath: String?, limit: Int = 30) async -> [Event]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["activity", "--json", "-n", String(limit)])
        guard r.ok, let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(Envelope.self, from: d) else { return nil }
        return env.events
    }

    // Add a LOCAL comment on an event (not a GitHub PR comment). true on success.
    @discardableResult
    static func comment(commandemPath: String?, eventID: String, text: String) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["comment", eventID, text, "--json"])
        return r.ok
    }
}
