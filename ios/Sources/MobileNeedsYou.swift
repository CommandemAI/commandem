import SwiftUI

// NeedsYouRowView renders one merged row with its reason glyph, one-line
// why, and the ONE inline primary action appropriate to its source: Allow/
// Deny for a tool approval, Approve/Deny for an actionable plan, Ack for a
// plain attention project. Everything else (review/killed/finished/blocked
// inbox items, or a plan already delegated to a fleet node) is Open only.
struct NeedsYouRowView: View {
    let row: NeedsYouRow
    let actions: [NeedsYouAction]
    let resolving: Bool
    let onAction: (NeedsYouAction) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: row.glyph)
                    .foregroundStyle(.orange)
                    .frame(width: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.projectName).font(.subheadline.weight(.semibold))
                    Text(row.why).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
                Spacer(minLength: 0)
            }
            HStack(spacing: 10) {
                Spacer(minLength: 0)
                // Primary decisions sit last (nearest the thumb); secondary
                // actions are plain bordered buttons.
                ForEach(actions.reversed(), id: \.self) { action in
                    button(action)
                }
            }
        }
        .padding(.vertical, 3)
        .opacity(resolving ? 0.5 : 1)
        .disabled(resolving)
        .accessibilityIdentifier("needsyou.\(row.id)")
    }

    @ViewBuilder
    private func button(_ action: NeedsYouAction) -> some View {
        let isDecision = action == .approve && actions.first == .approve
        let destructive = action == .deny || action == .stop
        if isDecision {
            Button(action.title) { onAction(action) }
                .buttonStyle(.borderedProminent).controlSize(.small)
                .accessibilityIdentifier("needsyou.\(row.id).\(action.rawValue)")
        } else {
            Button(action.title, role: destructive ? .destructive : nil) { onAction(action) }
                .buttonStyle(.bordered).controlSize(.small)
                .accessibilityIdentifier("needsyou.\(row.id).\(action.rawValue)")
        }
    }
}
