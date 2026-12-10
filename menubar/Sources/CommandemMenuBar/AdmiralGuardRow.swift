import SwiftUI

// The Admiral's Guard compact role-icon row in the Admiral panel header,
// right under the "Admiral's Guard: N active, ..." status line (owner
// 2026-12-10). It reuses the Bridge Guard card's chip (BridgeGuardMemberButton
// in compact form): same icons, duty ring, coordinator star, agent letter,
// accessibility label, click-to-jump through the Bridge action route and hover
// details popover. The row shows only while a standing squadron is open, and
// fits a narrow panel by dropping the last chips behind one "+N" chip. Pure
// data below; nothing here runs a subprocess, reads a file or writes a
// preference on the render path.

enum AdmiralGuardRowModel {
    struct Item: Equatable, Identifiable {
        let boardID: String
        let member: BridgeGuardMember
        var id: String { boardID + "/" + member.id }
    }

    /// Members of every open standing squadron in Bridge roster order
    /// (coordinator first). Empty when no standing squadron is open.
    static func items(_ squadrons: [SquadronJSON]?) -> [Item] {
        BridgeStaff.boards(squadrons).flatMap { board in
            board.roster.map { Item(boardID: board.id, member: $0) }
        }
    }

    /// The row shows only when there is at least one chip to show.
    static func isVisible(_ squadrons: [SquadronJSON]?) -> Bool { !items(squadrons).isEmpty }

    /// "+N" label for the members that do not fit; nil when all fit.
    static func overflowLabel(total: Int, shown: Int) -> String? { total > shown ? "+\(total - shown)" : nil }

    /// The Bridge action context for the row's clicks: the standing squadrons.
    static func context(_ squadrons: [SquadronJSON]?) -> BridgeActionContext {
        var ctx = BridgeActionContext()
        for s in squadrons ?? [] where s.standing == true && s.open != false { ctx.register(s) }
        return ctx
    }
}

struct AdmiralGuardRow: View {
    let items: [AdmiralGuardRowModel.Item]
    @ObservedObject private var navigator = GuardNavigator.shared

    var body: some View {
        // Widest first; each narrower variant drops one more chip into "+N".
        ViewThatFits(in: .horizontal) {
            ForEach(Array((0...max(items.count - 1, 0)).reversed()), id: \.self) { dropped in
                chips(shown: items.count - dropped)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("admiral.guardRow")
    }

    private func chips(shown: Int) -> some View {
        HStack(spacing: 6) {
            ForEach(items.prefix(shown)) { item in
                BridgeGuardMemberButton(boardID: item.boardID, member: item.member, compact: true,
                                        focused: item.member.id == navigator.focusedID)
            }
            if let more = AdmiralGuardRowModel.overflowLabel(total: items.count, shown: shown) {
                Text(more).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                    .frame(minWidth: 28, minHeight: 28)
                    .accessibilityLabel("\(items.count - shown) more Guard members")
                    .accessibilityIdentifier("admiral.guardRow.more")
            }
            Spacer(minLength: 0)
        }
    }
}

/// The header's row with its own action host, so a click jumps through the
/// same route as the Bridge. Without a model (snapshots) clicks are inert.
struct AdmiralGuardRowHost: View {
    let squadrons: [SquadronJSON]?
    let model: CommandemModel?

    var body: some View {
        let items = AdmiralGuardRowModel.items(squadrons)
        if !items.isEmpty {
            OverviewAppearanceBoundary(appearanceOverride: nil) {
                if let model {
                    AdmiralGuardRow(items: items)
                        .bridgeActions(model: model, paneHost: nil, context: AdmiralGuardRowModel.context(squadrons))
                } else {
                    AdmiralGuardRow(items: items)
                }
            }
            .padding(.horizontal, Space.md).padding(.bottom, Space.xs)
        }
    }
}
