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

    struct Milestone: Decodable, Identifiable, Hashable {
        let project: String
        let workingDir: String
        let index: Int
        let title: String
        let status: String
        let why: String?
        let due: String?
        let phasesDone: Int?
        let phasesTotal: Int?

        var id: String { "\(project)\tmilestone\t\(index)" }

        init(project: String, workingDir: String, index: Int, title: String,
             status: String, why: String?, due: String?, phasesDone: Int?,
             phasesTotal: Int?) {
            self.project = project
            self.workingDir = workingDir
            self.index = index
            self.title = title
            self.status = status
            self.why = why
            self.due = due
            self.phasesDone = phasesDone
            self.phasesTotal = phasesTotal
        }

        enum CodingKeys: String, CodingKey {
            case project, index, title, status, why, due
            case workingDir = "working_dir"
            case phasesDone = "missions_done"
            case phasesTotal = "missions_total"
            case legacyPhasesDone = "phases_done"
            case legacyPhasesTotal = "phases_total"
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            project = try c.decode(String.self, forKey: .project)
            workingDir = try c.decode(String.self, forKey: .workingDir)
            index = try c.decode(Int.self, forKey: .index)
            title = try c.decode(String.self, forKey: .title)
            status = try c.decode(String.self, forKey: .status)
            why = try c.decodeIfPresent(String.self, forKey: .why)
            due = try c.decodeIfPresent(String.self, forKey: .due)
            phasesDone = try c.decodeIfPresent(Int.self, forKey: .phasesDone)
                ?? c.decodeIfPresent(Int.self, forKey: .legacyPhasesDone)
            phasesTotal = try c.decodeIfPresent(Int.self, forKey: .phasesTotal)
                ?? c.decodeIfPresent(Int.self, forKey: .legacyPhasesTotal)
        }
    }

    struct Snapshot {
        let cards: [Card]
        let milestones: [Milestone]
    }

    struct PlanCommitment: Decodable, Hashable {
        let ref: String
        let project: String
        let phase: Int
        let title: String
        let status: String?
        let missing: Bool?

        private enum CodingKeys: String, CodingKey {
            case ref, project, mission, phase, title, status, missing
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            ref = try c.decode(String.self, forKey: .ref)
            project = try c.decode(String.self, forKey: .project)
            phase = try c.decodeIfPresent(Int.self, forKey: .mission)
                ?? c.decode(Int.self, forKey: .phase)
            title = try c.decode(String.self, forKey: .title)
            status = try c.decodeIfPresent(String.self, forKey: .status)
            missing = try c.decodeIfPresent(Bool.self, forKey: .missing)
        }
    }

    struct PlanSnapshot {
        let cards: [Card]
        let milestones: [Milestone]
        let committed: [PlanCommitment]
        let needsYouCount: Int
        let sourceMS: [String: Int]
        let sourceErrors: [String: String]
    }

    struct SearchHit: Identifiable, Equatable {
        enum Kind: String { case phase, milestone }
        let kind: Kind
        let project: String
        let index: Int
        let title: String
        let status: String
        let detail: String?

        var id: String { "\(project)\t\(kind.rawValue)\t\(index)" }
        var address: String { kind == .phase ? "#\(index)" : "C\(index)" }
        var roadmapRef: TranscriptDoc.RoadmapRef {
            kind == .phase
                ? TranscriptDoc.RoadmapRef(phase: index)
                : TranscriptDoc.RoadmapRef(milestone: index)
        }
    }

    private struct Envelope: Decodable {
        let cards: [Card]
        let milestones: [Milestone]?

        enum CodingKeys: String, CodingKey {
            case missions, campaigns
            case cards, milestones // legacy CLI compatibility
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            cards = try c.decodeIfPresent([Card].self, forKey: .missions)
                ?? c.decodeIfPresent([Card].self, forKey: .cards) ?? []
            milestones = try c.decodeIfPresent([Milestone].self, forKey: .campaigns)
                ?? c.decodeIfPresent([Milestone].self, forKey: .milestones)
        }
    }

    private struct PlanEnvelope: Decodable {
        let phases: [Card]
        let milestones: [Milestone]
        let committed: [PlanCommitment]
        let needsYou: [PlanNeedsYou]
        let sourceMS: [String: Int]
        let sourceErrors: [String: String]?

        enum CodingKeys: String, CodingKey {
            case missions, campaigns, phases, milestones, committed
            case needsYou = "needs_you"
            case sourceMS = "source_ms"
            case sourceErrors = "source_errors"
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            phases = try c.decodeIfPresent([Card].self, forKey: .missions)
                ?? c.decodeIfPresent([Card].self, forKey: .phases) ?? []
            milestones = try c.decodeIfPresent([Milestone].self, forKey: .campaigns)
                ?? c.decodeIfPresent([Milestone].self, forKey: .milestones) ?? []
            committed = try c.decode([PlanCommitment].self, forKey: .committed)
            needsYou = try c.decode([PlanNeedsYou].self, forKey: .needsYou)
            sourceMS = try c.decode([String: Int].self, forKey: .sourceMS)
            sourceErrors = try c.decodeIfPresent([String: String].self, forKey: .sourceErrors)
        }
    }

    // Plan only needs the count here. The inbox owns the full item contract;
    // decoding an empty marker keeps this transport insulated from additions.
    private struct PlanNeedsYou: Decodable {}

    // The single-project `roadmap <p> --json` shape ({project, phases:[...]}),
    // reusing RoadmapView's RoadmapPhase/RoadmapTask decode types. The board
    // JSON carries only tasks_done/tasks_total counts, so the checklist detail
    // (title + done per task) comes from here.
    private struct PhasesEnvelope: Decodable {
        let phases: [RoadmapPhase]

        enum CodingKeys: String, CodingKey { case missions, phases }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            phases = try c.decodeIfPresent([RoadmapPhase].self, forKey: .missions)
                ?? c.decodeIfPresent([RoadmapPhase].self, forKey: .phases) ?? []
        }
    }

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

    /// Ranked jump targets for the board's search field. Search is deliberately
    /// all-terms: "Commandem M2" narrows an address that exists in many
    /// projects, while an exact address or title ranks ahead of prose matches.
    static func search(cards: [Card], milestones: [Milestone], query: String) -> [SearchHit] {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let terms = trimmed.split(whereSeparator: { $0.isWhitespace }).map(String.init)
        guard !terms.isEmpty else { return [] }

        var hits = cards.map {
            SearchHit(kind: .phase, project: $0.project, index: $0.index,
                      title: $0.title, status: $0.status, detail: $0.note)
        }
        hits += milestones.map {
            SearchHit(kind: .milestone, project: $0.project, index: $0.index,
                      title: $0.title, status: $0.status, detail: $0.why)
        }
        func matches(_ hit: SearchHit) -> Bool {
            let haystack = [
                hit.project, hit.address, String(hit.index), hit.title,
                hit.status, hit.detail ?? "",
                hit.kind == .phase ? "Mission" : "Campaign",
                hit.kind == .milestone ? "M\(hit.index)" : ""
            ].joined(separator: " ")
            return terms.allSatisfy {
                haystack.range(of: $0, options: [.caseInsensitive, .diacriticInsensitive]) != nil
            }
        }
        func rank(_ hit: SearchHit) -> Int {
            if hit.address.compare(trimmed, options: .caseInsensitive) == .orderedSame { return 0 }
            if hit.title.compare(trimmed, options: .caseInsensitive) == .orderedSame { return 1 }
            if hit.title.range(of: trimmed, options: [.anchored, .caseInsensitive, .diacriticInsensitive]) != nil {
                return 2
            }
            if hit.project.compare(trimmed, options: .caseInsensitive) == .orderedSame { return 3 }
            return 4
        }
        return hits.filter(matches).sorted {
            let lr = rank($0), rr = rank($1)
            if lr != rr { return lr < rr }
            let projectOrder = $0.project.localizedCaseInsensitiveCompare($1.project)
            if projectOrder != .orderedSame { return projectOrder == .orderedAscending }
            if $0.kind != $1.kind { return $0.kind == .milestone }
            return $0.index > $1.index
        }
    }

    static func loadSnapshot(commandemPath: String?) async -> Snapshot {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["roadmap", "--board", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(Envelope.self, from: data)
        else { return Snapshot(cards: [], milestones: []) }
        return Snapshot(cards: env.cards, milestones: env.milestones ?? [])
    }

    static func loadPlanSnapshot(commandemPath: String?) async -> PlanSnapshot? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["plan", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return decodePlanSnapshot(data)
    }

    static func decodePlanSnapshot(_ data: Data) -> PlanSnapshot? {
        guard let env = try? JSONDecoder().decode(PlanEnvelope.self, from: data) else { return nil }
        return PlanSnapshot(cards: env.phases, milestones: env.milestones,
                            committed: env.committed,
                            needsYouCount: env.needsYou.count,
                            sourceMS: env.sourceMS,
                            sourceErrors: env.sourceErrors ?? [:])
    }

    static func load(commandemPath: String?) async -> [Card] {
        await loadSnapshot(commandemPath: commandemPath).cards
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
