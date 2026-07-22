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
        let kind: String      // commit | run | check | deploy
        let project: String
        let ts: String
        let title: String
        let detail: String?
        let ok: Bool?
        let url: String?      // web view (GitHub commit page) when derivable
        let comments: [Comment]?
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
