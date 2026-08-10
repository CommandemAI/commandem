import Foundation

// CommandemChatsearch reads `commandem chatsearch --json` -- CROSS-ENGINE
// full-text search across every project's claude/codex/gemini transcripts.
// Backs the command palette's Conversations scope (the `?` sigil). Pure
// transport; the Go side owns the fan-out, ranking, and redaction.
enum CommandemChatsearch {
    struct Match: Decodable { let role: String; let text: String }

    struct Session: Decodable {
        let session_id: String
        let source: String?   // claude | codex | gemini
        let title: String?
        let hits: Int?
        let matches: [Match]?
    }

    struct ProjectResult: Decodable {
        let project: String
        let sessions: [Session]
    }

    struct Report: Decodable {
        let results: [ProjectResult]
    }

    // fetch runs a bounded, case-insensitive search (one snippet per session,
    // the palette only shows the lead match). Returns nil on decode failure.
    static func fetch(commandemPath: String?, query: String) async -> Report? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["chatsearch", "--json", "-i", "--max", "1", query])
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "chatsearch")
    }
}
