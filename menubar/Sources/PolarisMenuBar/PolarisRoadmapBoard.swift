import Foundation

// PolarisRoadmapBoard backs the cross-project roadmap board: it reads every
// phase across every project (`polaris roadmap --board --json`) and moves a
// card between columns by writing the phase status back
// (`polaris roadmap <project> --set N --status <s>`). Pure transport -- the Go
// side owns the phase data (polaris.toml) and the comment-preserving writer.
//
// The card model is deliberately tracker-shaped (title / status / body), so the
// same data can later `gh issue create` and round-trip to GitHub/Linear -- the
// local-first authoring surface, not a rival system of record.
enum PolarisRoadmapBoard {
    struct Card: Decodable, Identifiable, Hashable {
        let project: String
        let workingDir: String
        let index: Int      // 1-based phase index, for `roadmap --set N`
        let title: String
        let status: String  // done | now | next | later
        let note: String?
        let issue: Int?     // linked GitHub issue number (nil/0 = none)
        let tasksDone: Int?
        let tasksTotal: Int?
        let due: String?

        var id: String { "\(project)\t\(index)" }

        enum CodingKeys: String, CodingKey {
            case project, index, title, status, note, issue, due
            case workingDir = "working_dir"
            case tasksDone = "tasks_done"
            case tasksTotal = "tasks_total"
        }
    }

    private struct Envelope: Decodable { let cards: [Card] }

    // The columns, in backlog->done reading order.
    static let columns = ["later", "next", "now", "done"]

    static func load(polarisPath: String?) async -> [Card] {
        let r = await PolarisExec.capture(polarisPath: polarisPath, ["roadmap", "--board", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(Envelope.self, from: data)
        else { return [] }
        return env.cards
    }

    // move rewrites a card's phase status (the drag-to-restatus action).
    @discardableResult
    static func move(polarisPath: String?, card: Card, to status: String) async -> Bool {
        let r = await PolarisExec.capture(polarisPath: polarisPath,
            ["roadmap", card.project, "--set", String(card.index), "--status", status])
        return r.ok
    }

    // parseCardID recovers (project, index) from a Card.id for a drop payload.
    static func parseID(_ id: String) -> (project: String, index: Int)? {
        let parts = id.split(separator: "\t", maxSplits: 1)
        guard parts.count == 2, let idx = Int(parts[1]) else { return nil }
        return (String(parts[0]), idx)
    }

    // promote creates a GitHub issue from a phase (via `roadmap --promote`, the
    // dialog is the confirmation so it passes --yes) and returns ok.
    @discardableResult
    static func promote(polarisPath: String?, card: Card) async -> Bool {
        let r = await PolarisExec.capture(polarisPath: polarisPath,
            ["roadmap", card.project, "--promote", String(card.index), "--yes"])
        return r.ok
    }
}
