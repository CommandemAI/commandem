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
    var id: String { role }
    var isEmpty: Bool { memberID == nil }
}

struct BridgeStaffBoard: Equatable, Identifiable {
    let id: String
    let project: String
    let title: String
    let seats: [BridgeStaffSeat]
}

enum BridgeStaff {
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
                                   tone: tone(member), lastResult: lastResult(member))
        }
        return BridgeStaffBoard(id: squadron.id, project: squadron.project, title: squadron.title, seats: seats)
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
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                Image(systemName: "person.badge.shield.checkmark.fill").font(.system(size: 13))
                    .foregroundStyle(appearance.dash(.info)).accessibilityHidden(true)
                Text("Admiral's staff").font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                Text(board.project).font(.system(size: 11)).foregroundStyle(appearance.secondary)
            }
            ForEach(board.seats) { seat in
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Circle().fill(seat.isEmpty ? appearance.secondary.opacity(0.35) : appearance.dash(seat.tone))
                        .frame(width: 7, height: 7).accessibilityHidden(true)
                    Text(BridgeStaff.label(seat.role)).font(.system(size: 12, weight: .medium))
                        .foregroundStyle(appearance.primary).frame(width: 110, alignment: .leading)
                    Text(seat.state ?? BridgeStaff.emptySeatText).font(.system(size: 11))
                        .foregroundStyle(seat.isEmpty ? appearance.secondary : appearance.dashInk(seat.tone))
                        .frame(width: 130, alignment: .leading)
                    if !seat.isEmpty {
                        Text(BridgeDoc.clip(seat.lastResult ?? BridgeStaff.noResultText, 120))
                            .font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .accessibilityElement(children: .combine)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bridge.staff")
    }
}
