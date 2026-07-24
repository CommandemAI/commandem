import Foundation

// CommandemHistory reads `commandem history --json` for the window's
// Activity tab — recent state transitions (check_failed, recovered,
// finished, agent phase changes, …). Read-only; the Go verb owns the
// history.jsonl.
enum CommandemHistory {
    struct Entry: Decodable, Identifiable {
        var id: String { ts + project + event }
        let ts: String
        let project: String
        let event: String
        let detail: Detail?

        struct Detail: Decodable {
            let exitCode: Int?
            let ok: Bool?
            enum CodingKeys: String, CodingKey {
                case exitCode = "exit_code"
                case ok
            }
        }
    }

    // Newest first. `project` filters to one project's events when set.
    // nil = the command failed (vs an empty array for "no recorded history").
    static func recent(commandemPath: String?, project: String?,
                       limit: Int = 200) async -> [Entry]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["history", "--json", "--limit", String(limit)])
        guard r.ok else { return nil }
        var out: [Entry] = []
        for line in r.output.split(separator: "\n") {
            if let d = line.data(using: .utf8),
               let e = try? JSONDecoder().decode(Entry.self, from: d) {
                if let project, e.project != project { continue }
                out.append(e)
            }
        }
        return out.reversed()
    }
}
