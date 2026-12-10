import SwiftUI

// The Admiral's staff on the Bridge. Read from the squadron data the Bridge
// already loads (`squadron ls --json`): the standing flag marks the staff board
// and its members' role names the seat. Pure model plus one card; no subprocess,
// file read or preference access on the render path.

struct BridgeStaffSeat: Equatable, Identifiable {
    let role: String
    /// nil when no live member holds this role: the seat shows as empty.
    let memberID: String?
    let state: String?
    let tone: DashTone
    let lastResult: String?
    /// The seat holder's duty; nil for an empty seat.
    var duty: SquadronMemberDutyVocab? = nil
    var id: String { role }
    var isEmpty: Bool { memberID == nil }
}

/// One live member of the standing squadron who is not a staff seat: the
/// coordinator, builders, the reviewer, then anyone else.
struct BridgeGuardMember: Equatable, Identifiable {
    let id: String
    let roleLabel: String
    let state: String
    let tone: DashTone
    let duty: SquadronMemberDutyVocab
    let lastResult: String?
    /// Additive, for navigation and the details popover.
    var agent: String? = nil
    var isCoordinator: Bool = false
    var symbol: String = GuardNavigation.fallbackSymbol
    var details: [BridgeGuardDetailLine] = []
    var agentLabel: String { (agent ?? "").isEmpty ? GuardNavigation.notReported : agent! }
}

struct BridgeStaffBoard: Equatable, Identifiable {
    let id: String
    let project: String
    let title: String
    let seats: [BridgeStaffSeat]
    var roster: [BridgeGuardMember] = []
}

enum BridgeStaff {
    /// The standing squadron's UI label (owner 2026-12-10). One constant: every
    /// surface that names the board reads it from here.
    static let guardLabel = "Admiral's Guard"

    static func dutyLabel(_ d: SquadronMemberDutyVocab) -> String {
        switch d {
        case .active: return "Active"
        case .standby: return "Standby"
        case .parked: return "Parked"
        }
    }

    /// The Admiral strip's one line over every open standing board's live
    /// members: "3 active, 1 standby, 1 parked". nil when there is no standing
    /// board, so the strip says nothing rather than "0 active".
    static func dutyLine(_ squadrons: [SquadronJSON]?) -> String? {
        let boards = (squadrons ?? []).filter { $0.standing == true && $0.open != false }
        guard !boards.isEmpty else { return nil }
        var n: [SquadronMemberDutyVocab: Int] = [:]
        for m in boards.flatMap({ $0.members.filter(\.isLive) }) { n[m.dutyVocab, default: 0] += 1 }
        return SquadronMemberDutyVocab.allCases.map { "\(n[$0] ?? 0) \($0.rawValue)" }.joined(separator: ", ")
    }

    /// Display order for the non-seat roster: coordinator, builders, reviewer, others.
    static func rosterRank(_ role: String, isCoordinator: Bool) -> Int {
        if isCoordinator || role == "coordinator" { return 0 }
        if role == "builder" || role.hasSuffix("-builder") { return 1 }
        if role == "reviewer" { return 2 }
        return 3
    }

    static func rosterLabel(_ role: String, isCoordinator: Bool) -> String {
        if isCoordinator || role == "coordinator" { return "Coordinator" }
        if role.isEmpty { return "Member" }
        let words = role.replacingOccurrences(of: "-", with: " ")
        return words.prefix(1).uppercased() + words.dropFirst()
    }
    /// The five fixed staff roles, in display order.
    static let roles = ["auditor", "diagnostician", "fleet-watch", "release-watch", "researcher"]

    static func label(_ role: String) -> String {
        switch role {
        case "auditor": return "Auditor"
        case "diagnostician": return "Diagnostician"
        case "fleet-watch": return "Fleet watch"
        case "release-watch": return "Release watch"
        case "researcher": return "Researcher"
        default: return role
        }
    }

    static let emptySeatText = "No seat"
    static let noResultText = "No result yet"

    /// Open standing boards only; an ordinary squadron is never shown as staff.
    static func boards(_ squadrons: [SquadronJSON]?, inScope: (String) -> Bool = { _ in true }) -> [BridgeStaffBoard] {
        (squadrons ?? [])
            .filter { $0.standing == true && $0.open != false && inScope($0.project) }
            .map(board)
    }

    static func board(_ squadron: SquadronJSON) -> BridgeStaffBoard {
        let live = squadron.members.filter(\.isLive)
        let seats = roles.map { role -> BridgeStaffSeat in
            guard let member = live.first(where: { normalized($0.role) == role }) else {
                return BridgeStaffSeat(role: role, memberID: nil, state: nil, tone: .neutral, lastResult: nil)
            }
            return BridgeStaffSeat(role: role, memberID: member.id, state: BridgeDoc.memberStatusWord(member),
                                   tone: tone(member), lastResult: lastResult(member), duty: member.dutyVocab)
        }
        let coordinator: String? = squadron.effectiveCoordinator
        var ranked: [(rank: Int, member: BridgeGuardMember)] = []
        for m in live where !roles.contains(normalized(m.role)) {
            let role: String = normalized(m.role)
            let isCoord: Bool = m.id == coordinator
            let row = BridgeGuardMember(id: m.id, roleLabel: rosterLabel(role, isCoordinator: isCoord),
                                        state: BridgeDoc.memberStatusWord(m), tone: tone(m),
                                        duty: m.dutyVocab, lastResult: lastResult(m),
                                        agent: GuardNavigation.resolvedAgent(agent: m.agent, chatAddress: m.chat_address), isCoordinator: isCoord,
                                        symbol: GuardNavigation.roleSymbol(role: role, isCoordinator: isCoord),
                                        details: GuardNavigation.details(m, roleLabel: rosterLabel(role, isCoordinator: isCoord)))
            ranked.append((rosterRank(role, isCoordinator: isCoord), row))
        }
        ranked.sort { a, b in a.rank != b.rank ? a.rank < b.rank : a.member.id < b.member.id }
        let roster: [BridgeGuardMember] = ranked.map { $0.member }
        return BridgeStaffBoard(id: squadron.id, project: squadron.project, title: squadron.title, seats: seats, roster: roster)
    }

    /// Reuses the squadron member tone mapping, but separates the two states
    /// that share one tone there: a BLOCKED seat is a failure (red token) and a
    /// STALE seat is an attention state (the needs-you token).
    static func tone(_ m: SquadronMemberJSON) -> DashTone {
        if m.stalenessVocab == .stale { return .needsYou }
        if m.stalenessVocab != .dead, m.statusVocab == .blocked { return .failed }
        return BridgeSquadronCard.tone(m)
    }

    private static func normalized(_ role: String?) -> String {
        (role ?? "").trimmingCharacters(in: .whitespaces).lowercased().replacingOccurrences(of: " ", with: "-")
    }

    /// What the seat last reported: a block reason, its grade, its last commit,
    /// or the reason Go gave for its state.
    static func lastResult(_ m: SquadronMemberJSON) -> String? {
        func text(_ s: String?) -> String? {
            guard let s = s?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty else { return nil }
            return s
        }
        if let blocked = text(m.blocked_reason) { return "Blocked: " + blocked }
        if let grade = text(m.grade?.label) { return grade }
        if let commit = text(m.last_commit?.subject) { return commit }
        return text(m.why)
    }
}

struct BridgeStaffCard: View {
    let board: BridgeStaffBoard
    let now: Date
    /// Snapshots: a frozen focused row and layout. Live use reads the navigator.
    var focusedOverride: String? = nil
    var forceCompact: Bool? = nil
    @ObservedObject private var navigator = GuardNavigator.shared
    @Environment(\.bridgeActionPerform) private var perform
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "person.badge.shield.checkmark.fill").font(.system(size: 13))
                    .foregroundStyle(appearance.dash(.info)).accessibilityHidden(true)
                Text(BridgeStaff.guardLabel).font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                Text(board.project).font(.system(size: 11)).foregroundStyle(appearance.secondary)
            }
            BridgeGuardRoster(board: board, focusedID: focusedOverride ?? navigator.focusedID, forceCompact: forceCompact)
            if !board.roster.isEmpty { Divider().opacity(0.5) }
            ForEach(board.seats) { seat in
                BridgeStaffSeatRow(seat: seat, forceCompact: forceCompact)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bridge.staff")
        .onAppear { publish() }
        .onChange(of: board) { _ in publish() }
    }
}

/// A member's duty as a small chip: active reads as working, standby and
/// parked as quieter states.
struct BridgeDutyChip: View {
    let duty: SquadronMemberDutyVocab
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let tone: DashTone = duty == .active ? .good : .neutral
        Text(BridgeStaff.dutyLabel(duty))
            .font(.system(size: 10, weight: .semibold))
            .foregroundStyle(duty == .parked ? appearance.secondary : appearance.dashInk(tone))
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(Capsule().fill(appearance.dash(tone).opacity(duty == .active ? 0.18 : 0.10)))
            .frame(width: 62, alignment: .leading)
            .accessibilityLabel("Duty: " + BridgeStaff.dutyLabel(duty))
    }
}

/// One non-seat member of the Admiral's Guard: role, state, duty, last result.
struct BridgeGuardRow: View {
    let member: BridgeGuardMember
    var focused: Bool = false
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Circle().fill(appearance.dash(member.tone))
                .frame(width: 7, height: 7).accessibilityHidden(true)
            Text(member.roleLabel).font(.system(size: 12, weight: .medium))
                .foregroundStyle(appearance.primary).frame(width: 110, alignment: .leading)
            Text(member.state).font(.system(size: 11))
                .foregroundStyle(appearance.dashInk(member.tone)).frame(width: 130, alignment: .leading)
            BridgeDutyChip(duty: member.duty)
            Text(BridgeDoc.clip(member.lastResult ?? member.id, 120))
                .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                .frame(idealWidth: 120, alignment: .leading)
            Spacer(minLength: 0)
        }
        .padding(.vertical, 2).padding(.horizontal, 4)
        .background(RoundedRectangle(cornerRadius: 5).fill(appearance.dash(.info).opacity(focused ? 0.16 : 0)))
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

extension BridgeStaffCard {
    fileprivate func publish() {
        navigator.publish(board: board)
        navigator.perform = perform
    }
}

/// One staff seat. Wide: dot, role, state, duty chip and last result. Below
/// the width the full row needs (as on the compact Guard card), the row drops
/// the fixed columns and the last result and shows the duty as an icon, so
/// the card fits a 360-point frame (VM snapshot, 2026-12-10).
struct BridgeStaffSeatRow: View {
    let seat: BridgeStaffSeat
    var forceCompact: Bool? = nil
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Group {
            if let forceCompact {
                row(compact: forceCompact)
            } else {
                ViewThatFits(in: .horizontal) {
                    row(compact: false)
                    row(compact: true)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var dot: some View {
        Circle().fill(seat.isEmpty ? appearance.secondary.opacity(0.35) : appearance.dash(seat.tone))
            .frame(width: 7, height: 7).accessibilityHidden(true)
    }

    private var stateText: some View {
        Text(seat.state ?? BridgeStaff.emptySeatText).font(.system(size: 11))
            .foregroundStyle(seat.isEmpty ? appearance.secondary : appearance.dashInk(seat.tone))
    }

    @ViewBuilder private func row(compact: Bool) -> some View {
        if compact {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                dot
                Text(BridgeStaff.label(seat.role)).font(.system(size: 12, weight: .medium))
                    .foregroundStyle(appearance.primary).lineLimit(1)
                stateText.lineLimit(1)
                Spacer(minLength: 0)
                if let duty = seat.duty { BridgeDutyIcon(duty: duty) }
            }
        } else {
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                dot
                Text(BridgeStaff.label(seat.role)).font(.system(size: 12, weight: .medium))
                    .foregroundStyle(appearance.primary).frame(width: 110, alignment: .leading)
                stateText.frame(width: 130, alignment: .leading)
                if let duty = seat.duty { BridgeDutyChip(duty: duty) }
                // The last result adds no ideal width, so the full row is
                // chosen whenever its fixed columns fit.
                Color.clear.frame(height: 14).overlay(alignment: .leading) {
                    if !seat.isEmpty {
                        Text(BridgeDoc.clip(seat.lastResult ?? BridgeStaff.noResultText, 120))
                            .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                    }
                }
            }
        }
    }
}

/// The compact form of a duty chip: one symbol, the duty in the accessibility label.
struct BridgeDutyIcon: View {
    let duty: SquadronMemberDutyVocab
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Image(systemName: duty == .active ? "circle.fill" : (duty == .standby ? "pause.circle" : "moon.zzz"))
            .font(.system(size: 9))
            .foregroundStyle(duty == .active ? appearance.dash(.good) : appearance.secondary)
            .accessibilityLabel("Duty: " + BridgeStaff.dutyLabel(duty))
    }
}
