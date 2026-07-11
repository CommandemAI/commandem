import Foundation

// CommandemSessions is the read-only History feed: one-shot calls to
// `commandem sessions` for the window's History pane. Pure transport —
// it shells the Go CLI and decodes the stable JSON it emits; it owns
// no session logic. The session id it surfaces is exactly what
// `commandem chat --resume <id>` takes, which is the History -> Chat
// bridge (click a past session, continue it live).
enum CommandemSessions {
    // SessionInfo decodes one element of `sessions --json` (a JSON
    // array of past Claude sessions for the project, newest first).
    struct SessionInfo: Decodable, Identifiable, Hashable {
        let id: String
        let title: String?  // ai-title from claude, OR first user-msg snippet
        let lastActivity: String
        let messages: Int
        let path: String

        enum CodingKeys: String, CodingKey {
            case id, title, messages, path
            case lastActivity = "last_activity"
        }

        // displayTitle: human-meaningful label for the picker/list.
        // Title first; id-prefix last as the always-available fallback.
        var displayTitle: String {
            if let t = title, !t.isEmpty { return t }
            return "Session " + String(id.prefix(8))
        }
    }

    // Turn decodes one line of `sessions --view --json` (NDJSON, one
    // turn per line — NOT a JSON array, unlike the list above).
    struct Turn: Decodable, Identifiable, Hashable {
        var id: String { ts + role + String(text.prefix(24)) }
        let role: String
        let text: String
        let ts: String
    }

    // nil = the command failed (vs an empty array for "no sessions yet").
    static func list(commandemPath: String?, project: String) async -> [SessionInfo]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["sessions", "--json", project])
        guard r.ok,
              let data = r.output.data(using: .utf8),
              let sessions = try? JSONDecoder().decode([SessionInfo].self, from: data)
        else { return nil }
        return sessions
    }

    static func turns(commandemPath: String?, project: String,
                      session: String, n: Int) async -> [Turn] {
        // --session targets the selected session, not just the most recent.
        var args = ["sessions", "--view", "--json", "--n", String(n)]
        if !session.isEmpty { args += ["--session", session] }
        args.append(project)
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard r.ok else { return [] }
        var turns: [Turn] = []
        for line in r.output.split(separator: "\n") {
            if let data = line.data(using: .utf8),
               let t = try? JSONDecoder().decode(Turn.self, from: data) {
                turns.append(t)
            }
        }
        return turns
    }
}
