import Foundation

// PlanMutation is the ONE typed edit vocabulary for the Plan workspace
// (design-521 "Editing and safety", first slice item 3). Before it, every Plan
// edit was an ad hoc argv at its call site, each with its own rollback story.
// Each case maps to exactly one existing CLI argv -- nothing here invents a
// verb: roadmap edits go through `commandem roadmap <p> --set N ...`, Week
// commitment through `commandem week --commit|--uncommit <ref> --json`.
enum PlanMutation: Equatable {
    case title(String)
    case status(String)          // done | now | next | later (horizon)
    case due(String?)            // YYYY-MM-DD, or nil to clear
    case supports(String?)       // Campaign ref, or nil to clear
    case priority(Int?)          // shared rank, or nil to clear
    case estimate(String?)       // XS | S | M | L | XL, or nil to clear
    case plannedStart(String?)   // YYYY-MM-DD, or nil to clear
    case plannedEnd(String?)     // YYYY-MM-DD, or nil to clear
    case dependencies([String])  // durable Project@m-xxxxxxxx refs
    case commitment(Bool)        // true = commit to this Week

    var field: String {
        switch self {
        case .title: return "title"
        case .status: return "status"
        case .due: return "due"
        case .supports: return "supporting Campaign"
        case .priority: return "priority"
        case .estimate: return "estimate"
        case .plannedStart: return "planned start"
        case .plannedEnd: return "planned end"
        case .dependencies: return "dependencies"
        case .commitment: return "Week commitment"
        }
    }

    // argv builds the command for a mission resolved to its 1-based manifest
    // `index` at EXECUTION time. The Week commitment needs no index at all:
    // `week --commit` accepts the durable `<project>@m-xxxxxxxx` ref directly.
    func argv(project: String, index: Int, missionID: String) -> [String] {
        let set = ["roadmap", project, "--set", String(index)]
        switch self {
        case .title(let t): return set + ["--title", t]
        case .status(let s): return set + ["--status", s]
        case .due(let d): return set + ["--due", d ?? ""]
        case .supports(let c): return set + ["--supports", c ?? ""]
        case .priority(let p): return set + ["--priority", p.map(String.init) ?? ""]
        case .estimate(let e): return set + ["--estimate", e ?? ""]
        case .plannedStart(let d): return set + ["--planned-start", d ?? ""]
        case .plannedEnd(let d): return set + ["--planned-end", d ?? ""]
        case .dependencies(let refs): return set + ["--depends-on", refs.joined(separator: ",")]
        case .commitment(let c):
            return CommandemWeek.mutationArgs(ref: "\(project)@\(missionID)", committed: !c)
        }
    }

    // needsIndex: only the `roadmap --set N` writes need the id -> index lookup.
    var needsIndex: Bool {
        if case .commitment = self { return false }
        return true
    }

    static func weekRef(project: String, index: Int) -> String { "\(project)#\(index)" }

    // isValid rejects a malformed due date before anything is projected.
    var isValid: Bool {
        switch self {
        case .due(let d?), .plannedStart(let d?), .plannedEnd(let d?):
            return d.range(of: #"^\d{4}-\d{2}-\d{2}$"#, options: .regularExpression) != nil
        case .estimate(let e?):
            return ["XS", "S", "M", "L", "XL"].contains(e.uppercased())
        case .dependencies(let refs):
            return refs.allSatisfy { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
        default:
            break
        }
        if case .title(let t) = self { return !t.trimmingCharacters(in: .whitespaces).isEmpty }
        return true
    }
}

enum PlanDependencyInput {
    static func refs(from text: String) -> [String] {
        text.split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
    }
}

// PlanState is the slice of Plan state a mutation can touch optimistically.
struct PlanState: Equatable {
    var missions: [CommandemRoadmapBoard.Mission]
    var committed: Set<String>
}

extension PlanMutation {
    // apply is the pure optimistic projection. Fields the board read model does
    // not carry (the supporting Campaign) project as a no-op; the write still
    // runs and the refresh after it shows the canonical value.
    func apply(to state: PlanState, missionKey: String) -> PlanState {
        var next = state
        guard let i = state.missions.firstIndex(where: { $0.id == missionKey }) else { return state }
        let m = state.missions[i]
        switch self {
        case .title(let t): next.missions[i] = m.replacing(title: t)
        case .status(let s): next.missions[i] = m.replacing(status: s)
        case .due(let d): next.missions[i] = m.replacing(due: .some(d))
        case .supports: break
        case .priority(let p): next.missions[i] = m.replacing(priority: .some(p))
        case .estimate(let e): next.missions[i] = m.replacing(estimate: .some(e?.uppercased()))
        case .plannedStart(let d): next.missions[i] = m.replacing(plannedStart: .some(d))
        case .plannedEnd(let d): next.missions[i] = m.replacing(plannedEnd: .some(d))
        case .dependencies(let refs): next.missions[i] = m.replacing(dependsOn: refs)
        case .commitment(let c):
            next.committed = CommandemRoadmapBoard.replacingCommitment(
                in: state.committed, ref: PlanMutation.weekRef(project: m.project, index: m.index), committed: c)
        }
        return next
    }
}

extension CommandemRoadmapBoard.Mission {
    func replacing(title: String? = nil, status: String? = nil,
                   due: String?? = nil, priority: Int?? = nil,
                   estimate: String?? = nil, plannedStart: String?? = nil,
                   plannedEnd: String?? = nil, dependsOn: [String]? = nil) -> Self {
        CommandemRoadmapBoard.Mission(
            project: project, workingDir: workingDir, missionID: missionID, index: index,
            title: title ?? self.title, status: status ?? self.status, note: note,
            issue: issue, tasksDone: tasksDone, tasksTotal: tasksTotal,
            due: due ?? self.due, priority: priority ?? self.priority,
            estimate: estimate ?? self.estimate, plannedStart: plannedStart ?? self.plannedStart,
            plannedEnd: plannedEnd ?? self.plannedEnd, dependsOn: dependsOn ?? self.dependsOn,
            dependencyIssues: dependencyIssues, gateID: gateID, gateReadiness: gateReadiness,
            lastComment: lastComment, lastCommentAt: lastCommentAt,
            localCommentCount: localCommentCount, step: step, pinned: pinned,
            theater: theater, campaign: campaign, campaignDue: campaignDue)
    }
}

struct PlanMutationError: Error, Equatable {
    let project: String
    let field: String
    let command: [String]
    let stderr: String

    // message is the causal error design-521 requires: project, field, the
    // exact command, and the CLI's own failure text.
    var message: String {
        let cmd = (["commandem"] + command).joined(separator: " ")
        let why = stderr.isEmpty ? "no error output" : stderr
        return "\(project): \(field) update failed; `\(cmd)` said: \(why). The previous value was restored."
    }
}

// PlanMutator applies a mutation optimistically, writes it through an injected
// runner, and rolls back on failure. Writes to the SAME project run strictly in
// submission order (the roadmap writer rewrites one commandem.toml, so two
// concurrent `--set` calls on it would race); different projects run
// concurrently. The mission's index is resolved from its durable id at
// execution time, so a reorder between the optimistic apply and the write can
// never edit the wrong Mission -- an id that no longer resolves fails loudly.
@MainActor
final class PlanMutator {
    typealias Runner = @Sendable ([String]) async -> CommandemExec.Result
    // resolveIndex maps (project, durable mission id) -> current 1-based index.
    typealias Resolver = @Sendable (String, String) async -> Int?

    // onStateChange fires on every optimistic apply and every rollback, so a
    // view can mirror the projection without polling.
    var onStateChange: ((PlanState) -> Void)?
    private(set) var state: PlanState { didSet { if state != oldValue { onStateChange?(state) } } }
    private let run: Runner
    private let resolveIndex: Resolver
    private let admitDone: @MainActor (String, String) async -> Bool
    private var tails: [String: Task<Void, Never>] = [:]

    init(state: PlanState, run: @escaping Runner, resolveIndex: @escaping Resolver,
         admitDone: @escaping @MainActor (String, String) async -> Bool = { _, _ in true }) {
        self.state = state
        self.run = run
        self.resolveIndex = resolveIndex
        self.admitDone = admitDone
    }

    func replaceState(_ s: PlanState) { state = s }

    // submit returns nil on success, else the causal error (state already
    // restored). The optimistic projection is visible in `state` immediately.
    @discardableResult
    func submit(_ mutation: PlanMutation, to mission: CommandemRoadmapBoard.Mission) async -> PlanMutationError? {
        let project = mission.project
        guard mutation.isValid else {
            return PlanMutationError(project: project, field: mutation.field, command: [],
                                     stderr: "invalid value")
        }
        // A Mission without a durable id cannot be targeted safely: its index is
        // a click-time position that a reorder silently invalidates. Fail
        // visibly rather than fall back to it.
        guard let id = mission.missionID, !id.isEmpty else {
            return PlanMutationError(
                project: project, field: mutation.field, command: [],
                stderr: "Mission \"\(mission.title)\" has no durable id (m-xxxxxxxx) yet; "
                    + "refusing to write by position. Rewrite the manifest with a current commandem to assign ids")
        }
        if mutation == .status("done"), !(await admitDone(project, id)) {
            return PlanMutationError(project: project, field: mutation.field, command: [],
                                     stderr: "Cancelled; Mission status was not changed")
        }
        let key = mission.id
        let prior = state
        state = mutation.apply(to: state, missionKey: key)
        let optimistic = state

        let previous = tails[project]
        var outcome: PlanMutationError?
        let task = Task { @MainActor [run, resolveIndex] in
            await previous?.value
            var index = 0
            if mutation.needsIndex {
                guard let now = await resolveIndex(project, id) else {
                    outcome = PlanMutationError(
                        project: project, field: mutation.field,
                        command: mutation.argv(project: project, index: mission.index, missionID: id),
                        stderr: "mission \(id) no longer resolves; refusing to retarget")
                    return
                }
                index = now
            }
            let argv = MissionDoneEvidence.guarded(mutation.argv(project: project, index: index, missionID: id), missionID: id)
            let r = await run(argv)
            if !r.ok {
                outcome = PlanMutationError(project: project, field: mutation.field,
                                            command: argv, stderr: r.stderr)
            }
        }
        tails[project] = task
        await task.value
        if tails[project] == task { tails[project] = nil }
        if outcome != nil {
            // Compare-and-restore: revert the field ONLY if it still holds this
            // mutation's optimistic value. A newer edit to the same field (made
            // while this write was queued or in flight) wins; the failure is
            // still reported.
            state = Self.revert(mutation, key: key, prior: prior, optimistic: optimistic, into: state)
        }
        return outcome
    }

    static func revert(_ m: PlanMutation, key: String, prior: PlanState, optimistic: PlanState,
                       into current: PlanState) -> PlanState {
        var next = current
        guard let old = prior.missions.first(where: { $0.id == key }),
              let mine = optimistic.missions.first(where: { $0.id == key }) else { return current }
        if case .commitment = m {
            let ref = PlanMutation.weekRef(project: old.project, index: old.index)
            let was = prior.committed.contains(ref)
            if current.committed.contains(ref) == optimistic.committed.contains(ref) {
                next.committed = CommandemRoadmapBoard.replacingCommitment(
                    in: current.committed, ref: ref, committed: was)
            }
            return next
        }
        guard let i = next.missions.firstIndex(where: { $0.id == key }) else { return current }
        let cur = next.missions[i]
        switch m {
        case .title where cur.title == mine.title:
            next.missions[i] = cur.replacing(title: old.title)
        case .status where cur.status == mine.status:
            next.missions[i] = cur.replacing(status: old.status)
        case .due where cur.due == mine.due:
            next.missions[i] = cur.replacing(due: .some(old.due))
        case .priority where cur.priority == mine.priority:
            next.missions[i] = cur.replacing(priority: .some(old.priority))
        case .estimate where cur.estimate == mine.estimate:
            next.missions[i] = cur.replacing(estimate: .some(old.estimate))
        case .plannedStart where cur.plannedStart == mine.plannedStart:
            next.missions[i] = cur.replacing(plannedStart: .some(old.plannedStart))
        case .plannedEnd where cur.plannedEnd == mine.plannedEnd:
            next.missions[i] = cur.replacing(plannedEnd: .some(old.plannedEnd))
        case .dependencies where cur.dependsOn == mine.dependsOn:
            next.missions[i] = cur.replacing(dependsOn: old.dependsOn)
        default: break
        }
        return next
    }

    // liveRunner / liveResolver bind the mutator to the real CLI.
    static func liveRunner(commandemPath: String?) -> Runner {
        { argv in await CommandemExec.capture(commandemPath: commandemPath, argv, timeout: 35) }
    }

    static func liveResolver(commandemPath: String?) -> Resolver {
        { project, id in
            // --sort order pins authored order so the shared/local split below
            // is positional; the index itself comes from the JSON, never from
            // array position.
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                ["roadmap", project, "--json", "--sort", "order"])
            guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
            return manifestIndex(fromRoadmapJSON: data, id: id)
        }
    }

    // manifestIndex returns the `--set N` index for a durable id: the mission's
    // own `index` field (its 1-based position in THIS project's manifest). The
    // JSON array merges a group's shared-source missions ahead of local ones and
    // honors --sort, so array position is NOT the manifest index. Shared-source
    // missions live in another project's manifest and are never writable here,
    // so only the trailing `local_mission_count` entries are eligible.
    nonisolated static func manifestIndex(fromRoadmapJSON data: Data, id: String) -> Int? {
        guard let env = try? JSONDecoder().decode(IDEnvelope.self, from: data) else { return nil }
        var eligible = env.missions[...]
        if env.shared_source != nil {
            eligible = env.missions.suffix(max(0, env.local_mission_count ?? 0))
        }
        guard let m = eligible.first(where: { $0.id == id }), let n = m.index, n >= 1 else { return nil }
        return n
    }

    private struct IDEnvelope: Decodable {
        struct M: Decodable { let id: String?; let index: Int? }
        let missions: [M]
        let shared_source: String?
        let local_mission_count: Int?
    }
}
