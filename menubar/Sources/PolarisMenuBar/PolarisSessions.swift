import Foundation

// PolarisSessions is the read-only History feed: one-shot calls to
// `polaris sessions` for the window's History pane. Pure transport —
// it shells the Go CLI and decodes the stable JSON it emits; it owns
// no session logic. The session id it surfaces is exactly what
// `polaris chat --resume <id>` takes, which is the History -> Chat
// bridge (click a past session, continue it live).
enum PolarisSessions {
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

    static func list(polarisPath: String?, project: String) async -> [SessionInfo] {
        guard let out = run(polarisPath, ["sessions", "--json", project]),
              let data = out.data(using: .utf8),
              let sessions = try? JSONDecoder().decode([SessionInfo].self, from: data)
        else { return [] }
        return sessions
    }

    static func turns(polarisPath: String?, project: String,
                      session: String, n: Int) async -> [Turn] {
        // Flags before the positional (stdlib `flag` quirk). --session
        // targets the selected session, not just the most recent.
        var args = ["sessions", "--view", "--json", "--n", String(n)]
        if !session.isEmpty { args += ["--session", session] }
        args.append(project)
        guard let out = run(polarisPath, args) else { return [] }
        var turns: [Turn] = []
        for line in out.split(separator: "\n") {
            if let data = line.data(using: .utf8),
               let t = try? JSONDecoder().decode(Turn.self, from: data) {
                turns.append(t)
            }
        }
        return turns
    }

    // run executes a polaris subcommand and returns trimmed stdout, or
    // nil on spawn/exit failure. Synchronous but called from a Task.
    private static func run(_ path: String?, _ args: [String]) -> String? {
        guard let path else { return nil }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        let outPipe = Pipe()
        p.standardOutput = outPipe
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
        } catch {
            return nil
        }
        let data = outPipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        guard p.terminationStatus == 0 else { return nil }
        return String(data: data, encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
