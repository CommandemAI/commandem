import SwiftUI

/// Ordinary notice presentation only. The host MUST apply .id(owner) and
/// resolve captured owner + occurrence against its CURRENT installed owner
/// before returning Details or invoking any original business action.
struct ChatNoticeRow<Details: View>: View, Equatable {
    let items: [ChatNoticeItem]
    let owner: String
    /// Change when routing availability changes without changing visible text.
    var routingRevision: UInt64 = 0
    let onPrimaryAction: (String, String) -> Void
    @ViewBuilder let details: (String, String) -> Details

    @State private var state = ChatNoticeSelection.State()
    @State private var detailsID: String?

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.items == rhs.items && lhs.owner == rhs.owner
            && lhs.routingRevision == rhs.routingRevision
    }

    var body: some View {
        let projection = ChatNoticeSelection.project(items, state: state)
        VStack(alignment: .leading, spacing: Space.xs) {
            if let primary = projection.primary {
                line(primary, more: projection.remaining.count,
                     capturedIDs: projection.displayedIDs, hiddenCount: projection.hidden.count)
                if projection.expanded {
                    ForEach(projection.remaining) { item in
                        line(item, more: nil, capturedIDs: nil, hiddenCount: 0)
                    }
                }
            } else if !projection.hidden.isEmpty {
                Button("Notices (\(projection.hidden.count))") {
                    ChatNoticeSelection.reduce(&state, event: .showHidden, items: items)
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .accessibilityLabel("Show \(projection.hidden.count) hidden notices")
            }
        }
        .font(.caption)
        .padding(.horizontal, Space.sm)
        .onChange(of: owner) { _ in
            ChatNoticeSelection.reduce(&state, event: .changeOwner, items: items)
            detailsID = nil
        }
        .onChange(of: routingRevision) { _ in
            // Original Equatable detail leaves exclude callbacks. Closing here
            // prevents a retained old canAct closure from leaving controls inert.
            detailsID = nil
        }
        .onChange(of: items.map(\.id)) { _ in
            ChatNoticeSelection.reduce(&state, event: .reconcile, items: items)
            if let id = detailsID, !items.contains(where: { $0.id == id }) { detailsID = nil }
        }
    }

    private func line(_ item: ChatNoticeItem, more: Int?, capturedIDs: Set<String>?,
                      hiddenCount: Int) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            VStack(alignment: .leading, spacing: 2) {
                Text(item.title)
                    .lineLimit(item.kind == .quotaHold ? 2 : 1)
                    .truncationMode(.tail)
                    .textSelection(.enabled)
                    .accessibilityLabel(item.title)
                if let supportingText = item.supportingText {
                    Text(supportingText)
                        .lineLimit(2)
                        .foregroundStyle(.secondary)
                        .accessibilityLabel(supportingText)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            if let title = item.primaryActionTitle, !title.isEmpty {
                Button(title) {
                    if item.primaryOpensDetails { detailsID = item.id }
                    else { onPrimaryAction(owner, item.id) }
                }
                    .disabled(!item.primaryActionEnabled)
                    .fixedSize()
            }
            if let more, more > 0 {
                Button(state.expanded ? "Show less" : "+\(more) more") {
                    ChatNoticeSelection.reduce(&state, event: .toggleExpanded, items: items)
                }.fixedSize()
            }
            Menu {
                // Eager menu construction contains control literals only;
                // no original notice subtree or business action runs here.
                if item.hasDetails {
                    Button("Details") { detailsID = item.id }
                }
                Button("Dismiss") {
                    ChatNoticeSelection.reduce(&state, event: .dismiss(item.id), items: items)
                    if detailsID == item.id { detailsID = nil }
                }
                .disabled(!item.dismissible)
                if let capturedIDs, capturedIDs.count > 1 {
                    Button("Dismiss all") {
                        ChatNoticeSelection.reduce(&state,
                            event: .dismissAll(capturedIDs), items: items)
                        detailsID = nil
                    }
                    .disabled(!items.contains(where: { $0.dismissible && capturedIDs.contains($0.id) }))
                }
                if hiddenCount > 0 {
                    Button("Show hidden notices (\(hiddenCount))") {
                        ChatNoticeSelection.reduce(&state, event: .showHidden, items: items)
                    }
                }
            } label: {
                Image(systemName: "ellipsis")
                    .accessibilityLabel("Notice options")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .help("Notice options")
            .popover(isPresented: Binding(
                get: { detailsID == item.id },
                set: { if !$0 { detailsID = nil } })) {
                    // The host checks owner + token before returning the
                    // original full details and its guarded business actions.
                    if detailsID == item.id { details(owner, item.id) }
                }
        }
        .accessibilityElement(children: .contain)
    }
}
