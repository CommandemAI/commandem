import Foundation

// CommandemRoadmapBoard backs the cross-project roadmap board: it reads every
// mission across every project (`commandem roadmap --board --json`) and moves a
// card between columns by writing the mission status back
// (`commandem roadmap <project> --set N --status <s>`). Pure transport -- the Go
// side owns the mission data (polaris.toml) and the comment-preserving writer.
//
// The card model is deliberately tracker-shaped (title / status / body), so the
// same data can later `gh issue create` and round-trip to GitHub/Linear -- the
// local-first authoring surface, not a rival system of record.
enum CommandemRoadmapBoard {
    struct Mission: Decodable, Identifiable, Hashable {
        let project: String
        let workingDir: String
        var missionID: String? = nil
        let index: Int      // 1-based mission index, for `roadmap --set N`
        let title: String
        let status: String  // done | now | next | later
        let note: String?
        let issue: Int?     // linked GitHub issue number (nil/0 = none)
        let tasksDone: Int?
        let tasksTotal: Int?
        let due: String?
        var priority: Int? = nil
        var estimate: String? = nil
        var plannedStart: String? = nil
        var plannedEnd: String? = nil
        var dependsOn: [String] = []
        var dependencyIssues: [String] = []
        var gateID: String? = nil
        var gateReadiness: String? = nil
        // Newest mission-thread comment (additive, mission 289): feeds the home
        // "Recent roadmap history" strip. Optional so an older CLI decodes fine.
        var lastComment: String? = nil
        var lastCommentAt: String? = nil
        var localCommentCount: Int? = nil
        // Mission m-fed79cd3 Slice 4: the board-card analog of
        // RoadmapMission.step (same MissionStepJSON shape, attached by
        // cmd/commandem's attachCardSteps). nil on an older CLI or a
        // workbench-lane/un-derivable card -- read as "no evidence
        // computed", never fabricated.
        var step: MissionStepJSON? = nil
        // Owner view state from the support-dir pin store (docs/design-
        // roadmap-pin-sort.md); additive decode of the CLI's `pinned`
        // (omitempty). Never written back from here.
        var pinned: Bool? = nil
        // The cross-project Campaign group this card's own Campaign
        // declares (owner decision 5, docs/design-operation-runner.md;
        // shipped `op plan --theater`, commit 020821481). Resolved
        // server-side by internal/roadmap.BoardDataWithOptions -- this is
        // a plain decode, never a client-side join. nil/empty = no
        // Campaign, or a Campaign with no theater.
        var theater: String? = nil
        // Additive (Mission m-3dcd3ddc): the supported Campaign's title and
        // that Campaign's own due date, resolved server-side. `due` stays the
        // Mission's own value; PlanDeadline.effectiveDue does the inheritance.
        var campaign: String? = nil
        var campaignDue: String? = nil

        var id: String { "\(project)\t\(missionID ?? String(index))" }
        var ref: String { missionID.map { "\(project)@\($0)" } ?? "\(project)#\(index)" }

        enum CodingKeys: String, CodingKey {
            case missionID = "id"
            case project, index, title, status, note, issue, due
            case workingDir = "working_dir"
            case tasksDone = "tasks_done"
            case tasksTotal = "tasks_total"
            case priority, estimate
            case plannedStart = "planned_start"
            case plannedEnd = "planned_end"
            case dependsOn = "depends_on"
            case dependencyIssues = "dependency_issues"
            case gateID = "gate_id"
            case gateReadiness = "gate_readiness"
            case lastComment = "last_comment"
            case lastCommentAt = "last_comment_at"
            case localCommentCount = "local_comment_count"
            case step
            case pinned
            case theater
            case campaign
            case campaignDue = "campaign_due"
        }

        // Explicit memberwise init: adding a custom init(from decoder:)
        // below suppresses Swift's automatic memberwise init, so every
        // existing call site constructing a Mission by hand needs this one.
        // Parameter order/defaults are byte-identical to the properties
        // above (the signature the compiler would have synthesized), so no
        // call site changes.
        init(project: String, workingDir: String, missionID: String? = nil, index: Int,
             title: String, status: String, note: String?, issue: Int?,
             tasksDone: Int?, tasksTotal: Int?, due: String?,
             priority: Int? = nil, estimate: String? = nil,
             plannedStart: String? = nil, plannedEnd: String? = nil,
             dependsOn: [String] = [], dependencyIssues: [String] = [],
             gateID: String? = nil, gateReadiness: String? = nil,
             lastComment: String? = nil, lastCommentAt: String? = nil,
             localCommentCount: Int? = nil, step: MissionStepJSON? = nil,
             pinned: Bool? = nil, theater: String? = nil,
             campaign: String? = nil, campaignDue: String? = nil) {
            self.project = project
            self.workingDir = workingDir
            self.missionID = missionID
            self.index = index
            self.title = title
            self.status = status
            self.note = note
            self.issue = issue
            self.tasksDone = tasksDone
            self.tasksTotal = tasksTotal
            self.due = due
            self.priority = priority
            self.estimate = estimate
            self.plannedStart = plannedStart
            self.plannedEnd = plannedEnd
            self.dependsOn = dependsOn
            self.dependencyIssues = dependencyIssues
            self.gateID = gateID
            self.gateReadiness = gateReadiness
            self.lastComment = lastComment
            self.lastCommentAt = lastCommentAt
            self.localCommentCount = localCommentCount
            self.step = step
            self.pinned = pinned
            self.theater = theater
            self.campaign = campaign
            self.campaignDue = campaignDue
        }

        // Explicit decoder: the compiler-synthesized Decodable init (the
        // prior implementation) decodes a defaulted-but-non-Optional
        // property (dependsOn/dependencyIssues: [String] = []) as a
        // REQUIRED key, not decodeIfPresent-with-default, in this
        // toolchain. Go's `omitempty` drops both keys for any mission with
        // no dependencies -- 1424 of 1481 missions on the real registry --
        // so the synthesized init threw on literally the first real
        // mission decoded, which `try?` callers then observed only as a
        // silent nil. Every property here now explicitly tolerates a
        // missing key, matching Campaign's existing custom decoder below.
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            project = try c.decode(String.self, forKey: .project)
            workingDir = try c.decode(String.self, forKey: .workingDir)
            missionID = try c.decodeIfPresent(String.self, forKey: .missionID)
            index = try c.decode(Int.self, forKey: .index)
            title = try c.decode(String.self, forKey: .title)
            status = try c.decode(String.self, forKey: .status)
            note = try c.decodeIfPresent(String.self, forKey: .note)
            issue = try c.decodeIfPresent(Int.self, forKey: .issue)
            tasksDone = try c.decodeIfPresent(Int.self, forKey: .tasksDone)
            tasksTotal = try c.decodeIfPresent(Int.self, forKey: .tasksTotal)
            due = try c.decodeIfPresent(String.self, forKey: .due)
            priority = try c.decodeIfPresent(Int.self, forKey: .priority)
            estimate = try c.decodeIfPresent(String.self, forKey: .estimate)
            plannedStart = try c.decodeIfPresent(String.self, forKey: .plannedStart)
            plannedEnd = try c.decodeIfPresent(String.self, forKey: .plannedEnd)
            dependsOn = try c.decodeIfPresent([String].self, forKey: .dependsOn) ?? []
            dependencyIssues = try c.decodeIfPresent([String].self, forKey: .dependencyIssues) ?? []
            gateID = try c.decodeIfPresent(String.self, forKey: .gateID)
            gateReadiness = try c.decodeIfPresent(String.self, forKey: .gateReadiness)
            lastComment = try c.decodeIfPresent(String.self, forKey: .lastComment)
            lastCommentAt = try c.decodeIfPresent(String.self, forKey: .lastCommentAt)
            localCommentCount = try c.decodeIfPresent(Int.self, forKey: .localCommentCount)
            step = try c.decodeIfPresent(MissionStepJSON.self, forKey: .step)
            pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned)
            theater = try c.decodeIfPresent(String.self, forKey: .theater)
            campaign = try c.decodeIfPresent(String.self, forKey: .campaign)
            campaignDue = try c.decodeIfPresent(String.self, forKey: .campaignDue)
        }
    }

    struct Campaign: Decodable, Identifiable, Hashable {
        let project: String
        let workingDir: String
        var campaignID: String? = nil
        let index: Int
        let title: String
        let status: String
        let why: String?
        let due: String?
        let missionsDone: Int?
        let missionsTotal: Int?
        var localCommentCount: Int = 0
        // Owner view state from the support-dir pin store; see Mission.pinned.
        var pinned: Bool? = nil
        // Mirrors registry.Campaign.Theater verbatim; see Mission.theater.
        var theater: String? = nil

        var id: String { "\(project)\tcampaign\t\(campaignID ?? String(index))" }

        init(project: String, workingDir: String, campaignID: String? = nil,
             index: Int, title: String,
             status: String, why: String?, due: String?, missionsDone: Int?,
             missionsTotal: Int?, localCommentCount: Int = 0, pinned: Bool? = nil,
             theater: String? = nil) {
            self.project = project
            self.workingDir = workingDir
            self.campaignID = campaignID
            self.index = index
            self.title = title
            self.status = status
            self.why = why
            self.due = due
            self.missionsDone = missionsDone
            self.missionsTotal = missionsTotal
            self.localCommentCount = localCommentCount
            self.pinned = pinned
            self.theater = theater
        }

        enum CodingKeys: String, CodingKey {
            case project, index, title, status, why, due
            case campaignID = "id"
            case workingDir = "working_dir"
            case missionsDone = "missions_done"
            case missionsTotal = "missions_total"
            case legacyMissionsDone = "phases_done"
            case legacyMissionsTotal = "phases_total"
            case localCommentCount = "local_comment_count"
            case pinned
            case theater
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            project = try c.decode(String.self, forKey: .project)
            workingDir = try c.decode(String.self, forKey: .workingDir)
            campaignID = try c.decodeIfPresent(String.self, forKey: .campaignID)
            index = try c.decode(Int.self, forKey: .index)
            title = try c.decode(String.self, forKey: .title)
            status = try c.decode(String.self, forKey: .status)
            why = try c.decodeIfPresent(String.self, forKey: .why)
            due = try c.decodeIfPresent(String.self, forKey: .due)
            missionsDone = try c.decodeIfPresent(Int.self, forKey: .missionsDone)
                ?? c.decodeIfPresent(Int.self, forKey: .legacyMissionsDone)
            missionsTotal = try c.decodeIfPresent(Int.self, forKey: .missionsTotal)
                ?? c.decodeIfPresent(Int.self, forKey: .legacyMissionsTotal)
            localCommentCount = try c.decodeIfPresent(Int.self, forKey: .localCommentCount) ?? 0
            pinned = try c.decodeIfPresent(Bool.self, forKey: .pinned)
            theater = try c.decodeIfPresent(String.self, forKey: .theater)
        }
    }

    struct Snapshot {
        let missions: [Mission]
        let campaigns: [Campaign]
        var sourceErrors: [String: String] = [:]
        /// The payload came from a non-zero exit: some source could not be read,
        /// so this may not be the whole roadmap (audit P3).
        var partial = false
    }

    struct PlanCommitment: Decodable, Hashable {
        let ref: String
        let project: String
        let mission: Int
        let title: String
        let status: String?
        let missing: Bool?

        private enum CodingKeys: String, CodingKey {
            case ref, project, mission, legacyMission = "phase", title, status, missing
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            ref = try c.decode(String.self, forKey: .ref)
            project = try c.decode(String.self, forKey: .project)
            mission = try c.decodeIfPresent(Int.self, forKey: .mission)
                ?? c.decode(Int.self, forKey: .legacyMission)
            title = try c.decode(String.self, forKey: .title)
            status = try c.decodeIfPresent(String.self, forKey: .status)
            missing = try c.decodeIfPresent(Bool.self, forKey: .missing)
        }
    }

    struct PlanSnapshot {
        let missions: [Mission]
        let campaigns: [Campaign]
        let committed: [PlanCommitment]
        let needsYouCount: Int
        let capacity: [CapacityRow]
        let resourceCapacity: [ResourceCapacityRow]
        let sourceMS: [String: Int]
        let sourceErrors: [String: String]
        /// Additive `plan --json` fields; absent from an older CLI.
        var activeNow: [ActiveNowItem] = []
        var missionLastRun: [String: String] = [:]
    }

    struct CapacityRow: Decodable, Identifiable, Equatable {
        let provider: String
        let account: String?
        let kind: String
        let window: String
        let usedPct: Double?
        let amountUSD: Double?
        let resetsAt: String?
        let freshness: Int?
        let source: String

        var id: String { "\(provider):\(account ?? "default"):\(kind):\(window)" }

        private enum CodingKeys: String, CodingKey {
            case provider, account, kind, window, source, freshness
            case usedPct = "used_pct"
            case amountUSD = "amount_usd"
            case resetsAt = "resets_at"
        }
    }

    struct ResourceCapacityRow: Decodable, Identifiable, Equatable {
        let id: String
        let kind: String
        let name: String
        let state: String
        let detail: String
        let used: Int?
        let total: Int?
        let usedPct: Double?
        let source: String

        private enum CodingKeys: String, CodingKey {
            case id, kind, name, state, detail, used, total, source
            case usedPct = "used_pct"
        }
    }

    /// One mission's dependency neighborhood. This is intentionally a pure
    /// projection over the Plan snapshot: roadmaps remain authoritative, while
    /// the UI gets both the declared (needs) and derived (blocks) directions
    /// without persisting a second graph.
    struct DependencyNode: Identifiable, Equatable {
        let mission: Mission
        let prerequisites: [Mission]
        let blockedBy: [Mission]
        let dependents: [Mission]
        let unresolved: [String]
        let issues: [String]

        var id: String { mission.id }
        var isBlocked: Bool { !blockedBy.isEmpty || !unresolved.isEmpty || !issues.isEmpty }
        var isConnected: Bool {
            !prerequisites.isEmpty || !dependents.isEmpty || !unresolved.isEmpty || !issues.isEmpty
        }
    }

    /// Resolves durable `Project@m-id` references and keeps `Project#N` as a
    /// compatibility lookup for old manifests. Missing references remain in
    /// the result instead of disappearing; reverse edges are derived here so
    /// Plan can answer “what does this block?” from the same canonical data.
    static func dependencyNodes(_ missions: [Mission]) -> [DependencyNode] {
        var byRef: [String: Mission] = [:]
        for mission in missions {
            byRef[mission.ref] = mission
            byRef["\(mission.project)#\(mission.index)"] = mission
        }

        var reverse: [String: [Mission]] = [:]
        for mission in missions {
            for ref in mission.dependsOn {
                if let prerequisite = byRef[ref] {
                    reverse[prerequisite.id, default: []].append(mission)
                }
            }
        }

        func ordered(_ values: [Mission]) -> [Mission] {
            values.sorted {
                let projectOrder = $0.project.localizedCaseInsensitiveCompare($1.project)
                if projectOrder != .orderedSame { return projectOrder == .orderedAscending }
                return $0.index < $1.index
            }
        }

        return missions.map { mission in
            let prerequisites = mission.dependsOn.compactMap { byRef[$0] }
            let unresolved = mission.dependsOn.filter { byRef[$0] == nil }
            return DependencyNode(
                mission: mission,
                prerequisites: ordered(prerequisites),
                blockedBy: ordered(prerequisites.filter { $0.status != "done" }),
                dependents: ordered(reverse[mission.id] ?? []),
                unresolved: unresolved,
                issues: mission.dependencyIssues)
        }
    }

    struct TimelineItem: Identifiable, Equatable {
        let mission: Mission
        let start: Date
        let end: Date
        var id: String { mission.id }
    }

    struct TimelineSnapshot: Equatable {
        let scheduled: [TimelineItem]
        let unscheduled: [Mission]
        let invalidRanges: [Mission]
        let start: Date?
        let end: Date?
    }

    /// Calendar projection for Plan. Explicit planned ranges win; a lone start,
    /// lone end, or due date is a one-day marker. Estimates without dates stay
    /// in the unscheduled tray because assigning them a date would fabricate a
    /// commitment. Invalid or reversed ranges remain separately visible.
    static func timelineSnapshot(_ missions: [Mission]) -> TimelineSnapshot {
        var scheduled: [TimelineItem] = []
        var unscheduled: [Mission] = []
        var invalid: [Mission] = []

        for mission in missions {
            let hasPlanDate = mission.plannedStart != nil || mission.plannedEnd != nil
            let startRaw = mission.plannedStart ?? mission.plannedEnd ?? mission.due
            let endRaw = mission.plannedEnd ?? mission.plannedStart ?? mission.due
            guard let startRaw, let endRaw else {
                unscheduled.append(mission)
                continue
            }
            guard let start = planDay(startRaw), let end = planDay(endRaw), start <= end else {
                if hasPlanDate || mission.due != nil { invalid.append(mission) }
                else { unscheduled.append(mission) }
                continue
            }
            scheduled.append(TimelineItem(mission: mission, start: start, end: end))
        }

        scheduled.sort {
            if $0.start != $1.start { return $0.start < $1.start }
            if $0.end != $1.end { return $0.end < $1.end }
            let projectOrder = $0.mission.project.localizedCaseInsensitiveCompare($1.mission.project)
            if projectOrder != .orderedSame { return projectOrder == .orderedAscending }
            return $0.mission.index < $1.mission.index
        }
        unscheduled.sort { ($0.priority ?? Int.max, $0.project, $0.index)
            < ($1.priority ?? Int.max, $1.project, $1.index) }
        invalid.sort { ($0.project, $0.index) < ($1.project, $1.index) }
        return TimelineSnapshot(
            scheduled: scheduled,
            unscheduled: unscheduled,
            invalidRanges: invalid,
            start: scheduled.map(\.start).min(),
            end: scheduled.map(\.end).max())
    }

    private static func planDay(_ raw: String) -> Date? {
        let parts = raw.split(separator: "-", omittingEmptySubsequences: false)
        guard parts.count == 3,
              let year = Int(parts[0]), let month = Int(parts[1]), let day = Int(parts[2])
        else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        let components = DateComponents(calendar: calendar, timeZone: calendar.timeZone,
                                        year: year, month: month, day: day)
        guard let date = calendar.date(from: components) else { return nil }
        let roundTrip = calendar.dateComponents([.year, .month, .day], from: date)
        guard roundTrip.year == year, roundTrip.month == month, roundTrip.day == day else { return nil }
        return date
    }

    struct SearchHit: Identifiable, Equatable {
        enum Kind: String { case mission, campaign }
        let kind: Kind
        let project: String
        let index: Int
        let title: String
        let status: String
        let detail: String?
        var missionID: String? = nil
        var campaignID: String? = nil

        var id: String {
            "\(project)\t\(kind.rawValue)\t\(missionID ?? campaignID ?? String(index))"
        }
        var address: String { kind == .mission ? "#\(index)" : "C\(index)" }
        var roadmapRef: TranscriptDoc.RoadmapRef {
            kind == .mission
                ? TranscriptDoc.RoadmapRef(mission: missionID == nil ? index : nil, missionID: missionID)
                : TranscriptDoc.RoadmapRef(campaign: index)
        }
    }

    private struct Envelope: Decodable {
        let missions: [Mission]
        let campaigns: [Campaign]?
        let sourceErrors: [String: String]?

        enum CodingKeys: String, CodingKey {
            case missions, campaigns
            case sourceErrors = "source_errors"
            case legacyCards = "cards", legacyCampaigns = "milestones"
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            missions = try c.decodeIfPresent([Mission].self, forKey: .missions)
                ?? c.decodeIfPresent([Mission].self, forKey: .legacyCards) ?? []
            campaigns = try c.decodeIfPresent([Campaign].self, forKey: .campaigns)
                ?? c.decodeIfPresent([Campaign].self, forKey: .legacyCampaigns)
            sourceErrors = try c.decodeIfPresent([String: String].self, forKey: .sourceErrors)
        }
    }

    private struct PlanEnvelope: Decodable {
        let missions: [Mission]
        let campaigns: [Campaign]
        let committed: [PlanCommitment]
        let needsYou: [PlanNeedsYou]
        let usage: PlanUsage?
        let resourceCapacity: [ResourceCapacityRow]
        let sourceMS: [String: Int]
        let sourceErrors: [String: String]?
        let activeNow: [ActiveNowItem]
        let missionLastRun: [String: String]

        enum CodingKeys: String, CodingKey {
            case activeNow = "active_now", missionLastRun = "mission_last_run"
            case missions, campaigns, committed, usage
            case resourceCapacity = "resource_capacity"
            case legacyMissions = "phases", legacyCampaigns = "milestones"
            case needsYou = "needs_you"
            case sourceMS = "source_ms"
            case sourceErrors = "source_errors"
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            missions = try c.decodeIfPresent([Mission].self, forKey: .missions)
                ?? c.decodeIfPresent([Mission].self, forKey: .legacyMissions) ?? []
            campaigns = try c.decodeIfPresent([Campaign].self, forKey: .campaigns)
                ?? c.decodeIfPresent([Campaign].self, forKey: .legacyCampaigns) ?? []
            committed = try c.decode([PlanCommitment].self, forKey: .committed)
            needsYou = try c.decode([PlanNeedsYou].self, forKey: .needsYou)
            usage = try c.decodeIfPresent(PlanUsage.self, forKey: .usage)
            resourceCapacity = try c.decodeIfPresent(
                [ResourceCapacityRow].self, forKey: .resourceCapacity) ?? []
            sourceMS = try c.decode([String: Int].self, forKey: .sourceMS)
            sourceErrors = try c.decodeIfPresent([String: String].self, forKey: .sourceErrors)
            // Tolerant: a malformed or missing block must not blank Plan.
            activeNow = (try? c.decodeIfPresent([ActiveNowItem].self, forKey: .activeNow)) ?? []
            missionLastRun = (try? c.decodeIfPresent([String: String].self, forKey: .missionLastRun)) ?? [:]
        }
    }

    // Plan only needs the count here. The inbox owns the full item contract;
    // decoding an empty marker keeps this transport insulated from additions.
    private struct PlanNeedsYou: Decodable {}

    private struct PlanUsage: Decodable {
        let rows: [CapacityRow]

        private enum CodingKeys: String, CodingKey { case rows }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            rows = try c.decodeIfPresent([CapacityRow].self, forKey: .rows) ?? []
        }
    }

    // The single-project `roadmap <p> --json` shape ({project, missions:[...]}),
    // reusing RoadmapView's RoadmapMission/RoadmapTask decode types. The board
    // JSON carries only tasks_done/tasks_total counts, so the checklist detail
    // (title + done per task) comes from here.
    private struct MissionsEnvelope: Decodable {
        let missions: [RoadmapMission]

        enum CodingKeys: String, CodingKey { case missions, legacyMissions = "phases" }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            missions = try c.decodeIfPresent([RoadmapMission].self, forKey: .missions)
                ?? c.decodeIfPresent([RoadmapMission].self, forKey: .legacyMissions) ?? []
        }
    }

    // The columns, in backlog->done reading order.
    static let columns = ["later", "next", "now", "done"]

    // "No theater" label for a card whose own Campaign is unset or declares
    // no theater (owner decision 5, docs/design-operation-runner.md; shipped
    // `op plan --theater`, commit 020821481). A card is NEVER silently
    // dropped from a grouped view just because it has no theater.
    static let noTheaterLabel = "No theater"

    /// One theater's slice of a grouped board, the result shape
    /// `groupedByTheater` below returns. A named Identifiable type rather
    /// than a bare tuple -- SwiftUI's `ForEach` needs a real KeyPath for
    /// `id:`, which an ad-hoc tuple label does not reliably provide.
    struct TheaterGroup: Identifiable {
        let label: String
        let cards: [Mission]
        var id: String { label }
    }

    /// Every distinct, non-empty theater any of the given cards declares,
    /// sorted case-insensitively -- the Plan board rail's "THEATERS" filter
    /// list. Pure, like `groupedByTheater` below.
    static func knownTheaters(_ cards: [Mission]) -> [String] {
        // Case-folded like Go's registry.KnownTheaters: "Web" and "web" are
        // one theater (first-seen casing kept), not two rail entries.
        var seen: [String: String] = [:]
        for t in cards.compactMap({ $0.theater }) where !theaterKey(t).isEmpty {
            let key = theaterKey(t)
            if seen[key] == nil { seen[key] = t }
        }
        return seen.values.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    /// Case-insensitive theater identity, matching the Go side's folding.
    static func theaterKey(_ t: String) -> String {
        t.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }
    static func sameTheater(_ a: String?, _ b: String?) -> Bool {
        guard let a, let b else { return false }
        return theaterKey(a) == theaterKey(b)
    }

    /// Groups the given cards (already scope/search-filtered by the caller)
    /// under their theater, themed groups sorted alphabetically with "No
    /// theater" always last -- so turning Table's "group by theater" mode on
    /// doesn't reorder the themed groups a user is scanning every time an
    /// untouched card's theater changes. Pure, like `cards(_:in:matching:)`
    /// above, so the grouping/ordering is testable without rendering a View.
    static func groupedByTheater(_ cards: [Mission]) -> [TheaterGroup] {
        var byTheater: [String: [Mission]] = [:]
        var firstLabel: [String: String] = [:]
        for c in cards {
            let raw = (c.theater.map { !theaterKey($0).isEmpty } ?? false) ? c.theater! : noTheaterLabel
            // Fold case so "Web" and "web" share one group (first-seen label).
            let label = raw == noTheaterLabel ? raw : (firstLabel[theaterKey(raw)] ?? raw)
            firstLabel[theaterKey(raw)] = label
            byTheater[label, default: []].append(c)
        }
        let themed = byTheater.keys.filter { $0 != noTheaterLabel }
            .sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
        var ordered = themed
        if byTheater[noTheaterLabel] != nil { ordered.append(noTheaterLabel) }
        return ordered.map { TheaterGroup(label: $0, cards: byTheater[$0] ?? []) }
    }

    // A fleet board can contain thousands of missions. Keep each project's most
    // recently added work first, and make the address users cite in chat
    // ("#455") searchable alongside its project, title, status, and note.
    // This stays pure so discoverability does not depend on SwiftUI rendering.
    static func cards(_ cards: [Mission], in status: String, matching query: String) -> [Mission] {
        HarnessPhase.time("cards(in:matching:)") { cardsUntimed(cards, in: status, matching: query) }
    }
    private static func cardsUntimed(_ cards: [Mission], in status: String, matching query: String) -> [Mission] {
        let terms = query
            .split(whereSeparator: { $0.isWhitespace })
            .map { String($0) }
        let matched = cards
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
        return sortedByProjectThenNewest(matched)
    }

    /// Project order (locale-aware, case-insensitive), then the newest Mission first. The locale
    /// compare runs once per DISTINCT project, never per card pair: sorting ~1,000 Missions with
    /// the compare inside the comparator made ~10k ICU compares per column, a measurable part of
    /// the Plan mount (Mission m-aa38f554). Projects that compare equal share a rank, so the
    /// order is the same one the per-pair compare gave.
    static func sortedByProjectThenNewest(
        _ cards: [Mission],
        compare: (String, String) -> ComparisonResult = { $0.localizedCaseInsensitiveCompare($1) }
    ) -> [Mission] {
        let distinct = Array(Set(cards.map(\.project))).sorted { compare($0, $1) == .orderedAscending }
        var rank: [String: Int] = [:]
        var current = 0
        for (i, project) in distinct.enumerated() {
            if i > 0, compare(distinct[i - 1], project) != .orderedSame { current += 1 }
            rank[project] = current
        }
        return cards.sorted { lhs, rhs in
            let l = rank[lhs.project] ?? 0, r = rank[rhs.project] ?? 0
            if l == r { return lhs.index > rhs.index }
            return l < r
        }
    }

    /// Ranked jump targets for the board's search field. Search is deliberately
    /// all-terms: "Commandem M2" narrows an address that exists in many
    /// projects, while an exact address or title ranks ahead of prose matches.
    static func search(cards: [Mission], campaigns: [Campaign], query: String) -> [SearchHit] {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let terms = trimmed.split(whereSeparator: { $0.isWhitespace }).map(String.init)
        guard !terms.isEmpty else { return [] }

        var hits = cards.map {
            SearchHit(kind: .mission, project: $0.project, index: $0.index,
                      title: $0.title, status: $0.status, detail: $0.note,
                      missionID: $0.missionID)
        }
        hits += campaigns.map {
            SearchHit(kind: .campaign, project: $0.project, index: $0.index,
                      title: $0.title, status: $0.status, detail: $0.why,
                      campaignID: $0.campaignID)
        }
        func matches(_ hit: SearchHit) -> Bool {
            let haystack = [
                hit.project, hit.address, String(hit.index), hit.title,
                hit.status, hit.detail ?? "",
                hit.kind == .mission ? "Mission" : "Campaign",
                hit.kind == .campaign ? "M\(hit.index)" : ""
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
            if $0.kind != $1.kind { return $0.kind == .campaign }
            return $0.index > $1.index
        }
    }

    static func commentProjects(missions: [Mission], campaigns: [Campaign]) -> Set<String> {
        Set(missions.map(\.project)).union(campaigns.map(\.project))
    }

    // Instrumentation seam only: production defaults preserve existing loaders.
    // Per-invocation values keep overlapping fixture replies independently bound.
    struct RefreshPublication: Equatable {
        let canonicalIDs: [String]
        let displayedIDs: [String]
        let campaignIDs: [String]
        let selectedID: String?
        let loading: Bool
        let loadError: String?
        let needsYouCount: Int
        let sourceErrors: [String: String]
        let commentCounts: [String: [String: Int]]
        // Read-only state witness: no production IO or alternate publication path.
        var scopedIDs: [String] = []
        var committedRefs: [String] = []
        var contextState: String = "unobserved"
        var capacityRows: [CapacityRow] = []
        var taskDetails: [String: [RoadmapTask]] = [:]
        var visibleCommentCounts: [String: [String: Int]] = [:]
        var commentStates: [String: String] = [:]
        var taskDetailsPending = false
        var taskDetailsUnavailable = false
    }
    struct RefreshPorts: Sendable {
        let board: @MainActor @Sendable (String?) async -> Snapshot?
        let plan: @MainActor @Sendable (String?) async -> PlanSnapshot?
        let tasks: @MainActor @Sendable (String?, String) async -> [Int: [RoadmapTask]]
        let counts: @MainActor @Sendable (String?, String) async -> LocalCommentCountIndex?
        var publish: (@MainActor @Sendable (RefreshPublication) -> Void)? = nil
        @MainActor static var production: RefreshPorts {
            RefreshPorts(board: { await loadSnapshotIfAvailable(commandemPath: $0) },
                         plan: { await loadPlanSnapshot(commandemPath: $0) },
                         tasks: { await loadTasks(commandemPath: $0, project: $1) },
                         counts: { await LocalCommentCountIndex.load(commandemPath: $0, project: $1) })
        }
    }
    @MainActor struct RefreshFixture {
        let makePorts: () -> RefreshPorts
        let run: (@escaping @MainActor () async -> Void) async -> Void
        var initialMode = "Table"
        var initialScope = "all"
    }

    static func loadSnapshotIfAvailable(commandemPath: String?) async -> Snapshot? {
        let r = await FleetRoadmapRead.capture(commandemPath: commandemPath, board: true)
        // `roadmap --board --json` exits 1 when ANY one project's manifest cannot
        // be read, yet still prints the full valid payload (design-review 13
        // section 3). A decodable payload is data whatever the exit code; only
        // "nothing decodable" is a failed read. The skipped project is reported
        // through Plan's `source_errors` (the quiet footer line).
        guard let data = r.output.data(using: .utf8), !data.isEmpty,
              var snap = decodeSnapshotForTest(data) else { return nil }
        snap.partial = !r.ok
        MissionNameIndex.updateMissions(snap.missions)   // off the render path
        return snap
    }

    // Exposed for tests: decode the same Envelope loadSnapshotIfAvailable
    // feeds, without a live CLI call. Named "ForTest" because production
    // code reaches it only through loadSnapshotIfAvailable above (mirrors
    // decodePlanSnapshot's split below).
    static func decodeSnapshotForTest(_ data: Data) -> Snapshot? {
        guard let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return nil }
        return Snapshot(missions: env.missions, campaigns: env.campaigns ?? [], sourceErrors: env.sourceErrors ?? [:])
    }

    static func loadSnapshot(commandemPath: String?) async -> Snapshot {
        await loadSnapshotIfAvailable(commandemPath: commandemPath)
            ?? Snapshot(missions: [], campaigns: [])
    }

    static func loadPlanSnapshot(commandemPath: String?) async -> PlanSnapshot? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["plan", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return decodePlanSnapshot(data)
    }

    static func decodePlanSnapshot(_ data: Data) -> PlanSnapshot? {
        guard let env = try? JSONDecoder().decode(PlanEnvelope.self, from: data) else { return nil }
        return PlanSnapshot(missions: env.missions, campaigns: env.campaigns,
                            committed: env.committed,
                            needsYouCount: env.needsYou.count,
                            capacity: env.usage?.rows ?? [],
                            resourceCapacity: env.resourceCapacity,
                            sourceMS: env.sourceMS,
                            sourceErrors: env.sourceErrors ?? [:],
                            activeNow: env.activeNow, missionLastRun: env.missionLastRun)
    }

    static func load(commandemPath: String?) async -> [Mission] {
        await loadSnapshot(commandemPath: commandemPath).missions
    }

    // Pure optimistic projections shared by the Plan UI and its tests. The
    // canonical writer still decides whether the mutation commits; callers
    // retain the prior value and restore it if the command fails.
    static func replacingStatus(in missions: [Mission], id: String,
                                with status: String) -> [Mission] {
        missions.map { mission in
            guard mission.id == id else { return mission }
            return Mission(project: mission.project, workingDir: mission.workingDir,
                           missionID: mission.missionID, index: mission.index,
                           title: mission.title, status: status,
                           note: mission.note, issue: mission.issue,
                           tasksDone: mission.tasksDone, tasksTotal: mission.tasksTotal,
                           due: mission.due, priority: mission.priority,
                           estimate: mission.estimate, plannedStart: mission.plannedStart,
                           plannedEnd: mission.plannedEnd, dependsOn: mission.dependsOn,
                           dependencyIssues: mission.dependencyIssues,
                           lastComment: mission.lastComment,
                           lastCommentAt: mission.lastCommentAt,
                           localCommentCount: mission.localCommentCount)
        }
    }

    static func replacingCommitment(in refs: Set<String>, ref: String,
                                    committed: Bool) -> Set<String> {
        var next = refs
        if committed { next.insert(ref) } else { next.remove(ref) }
        return next
    }

    // move rewrites a card's mission status (the drag-to-restatus action).
    @discardableResult
    static func move(commandemPath: String?, card: Mission, to status: String) async -> Bool {
        if status == "done", !(await MissionDoneEvidence.allow(commandemPath: commandemPath,
            project: card.project, missionID: card.missionID)) { return false }
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            MissionDoneEvidence.guarded(["roadmap", card.project, "--set", String(card.index), "--status", status], missionID: card.missionID))
        return r.ok
    }

    // loadTasks fetches one project's per-mission checklists, keyed by the same
    // 1-based mission index the board cards carry -- so `tasks[card.index]` is
    // card's checklist. Missions without tasks are omitted.
    static func loadTasks(commandemPath: String?, project: String) async -> [Int: [RoadmapTask]] {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["roadmap", project, "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(MissionsEnvelope.self, from: data)
        else { return [:] }
        MissionNameIndex.updateTasks(project: project, missions: env.missions)
        var out: [Int: [RoadmapTask]] = [:]
        for (i, mission) in env.missions.enumerated() {
            if let tasks = mission.tasks, !tasks.isEmpty { out[i + 1] = tasks }
        }
        return out
    }

    // toggleTask flips one checklist item (1-based task index) on a card's
    // mission -- the card checkbox action.
    @discardableResult
    static func toggleTask(commandemPath: String?, card: Mission, task: Int) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, "--set", String(card.index), "--toggle-task", String(task)])
        return r.ok
    }

    // parseCardID recovers (project, index) from a Mission.id for a drop payload.
    static func parseID(_ id: String) -> (project: String, index: Int)? {
        let parts = id.split(separator: "\t", maxSplits: 1)
        guard parts.count == 2, let idx = Int(parts[1]) else { return nil }
        return (String(parts[0]), idx)
    }

    // promote creates a GitHub issue from a mission (via `roadmap --promote`, the
    // dialog is the confirmation so it passes --yes) and returns ok.
    @discardableResult
    static func promote(commandemPath: String?, card: Mission) async -> Bool {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, "--promote", String(card.index), "--yes"])
        return r.ok
    }

    // togglePin pins/unpins a Mission card -- owner view state (docs/
    // design-roadmap-pin-sort.md), never a commandem.toml write, so unlike
    // every other mutation here it needs no scenario-mode detour and no
    // planning-revision bump.
    @discardableResult
    static func togglePin(commandemPath: String?, card: Mission) async -> Bool {
        let flag = (card.pinned ?? false) ? "--unpin" : "--pin"
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["roadmap", card.project, flag, String(card.index)])
        return r.ok
    }
}
