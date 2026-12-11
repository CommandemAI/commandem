import SwiftUI

// Navigation for the Admiral's Guard card: jump to a member's chat tab, cycle
// through ACTIVE members with a keyboard shortcut, details popover, and the
// compact icon row for a narrow Bridge. The logic is pure (testable without a
// window); views read data the squadron view already holds. Nothing here runs
// a subprocess, reads a file or writes a preference on the render path.

/// One open chat, as the Guard click resolver sees it.
struct GuardChatLane: Equatable {
    let address: String
    let sessionID: String?
    let namespace: String
}

/// What a Guard member click does: focus a chat tab, or show the member's details.
enum GuardClickDestination: Equatable {
    case tab(String)
    case details
}

/// One line of the member details popover.
struct BridgeGuardDetailLine: Equatable, Identifiable {
    let label: String
    let value: String
    var id: String { label }
}

enum GuardNavigation {
    static let notReported = "not reported"
    static let noTabNotice = "This member has no open chat tab."
    static let noGuardNotice = "No Admiral's Guard is on screen. Open the Bridge first."
    static let noActiveNotice = "No active Guard members to cycle through."

    /// One SF Symbol per role, in one place. Keyed by the normalized role.
    static let roleSymbols: [String: String] = [
        "coordinator": "point.3.connected.trianglepath.dotted",
        "builder": "hammer",
        "reviewer": "checkmark.seal",
        "lookout": "binoculars",
        "side": "wrench.and.screwdriver",
    ]
    static let fallbackSymbol = "person.crop.circle"

    static func roleSymbol(role: String, isCoordinator: Bool) -> String {
        let r = role.trimmingCharacters(in: .whitespaces).lowercased().replacingOccurrences(of: " ", with: "-")
        if isCoordinator { return roleSymbols["coordinator"]! }
        if let s = roleSymbols[r] { return s }
        if r.hasSuffix("-builder") { return roleSymbols["builder"]! }
        return fallbackSymbol
    }

    /// The next ACTIVE member after `current` in roster order, wrapping.
    /// Standby and parked members are skipped. When `current` is not an active
    /// member (nothing focused, or it went standby) the first active member
    /// (next) or last (previous) is returned. nil when no member is active.
    static func cycle(from current: String?, direction: Int, roster: [BridgeGuardMember]) -> String? {
        let active = roster.filter { $0.duty == .active }
        guard !active.isEmpty else { return nil }
        guard let current, let i = active.firstIndex(where: { $0.id == current }) else {
            return direction >= 0 ? active.first?.id : active.last?.id
        }
        let step = direction >= 0 ? 1 : -1
        return active[((i + step) % active.count + active.count) % active.count].id
    }

    /// The `<squadron>/<member>` target the Bridge action route understands.
    static func target(squadron: String, member: String) -> String { "\(squadron)/\(member)" }

    /// The chat tab key (preference key, "Project tab:N") for a member, from its
    /// recorded addresses. `lookup` answers one address (the running-chat
    /// registry in the app); nil means the member has no live tab.
    static func tabKey(chatAddress: String?, sessionID: String?, lookup: (String) -> String?) -> String? {
        for address in [chatAddress, sessionID].compactMap({ $0 }) where !address.isEmpty {
            if let key = lookup(address), !key.isEmpty { return key }
        }
        return nil
    }

    /// Where a Guard click goes. Matches the member's recorded chat address
    /// first, then its recorded session id, against EVERY open chat (running
    /// or idle). An address alone goes stale on each app relaunch, and an
    /// idle or stopped lane has no running process, so the old running-chat
    /// address lookup missed both and the click did nothing visible (owner
    /// report 2026-12-11). An in-process sub-agent's session is its parent's,
    /// so it gets the details sheet rather than a jump into the parent.
    static func destination(chatAddress: String?, sessionID: String?, inProcess: Bool,
                            lanes: [GuardChatLane]) -> GuardClickDestination {
        if inProcess { return .details }
        if let a = chatAddress, !a.isEmpty, let lane = lanes.first(where: { $0.address == a }) {
            return .tab(lane.namespace)
        }
        if let s = sessionID, !s.isEmpty, let lane = lanes.first(where: { $0.sessionID == s }) {
            return .tab(lane.namespace)
        }
        return .details
    }

    /// Popover lines, each from a field the squadron view already has.
    /// A field the view does not carry reads "not reported", never a guess.
    static func details(_ m: SquadronMemberJSON, roleLabel: String) -> [BridgeGuardDetailLine] {
        func text(_ s: String?) -> String {
            let t = (s ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return t.isEmpty ? notReported : t
        }
        let waiting: String
        if let b = m.blocked_reason?.trimmingCharacters(in: .whitespacesAndNewlines), !b.isEmpty {
            waiting = b
        } else {
            switch m.statusVocab {
            case .waitingOwner: waiting = "the owner"
            case .waitingBuildSlot: waiting = "a build slot"
            case .blocked: waiting = "a blocker (no reason reported)"
            default: waiting = m.status == nil ? notReported : "nothing"
            }
        }
        var queue = notReported
        if let p = m.wait_position, let n = m.wait_of { queue = "\(p) of \(n) for a build slot" }
        else if m.statusVocab == .waitingBuildSlot { queue = "waiting for a build slot" }
        else if m.status != nil { queue = "not queued" }
        let agent = [resolvedAgent(agent: m.agent, chatAddress: m.chat_address), m.model].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " / ")
        return [
            .init(label: "Member", value: m.id),
            .init(label: "Role", value: roleLabel),
            .init(label: "Duty", value: BridgeStaff.dutyLabel(m.dutyVocab)),
            .init(label: "Agent", value: text(agent)),
            .init(label: "Account", value: text(m.account)),
            .init(label: "Usage", value: notReported),
            .init(label: "Waiting on", value: waiting),
            .init(label: "Queue", value: queue),
            .init(label: "Activity", value: text(BridgeStaff.lastResult(m))),
        ]
    }

    static func accessibilityLabel(_ m: BridgeGuardMember) -> String {
        "\(m.roleLabel), \(m.id), \(m.agentLabel), \(BridgeStaff.dutyLabel(m.duty))"
    }

    /// Hover text for a chip or row: who it is and what a click does.
    static func clickHelp(_ m: BridgeGuardMember) -> String {
        "\(m.roleLabel) \(m.id) \u{00B7} \(BridgeStaff.dutyLabel(m.duty)) \u{00B7} \(m.agentLabel). Click to open its chat tab, or its details when it has none."
    }

    /// The member's agent: the recorded one, else the prefix of its chat address
    /// ("claude@..." gives "claude"). nil when neither says.
    static func resolvedAgent(agent: String?, chatAddress: String?) -> String? {
        if let a = agent?.trimmingCharacters(in: .whitespaces), !a.isEmpty { return a }
        guard let addr = chatAddress, let at = addr.firstIndex(of: "@") else { return nil }
        let prefix = addr[..<at].trimmingCharacters(in: .whitespaces)
        return prefix.isEmpty ? nil : prefix
    }

    /// A short badge for the agent ("C" for claude, "X" for codex...). nil when
    /// the agent is unknown: no badge is drawn, never a "?".
    static func agentLetter(_ agent: String) -> String? {
        let name = agent.trimmingCharacters(in: .whitespaces)
        guard let c = name.first else { return nil }
        if name.lowercased() == "codex" { return "X" } // "C" is Claude's badge
        return String(c).uppercased()
    }
}

/// The Bridge's one place that remembers the Guard on screen, so a keyboard
/// shortcut (handled by the window) can cycle and open members. The card
/// publishes into it from `onAppear` and `onChange`, never from `body`.
@MainActor
final class GuardNavigator: ObservableObject {
    static let shared = GuardNavigator()
    @Published var focusedID: String?
    private(set) var board: BridgeStaffBoard?
    /// The card's open-URL environment: the single Bridge link route.
    var perform: ((BridgeAction.Verb, String) -> Void)?

    func publish(board: BridgeStaffBoard) {
        self.board = board
        if let f = focusedID, !board.roster.contains(where: { $0.id == f }) { focusedID = nil }
    }

    /// Cycles to the next or previous ACTIVE member and opens its tab.
    /// Returns the notice to flash when it cannot.
    @discardableResult
    func cycle(_ direction: Int) -> String? {
        guard let board else { return GuardNavigation.noGuardNotice }
        guard let next = GuardNavigation.cycle(from: focusedID, direction: direction, roster: board.roster) else {
            return GuardNavigation.noActiveNotice
        }
        focusedID = next
        activate(boardID: board.id, memberID: next)
        return nil
    }

    func activate(boardID: String, memberID: String) {
        perform?(.focusGuardMember, GuardNavigation.target(squadron: boardID, member: memberID))
    }
}

/// What the Guard details sheet shows beyond the shared lines: status, last beat and task.
extension GuardNavigation {
    static func sheetLines(_ m: SquadronMemberJSON, roleLabel: String) -> [BridgeGuardDetailLine] {
        func text(_ s: String?) -> String {
            let t = (s ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return t.isEmpty ? notReported : t
        }
        return details(m, roleLabel: roleLabel) + [
            .init(label: "Status", value: text(m.status)),
            .init(label: "Last beat", value: text(m.heartbeat_at)),
            .init(label: "Task", value: text(m.task)),
            .init(label: "Chat", value: "No open chat tab"),
        ]
    }

    /// `commandem sessions <project> --view` for the member's recorded session; nil without one.
    static func logArguments(project: String, member m: SquadronMemberJSON) -> [String]? {
        guard let s = m.session_id, !s.isEmpty, m.in_process != true else { return nil }
        let agent = resolvedAgent(agent: m.agent, chatAddress: m.chat_address) ?? "claude"
        return ["sessions", project, "--view", "--agent", agent, "--session", s, "--limit", "20"]
    }
}

/// The sheet a Guard click opens when the member has no chat tab: its facts and what you can do.
struct GuardMemberDetailsSheet: View {
    let title: String
    let lines: [BridgeGuardDetailLine]
    var canWake = false
    var canOpenWorkbench = false
    var canViewLog = false
    var log: String? = nil
    var wake: () -> Void = {}
    var openWorkbench: () -> Void = {}
    var viewLog: () -> Void = {}
    var done: () -> Void = {}

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text(title).font(.headline)
                Spacer()
                Button("Done", action: done).keyboardShortcut(.cancelAction)
            }
            BridgeGuardDetailsView(lines: lines)
            HStack(spacing: Space.sm) {
                Button("Wake it", action: wake).disabled(!canWake)
                    .help("Resume its recorded session in the project's chat. Sends nothing.")
                Button("Open workbench", action: openWorkbench).disabled(!canOpenWorkbench)
                Button("View log", action: viewLog).disabled(!canViewLog)
            }
            if let log {
                ScrollView {
                    Text(log.isEmpty ? "The session has no recorded turns." : log)
                        .font(.system(size: 11, design: .monospaced)).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(height: 160)
            }
        }
        .padding(Space.md)
        .frame(width: 440)
        .accessibilityIdentifier("bridge.guard.memberSheet")
    }
}

/// The details popover body.
struct BridgeGuardDetailsView: View {
    let lines: [BridgeGuardDetailLine]
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(lines) { line in
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Text(line.label).font(.system(size: 11, weight: .medium))
                        .foregroundStyle(appearance.secondary).frame(width: 76, alignment: .leading)
                    Text(BridgeDoc.clip(line.value, 120)).font(.system(size: 11))
                        .foregroundStyle(line.value == GuardNavigation.notReported ? appearance.secondary : appearance.primary)
                        .lineLimit(2).frame(maxWidth: 240, alignment: .leading)
                }
            }
        }
        .padding(Space.md)
        .accessibilityIdentifier("bridge.guard.details")
    }
}

/// Compact icon chip: the role symbol in a round chip, a duty ring, a coordinator
/// badge, and the agent letter in the corner.
struct BridgeGuardChip: View {
    let member: BridgeGuardMember
    let focused: Bool
    /// The status-line size (about 18 pt): role icon, ring and star; the agent is in the hover.
    var inline = false
    @Environment(\.overviewAppearance) private var appearance

    static func ringOpacity(_ d: SquadronMemberDutyVocab) -> Double { d == .active ? 1 : d == .standby ? 0.55 : 0.25 }

    var body: some View {
        if inline { inlineBody } else { fullBody }
    }

    private var inlineBody: some View {
        let ring: Color = member.duty == .active ? appearance.dash(.info) : appearance.secondary
        return Circle().fill(appearance.secondary.opacity(0.10)).frame(width: 16, height: 16)
            .overlay(Circle().stroke(ring.opacity(Self.ringOpacity(member.duty)), lineWidth: member.duty == .active ? 1.5 : 1))
            .overlay(Image(systemName: member.symbol).font(.system(size: 8))
                .foregroundStyle(appearance.primary.opacity(member.duty == .parked ? 0.45 : 1)))
            .overlay(Circle().stroke(appearance.primary.opacity(0.7), lineWidth: 1).padding(-2).opacity(focused ? 1 : 0))
            .overlay(alignment: .topTrailing) {
                if member.isCoordinator {
                    Image(systemName: "star.fill").font(.system(size: 6)).foregroundStyle(appearance.dash(.needsYou))
                        .offset(x: 2, y: -2)
                }
            }
            .frame(width: 18, height: 18)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(GuardNavigation.accessibilityLabel(member))
            .accessibilityAddTraits(.isButton)
    }

    private var fullBody: some View {
        let ring: Color = member.duty == .active ? appearance.dash(.info) : appearance.secondary
        return ZStack(alignment: .bottomTrailing) {
            Circle().fill(appearance.secondary.opacity(0.10)).frame(width: 30, height: 30)
                .overlay(Circle().stroke(ring.opacity(Self.ringOpacity(member.duty)), lineWidth: member.duty == .active ? 2 : 1.5))
                .overlay(Image(systemName: member.symbol).font(.system(size: 13))
                    .foregroundStyle(appearance.primary.opacity(member.duty == .parked ? 0.45 : 1)))
                .overlay(Circle().stroke(appearance.primary.opacity(0.7), lineWidth: 1).padding(-3).opacity(focused ? 1 : 0))
            if let letter = GuardNavigation.agentLetter(member.agent ?? "") {
                Text(letter)
                    .font(.system(size: 8, weight: .bold)).foregroundStyle(appearance.primary)
                    .frame(width: 12, height: 12).background(Circle().fill(appearance.secondary.opacity(0.35)))
            }
        }
        .overlay(alignment: .topTrailing) {
            if member.isCoordinator {
                Image(systemName: "star.fill").font(.system(size: 7)).foregroundStyle(appearance.dash(.needsYou))
                    .offset(x: 2, y: -2)
            }
        }
        .frame(width: 36, height: 36)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(GuardNavigation.accessibilityLabel(member))
        .accessibilityAddTraits(.isButton)
    }
}

/// One tappable, hoverable member: a full row (wide) or a chip (compact).
struct BridgeGuardMemberButton: View {
    let boardID: String
    let member: BridgeGuardMember
    let compact: Bool
    let focused: Bool
    var inline = false
    @Environment(\.bridgeActionPerform) private var perform

    var body: some View {
        Button {
            GuardNavigator.shared.focusedID = member.id
            perform(.focusGuardMember, GuardNavigation.target(squadron: boardID, member: member.id))
        } label: {
            if compact { BridgeGuardChip(member: member, focused: focused, inline: inline) }
            else { BridgeGuardRow(member: member, focused: focused) }
        }
        .buttonStyle(.plain)
        // A hover popover swallowed the first click (Fable review 2026-12-10); hover is plain help now.
        .help(GuardNavigation.clickHelp(member))
        .accessibilityIdentifier("bridge.guard.member.\(member.id)")
    }
}

/// The roster: full rows when there is room, one row of icon chips when narrow.
struct BridgeGuardRoster: View {
    let board: BridgeStaffBoard
    var focusedID: String?
    /// Snapshots force a layout; live use lets the width decide.
    var forceCompact: Bool? = nil

    var body: some View {
        if let forceCompact {
            layout(compact: forceCompact)
        } else {
            ViewThatFits(in: .horizontal) {
                layout(compact: false)
                layout(compact: true)
            }
        }
    }

    @ViewBuilder private func layout(compact: Bool) -> some View {
        if compact {
            HStack(spacing: 6) {
                ForEach(board.roster) { m in
                    BridgeGuardMemberButton(boardID: board.id, member: m, compact: true, focused: m.id == focusedID)
                }
                Spacer(minLength: 0)
            }
        } else {
            VStack(alignment: .leading, spacing: Space.sm) {
                ForEach(board.roster) { m in
                    BridgeGuardMemberButton(boardID: board.id, member: m, compact: false, focused: m.id == focusedID)
                }
            }
        }
    }
}
