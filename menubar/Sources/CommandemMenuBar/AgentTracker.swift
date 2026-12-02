import SwiftUI

// Agent tracker for the project Overview: one row per agent lane (a workbench
// slot, or a live chat lane that has no slot) with its status, current task and
// last task. Mission m-8ec4342f.
//
// Sources, all existing verbs, none of them guessed:
//   slots          `workbench ls <p> --json`            name, dir, dirty, ahead, behind
//   slot lane      `squadron ls <p> --json` member       agent, model, task, status, staleness,
//                  joined to its slot by workbench_dir    last_commit, grade, chat_address
//   chat lane      the saved dashboard tracker (kind "lane"): app-owned busy/idle/awaiting
//                  state, joined to a squadron member by chat_address
// A field no source reports is shown as "not reported", never filled in.
//
// Render doctrine: this file's views read a value; the reads live in
// `AgentTrackerLoader` and run off main through the shared CLI capture helper.

// MARK: - Wire shapes (additive reads of existing verbs)

struct WorkbenchSlotJSON: Decodable, Equatable, Sendable {
    var agent: String
    var branch: String? = nil
    var dir: String? = nil
    var trunk: String? = nil
    var dirty: Bool? = nil
    var ahead: Int? = nil
    var behind: Int? = nil
    var summary: String? = nil
}

struct WorkbenchListJSON: Decodable, Equatable, Sendable { var workbenches: [WorkbenchSlotJSON] = [] }

// MARK: - Model

enum AgentSlotStatus: String, Equatable, Sendable {
    case running, waiting, idle, stale
    var label: String {
        switch self {
        case .running: return "Running"
        case .waiting: return "Waiting"
        case .idle: return "Idle"
        case .stale: return "Stale"
        }
    }
    var systemImage: String {
        switch self {
        case .running: return "bolt.circle.fill"
        case .waiting: return "hand.raised.fill"
        case .idle: return "pause.circle"
        case .stale: return "exclamationmark.triangle.fill"
        }
    }
    var tone: HomeTone {
        switch self {
        case .waiting: return .needsYou
        case .stale: return .failed
        case .running, .idle: return .neutral
        }
    }
    fileprivate var order: Int {
        switch self { case .running: return 0; case .waiting: return 1; case .stale: return 2; case .idle: return 3 }
    }
}

/// The one place the "which model" fallback text lives. Decided from state,
/// never a guessed model name: a lane that has not emitted its first init
/// event runs the agent's default model; a lane that started but reports no
/// model is honestly unknown.
enum LaneModelText {
    static let notStarted = "default model (not yet started)"
    static let unknown = "model unknown"

    static func text(model: String?, started: Bool) -> String {
        if let m = model, !m.isEmpty { return m }
        return started ? unknown : notStarted
    }
}

struct AgentTrackerRow: Equatable, Identifiable {
    let id: String
    /// Slot name (workbench pool name) or "Chat lane".
    let name: String
    let isSlot: Bool
    let agent: String
    let model: String?
    /// True once the lane has shown any sign of running (session, heartbeat,
    /// finished turn). Only picks the fallback text when `model` is nil.
    var started = true
    let status: AgentSlotStatus
    let statusNote: String?
    /// Fully formed, so the view never decides what a missing field means.
    let currentLine: String
    let lastLine: String
    var actions: [BridgeAction] = []
    /// A lane with no squadron route opens the project's chat tab.
    var opensProjectChat = false

    /// "Stale: No update for 30m"; a note that already starts with the label stands alone.
    var statusLine: String {
        guard let n = statusNote else { return status.label }
        return n.hasPrefix(status.label) ? n : status.label + ": " + n
    }
    var agentLine: String { agent + ", " + LaneModelText.text(model: model, started: started) }
}

struct AgentTracker: Equatable {
    var rows: [AgentTrackerRow]
    /// nil: the workbench list could not be read, so the slot count is unknown.
    var slotTotal: Int?
    var busy: Int
    var waiting: Int
    static let cap = 6

    var headline: String {
        guard let total = slotTotal else { return "Slots not reported" }
        return "\(busy) of \(total) \(total == 1 ? "slot" : "slots") busy"
    }
    var subline: String? {
        var parts: [String] = []
        if waiting > 0 { parts.append("\(waiting) waiting") }
        let stale = rows.filter { $0.status == .stale }.count
        if stale > 0 { parts.append("\(stale) stale") }
        return parts.isEmpty ? nil : parts.joined(separator: ", ")
    }
    func visible(expanded: Bool) -> [AgentTrackerRow] { expanded ? rows : Array(rows.prefix(Self.cap)) }
    var hiddenCount: Int { max(0, rows.count - Self.cap) }
}

enum AgentTrackerBuilder {
    static func build(workbenches: OverviewSource<[WorkbenchSlotJSON]>,
                      squadrons: OverviewSource<[SquadronJSON]>,
                      lanes: [ProjectDashboardSnapshot.TrackerRow]?,
                      chatModels: [String: String] = [:],
                      now: Date) -> OverviewSource<AgentTracker> {
        if workbenches.value == nil, squadrons.value == nil, lanes == nil {
            return .unavailable(workbenches.reason ?? squadrons.reason ?? "No lane source could be read")
        }
        let members: [(squadron: String, member: SquadronMemberJSON)] = (squadrons.value ?? [])
            .filter { $0.open != false }
            .flatMap { sq in sq.members.filter(\.isLive).map { (sq.id, $0) } }
        let laneRows = lanes ?? []
        var usedLanes = Set<String>()
        var rows: [AgentTrackerRow] = []

        for slot in workbenches.value ?? [] {
            let match = members
                .filter { $0.member.workbench_dir != nil && $0.member.workbench_dir == slot.dir }
                .max { ($0.member.heartbeat_at ?? "") < ($1.member.heartbeat_at ?? "") }
            let lane = match.flatMap { m in laneRows.first { $0.id == m.member.chat_address } }
            if let lane { usedLanes.insert(lane.id) }
            rows.append(slotRow(slot, match: match, lane: lane, chatModels: chatModels, now: now))
        }
        for lane in laneRows where lane.kind == "lane" && !usedLanes.contains(lane.id) {
            // A lane owned by a squadron member without a workbench is still a lane.
            let owner = members.first { $0.member.chat_address == lane.id }
            rows.append(laneRow(lane, owner: owner, chatModels: chatModels, now: now))
        }
        rows.sort { ($0.status.order, $0.name) < ($1.status.order, $1.name) }
        let slotRows = rows.filter(\.isSlot)
        let total: Int? = workbenches.value.map(\.count)
        return .ok(AgentTracker(rows: rows, slotTotal: total,
                                busy: slotRows.filter { $0.status == .running }.count,
                                waiting: rows.filter { $0.status == .waiting }.count))
    }

    /// First non-empty model among the sources, in order; nil when none reports one.
    private static func known(_ candidates: String?...) -> String? {
        candidates.compactMap { $0 }.first { !$0.isEmpty }
    }

    private static func provider(of slotName: String) -> String {
        let head = slotName.split(separator: "-").first.map(String.init) ?? slotName
        return head.isEmpty ? "Unknown agent" : head.prefix(1).uppercased() + head.dropFirst()
    }

    private static func clip(_ s: String, _ n: Int = 110) -> String {
        let one = s.replacingOccurrences(of: "\n", with: " ").trimmingCharacters(in: .whitespaces)
        return one.count > n ? String(one.prefix(n - 1)) + "\u{2026}" : one
    }

    private static func slotRow(_ slot: WorkbenchSlotJSON,
                                match: (squadron: String, member: SquadronMemberJSON)?,
                                lane: ProjectDashboardSnapshot.TrackerRow?,
                                chatModels: [String: String], now: Date) -> AgentTrackerRow {
        guard let (squadronID, m) = match else {
            return AgentTrackerRow(
                id: "slot:" + slot.agent, name: slot.agent, isSlot: true, agent: provider(of: slot.agent), model: nil, started: false,
                status: .idle, statusNote: "No lane reported on this slot",
                currentLine: "Not reported", lastLine: "Not reported",
                actions: slot.dir.map { _ in [] } ?? [])
        }
        var status: AgentSlotStatus
        var note: String?
        switch m.statusVocab {
        case .running: status = .running
        case .waitingBuildSlot: status = .waiting; note = "Waiting for a build slot"
        case .waitingOwner: status = .waiting; note = "Waiting on you"
        case .blocked: status = .waiting; note = "Blocked" + (m.blocked_reason.map { ": " + clip($0, 60) } ?? "")
        case .done, .stopped: status = .idle
        }
        if let lane, lane.appOwnedState == true {
            switch lane.state {
            case "busy": status = .running; note = nil
            case "awaiting-approval": status = .waiting; note = "Waiting on you"
            case "idle": status = .idle; note = nil
            default: break
            }
        }
        if m.stalenessVocab == .stale || m.stalenessVocab == .dead {
            status = .stale
            note = m.silent_seconds.map { "No update for \(max(1, $0 / 60))m" } ?? "No recent update"
        }
        let task = m.task.map { clip($0) }.flatMap { $0.isEmpty ? nil : $0 }
        let current: String
        switch status {
        case .running, .waiting: current = task ?? "Task not reported"
        case .stale: current = task.map { $0 + " (last report)" } ?? "Task not reported"
        case .idle: current = "Nothing running"
        }
        var last = "Not reported"
        if let c = m.last_commit, let subject = c.subject, !subject.isEmpty {
            last = clip(subject)
            if let age = ProjectDashboardPresentation.age(c.at, now: now) { last += ", " + age }
            last += m.grade.flatMap { $0.label.isEmpty ? nil : " (" + $0.label + ")" } ?? " (result not reported)"
        } else if status == .idle, let task {
            last = task + " (result not reported)"
        }
        var actions: [BridgeAction] = []
        let key = "\(squadronID)/\(m.id)"
        if [m.chat_address, m.session_id].contains(where: { $0?.isEmpty == false }) {
            actions.append(BridgeAction(verb: .openSquadronChat, targetID: key, label: "Open chat"))
        }
        if m.workbench_dir?.isEmpty == false {
            actions.append(BridgeAction(verb: .openSquadronWorkbench, targetID: key, label: "Open workbench"))
        }
        return AgentTrackerRow(
            id: "slot:" + slot.agent, name: slot.agent, isSlot: true,
            agent: (m.agent?.isEmpty == false ? m.agent!.prefix(1).uppercased() + m.agent!.dropFirst() : provider(of: slot.agent)),
            model: known(m.model, lane?.model, m.chat_address.flatMap { chatModels[$0] }),
            started: [m.session_id, m.heartbeat_at, lane?.sessionID].contains { $0?.isEmpty == false }
                || lane?.lastTurnEnd != nil,
            status: status, statusNote: note, currentLine: current, lastLine: last, actions: actions)
    }

    private static func laneRow(_ lane: ProjectDashboardSnapshot.TrackerRow,
                                owner: (squadron: String, member: SquadronMemberJSON)?,
                                chatModels: [String: String], now: Date) -> AgentTrackerRow {
        var status = AgentSlotStatus.idle
        var note: String? = "State not confirmed"
        if lane.appOwnedState == true {
            note = nil
            switch lane.state {
            case "busy": status = .running
            case "awaiting-approval": status = .waiting; note = "Waiting on you"
            case "idle": status = .idle
            default: note = "State not confirmed"
            }
        }
        let task = lane.currentTask ?? owner?.member.task.map { clip($0) }
        let agent = (lane.agent?.isEmpty == false ? lane.agent! : "Unknown agent")
        let last = ProjectDashboardPresentation.age(lane.lastTurnEnd, now: now).map { "Last turn \($0)" } ?? "Not reported"
        var actions: [BridgeAction] = []
        var opensChat = true
        if let o = owner {
            actions.append(BridgeAction(verb: .openSquadronChat, targetID: "\(o.squadron)/\(o.member.id)", label: "Open chat"))
            opensChat = false
        }
        return AgentTrackerRow(
            id: "lane:" + lane.id, name: owner?.member.id ?? "Chat lane", isSlot: false,
            agent: agent.prefix(1).uppercased() + agent.dropFirst(),
            model: known(lane.model, chatModels[lane.id]),
            started: lane.sessionID?.isEmpty == false || lane.lastTurnEnd != nil,
            status: status, statusNote: note,
            currentLine: status == .idle ? "Nothing running" : (task ?? "Task not reported"),
            lastLine: last, actions: actions, opensProjectChat: opensChat)
    }
}

// MARK: - Loader (off main)

enum AgentTrackerLoader {
    struct Result: Equatable {
        var workbenches: OverviewSource<[WorkbenchSlotJSON]>
        var squadrons: OverviewSource<[SquadronJSON]>
        /// Model by chat address from the chat process ledger; empty until Go records one.
        var chatModels: [String: String] = [:]
    }

    static func load(commandemPath: String?, project: String) async -> Result {
        async let wb = CommandemExec.capture(commandemPath: commandemPath, ["workbench", "ls", project, "--json"], timeout: 20)
        async let sq = CommandemExec.capture(commandemPath: commandemPath, ["squadron", "ls", project, "--json"], timeout: 20)
        let (w, s) = await (wb, sq)
        return await Task.detached(priority: .utility) { () -> Result in
            Result(workbenches: decodeWorkbenches(ok: w.ok, output: w.output),
                   squadrons: decodeSquadrons(ok: s.ok, output: s.output),
                   chatModels: chatModels())
        }.value
    }

    /// Bounded read-only ledger observation, off main (this runs detached).
    static func chatModels() -> [String: String] {
        guard case .available(let entries) = ChatProcessLedger.observedSnapshot() else { return [:] }
        return ChatProcessLedger.models(in: entries)
    }

    static func decodeWorkbenches(ok: Bool, output: String) -> OverviewSource<[WorkbenchSlotJSON]> {
        guard ok else { return .unavailable("Workbench list could not be read") }
        guard let d = output.data(using: .utf8), let l = try? JSONDecoder().decode(WorkbenchListJSON.self, from: d) else {
            return .unavailable("Workbench list could not be decoded")
        }
        return .ok(l.workbenches)
    }

    static func decodeSquadrons(ok: Bool, output: String) -> OverviewSource<[SquadronJSON]> {
        guard ok else { return .unavailable("Squadron list could not be read") }
        guard let d = output.data(using: .utf8), let l = try? JSONDecoder().decode(SquadronListJSON.self, from: d) else {
            return .unavailable("Squadron list could not be decoded")
        }
        return .ok(l.squadrons)
    }
}

// MARK: - View

struct AgentTrackerCard: View {
    @Environment(\.renderContext) private var renderContext
    let source: OverviewSource<AgentTracker>
    var project: String = ""
    let open: (OverviewDestination) -> Void
    var retry: () -> Void = {}
    @State private var expanded = false
    @Environment(\.openURL) private var openURL
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let _ = RenderWatch.tick("AgentTrackerCard", context: renderContext)
        switch source {
        case .unavailable(let why):
            OverviewReadFailedCard(title: "Agent tracker", systemImage: "person.2", what: why,
                                   command: "commandem workbench ls \(project) --json", retry: retry)
        case .ok(let t) where t.rows.isEmpty:
            OverviewSectionCard("Agent tracker", systemImage: "person.2", accessory: {
                Text(t.headline).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }, content: {
                HStack(spacing: Space.sm) {
                    Text("Nothing is running in this project.").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    Button("Start work") { open(.chat) }.controlSize(.small)
                }
            })
        case .ok(let t):
            OverviewSectionCard("Agent tracker", systemImage: "person.2", accessory: {
                HStack(spacing: Space.sm) {
                    Text(t.headline).font(HomeType.secondary.weight(.semibold))
                    if let s = t.subline { Text(s).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor) }
                }
            }, content: {
                VStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(t.visible(expanded: expanded)) { row in rowView(row) }
                    if t.hiddenCount > 0 {
                        Button(expanded ? "Show fewer" : "Show all \(t.rows.count)") { expanded.toggle() }
                            .buttonStyle(.link).font(HomeType.secondary)
                            .accessibilityIdentifier("combined.overview.agents.showall")
                    }
                }
            })
        }
    }

    private func rowView(_ r: AgentTrackerRow) -> some View {
        HStack(alignment: .top, spacing: Space.sm) {
            OverviewStateIcon(systemImage: r.status.systemImage, tone: r.status.tone, size: 13)
            VStack(alignment: .leading, spacing: 2) {
                Text(r.name + "  \u{00B7}  " + r.agentLine).font(Typography.projectName).lineLimit(1).truncationMode(.tail)
                Text(r.statusLine)
                    .font(HomeType.secondary.weight(.semibold))
                    .foregroundStyle(r.status.tone == .neutral ? appearance.secondary : appearance.tone(r.status.tone))
                Text("Now: " + r.currentLine).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).lineLimit(2)
                Text("Last: " + r.lastLine).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).lineLimit(2)
            }
            Spacer(minLength: Space.sm)
            VStack(alignment: .trailing, spacing: 2) {
                ForEach(r.actions, id: \.verb) { a in
                    Button(a.label) { if let u = BridgeDoc.url(for: a) { openURL(u) } }
                        .buttonStyle(.link).font(HomeType.secondary)
                }
                if r.opensProjectChat {
                    Button("Open chat") { open(.chat) }.buttonStyle(.link).font(HomeType.secondary)
                }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(r.name), \(r.status.label). Now: \(r.currentLine). Last: \(r.lastLine)")
    }
}
