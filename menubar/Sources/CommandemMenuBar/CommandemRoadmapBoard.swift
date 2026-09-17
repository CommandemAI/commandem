import Foundation

// CommandemRoadmapBoard backs the cross-project roadmap board: it reads every
// phase across every project (`commandem roadmap --board --json`) and moves a
// card between columns by writing the phase status back
// (`commandem roadmap <project> --set N --status <s>`). Pure transport -- the Go
// side owns the phase data (polaris.toml) and the comment-preserving writer.
//
// The card model is deliberately tracker-shaped (title / status / body), so the
// same data can later `gh issue create` and round-trip to GitHub/Linear -- the
// local-first authoring surface, not a rival system of record.
enum CommandemRoadmapBoard {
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
        // Newest phase-thread comment (additive, phase 289): feeds the home
        // "Recent notes" strip. Optional so an older CLI decodes fine.
        var lastComment: String? = nil
        var lastCommentAt: String? = nil

        var id: String { "\(project)\t\(index)" }

        enum CodingKeys: String, CodingKey {
            case project, index, title, status, note, issue, due
            case workingDir = "working_dir"
            case tasksDone = "tasks_done"
            case tasksTotal = "tasks_total"
            case lastComment = "last_comment"
            case lastCommentAt = "last_comment_at"
        }
    }

    private struct Envelope: Decodable { let cards: [Card] }

    // The single-project `roadmap <p> --json` shape ({project, phases:[...]}),
    // reusing RoadmapView's RoadmapPhase/RoadmapTask decode types. The board
    // JSON carries only tasks_done/tasks_total counts, so the checklist detail
    // (title + done per task) comes from here.
    private struct PhasesEnvelope: Decodable { let phases: [RoadmapPhase] }

    // The columns, in backlog->done reading order.
    static let columns = ["later", "next", "now", "done"]

    // A fleet board can contain thousands of phases. Keep each project's most
    // recently added work first, and make the address users cite in chat
    // ("#455") searchable alongside its project, title, status, and note.
    // This stays pure so discoverability does not depend on SwiftUI rendering.
    static func cards(_ cards: [Card], in status: String, matching query: String) -> [Card] {
        let terms = query
            .split(whereSeparator: { $0.isWhitespace })
            .map { String($0) }
        return cards
            .filter { card in
                guard card.status == status else { return false }
                guard !terms.isEmpty else { return true }
                let haystack = [
                    card.project, card.title, card.status,
                    "#\(card.index)", String(card.index), card.note ?? ""
                ].joined(separator: " ")
                return terms.allSatisfy {
                    haystack.range(of: $0, options: [.caseInsensitive, .diacriticInsensitive]) != nil
                }
            }
            .sorted { lhs, rhs in
                let projectOrder = lhs.project.localizedCaseInsensitiveCompare(rhs.project)
                if projectOrder == .orderedSame { return lhs.index > rhs.index }
                return projectOrder == .orderedAscending
            }
    }

    static func load(commandemPath: String?) async -> [Card] {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["roadmap", "--board", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(Envelope.self, from: data)
        else { return [] }
        return env.cards
    }

    // move rewrites a card's phase status (the drag-to-restatus action).
    @discardableResult
    static func move(commandemPath: String?, card: Card, to status: String) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, "--set", String(card.index), "--status", status])
        return r.ok
    }

    // loadTasks fetches one project's per-phase checklists, keyed by the same
    // 1-based phase index the board cards carry -- so `tasks[card.index]` is
    // card's checklist. Phases without tasks are omitted.
    static func loadTasks(commandemPath: String?, project: String) async -> [Int: [RoadmapTask]] {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["roadmap", project, "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(PhasesEnvelope.self, from: data)
        else { return [:] }
        var out: [Int: [RoadmapTask]] = [:]
        for (i, ph) in env.phases.enumerated() {
            if let tasks = ph.tasks, !tasks.isEmpty { out[i + 1] = tasks }
        }
        return out
    }

    // toggleTask flips one checklist item (1-based task index) on a card's
    // phase -- the card checkbox action.
    @discardableResult
    static func toggleTask(commandemPath: String?, card: Card, task: Int) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, "--set", String(card.index), "--toggle-task", String(task)])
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
    static func promote(commandemPath: String?, card: Card) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, "--promote", String(card.index), "--yes"])
        return r.ok
    }
}
