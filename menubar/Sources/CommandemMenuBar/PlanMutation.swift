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
    case commitment(Bool)        // true = commit to this Week

    var field: String {
        switch self {
        case .title: return "title"
        case .status: return "status"
        case .due: return "due"
        case .supports: return "supporting Campaign"
        case .commitment: return "Week commitment"
        }
    }

    // argv builds the command for a mission resolved to 1-based `index` at
    // EXECUTION time. The Week ref is derived from the SAME resolved index, in
    // the `Project#N` form the Plan's committed set already uses.
    func argv(project: String, index: Int) -> [String] {
        let ref = PlanMutation.weekRef(project: project, index: index)
        let set = ["roadmap", project, "--set", String(index)]
        switch self {
        case .title(let t): return set + ["--title", t]
        case .status(let s): return set + ["--status", s]
        case .due(let d): return set + ["--due", d ?? ""]
        case .supports(let c): return set + ["--supports", c ?? ""]
        case .commitment(let c): return ["week", c ? "--commit" : "--uncommit", ref, "--json"]
        }
    }

    static func weekRef(project: String, index: Int) -> String { "\(project)#\(index)" }

    // isValid rejects a malformed due date before anything is projected.
    var isValid: Bool {
        if case .due(let d?) = self {
            return d.range(of: #"^\d{4}-\d{2}-\d{2}$"#, options: .regularExpression) != nil
        }
        if case .title(let t) = self { return !t.trimmingCharacters(in: .whitespaces).isEmpty }
        return true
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
        case .commitment(let c):
            next.committed = CommandemRoadmapBoard.replacingCommitment(
                in: state.committed, ref: PlanMutation.weekRef(project: m.project, index: m.index), committed: c)
        }
        return next
    }
}

extension CommandemRoadmapBoard.Mission {
    func replacing(title: String? = nil, status: String? = nil,
                   due: String?? = nil) -> Self {
        CommandemRoadmapBoard.Mission(
            project: project, workingDir: workingDir, missionID: missionID, index: index,
            title: title ?? self.title, status: status ?? self.status, note: note,
            issue: issue, tasksDone: tasksDone, tasksTotal: tasksTotal,
            due: due ?? self.due, gateID: gateID, gateReadiness: gateReadiness,
            lastComment: lastComment, lastCommentAt: lastCommentAt)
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
    private var tails: [String: Task<Void, Never>] = [:]

    init(state: PlanState, run: @escaping Runner, resolveIndex: @escaping Resolver) {
        self.state = state
        self.run = run
        self.resolveIndex = resolveIndex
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
        let key = mission.id
        let prior = state
        state = mutation.apply(to: state, missionKey: key)
        let optimistic = state

        let previous = tails[project]
        var outcome: PlanMutationError?
        let task = Task { @MainActor [run, resolveIndex] in
            await previous?.value
            var index = mission.index
            if let id = mission.missionID {
                guard let now = await resolveIndex(project, id) else {
                    outcome = PlanMutationError(
                        project: project, field: mutation.field,
                        command: mutation.argv(project: project, index: mission.index),
                        stderr: "mission \(id) no longer resolves; refusing to retarget")
                    return
                }
                index = now
            }
            let argv = mutation.argv(project: project, index: index)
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
            // Restore ONLY this mutation's effect: if nothing else changed state
            // since, take the whole prior value; otherwise revert the one field.
            state = state == optimistic ? prior : Self.revert(mutation, key: key, prior: prior, into: state)
        }
        return outcome
    }

    private static func revert(_ m: PlanMutation, key: String, prior: PlanState,
                               into current: PlanState) -> PlanState {
        var next = current
        if case .commitment = m {
            if let old = prior.missions.first(where: { $0.id == key }) {
                let ref = PlanMutation.weekRef(project: old.project, index: old.index)
                next.committed = CommandemRoadmapBoard.replacingCommitment(
                        in: current.committed, ref: ref, committed: prior.committed.contains(ref))
            }
            return next
        }
        if let old = prior.missions.first(where: { $0.id == key }),
           let i = next.missions.firstIndex(where: { $0.id == key }) {
            switch m {
            case .title: next.missions[i] = next.missions[i].replacing(title: old.title)
            case .status: next.missions[i] = next.missions[i].replacing(status: old.status)
            case .due: next.missions[i] = next.missions[i].replacing(due: .some(old.due))
            default: break
            }
        }
        return next
    }

    // liveRunner / liveResolver bind the mutator to the real CLI.
    static func liveRunner(commandemPath: String?) -> Runner {
        { argv in await CommandemExec.capture(commandemPath: commandemPath, argv, timeout: 35) }
    }

    static func liveResolver(commandemPath: String?) -> Resolver {
        { project, id in
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["roadmap", project, "--json"])
            guard r.ok, let data = r.output.data(using: .utf8),
                  let env = try? JSONDecoder().decode(IDEnvelope.self, from: data) else { return nil }
            return env.missions.firstIndex(where: { $0.id == id }).map { $0 + 1 }
        }
    }

    private struct IDEnvelope: Decodable {
        struct M: Decodable { let id: String? }
        let missions: [M]
    }
}
