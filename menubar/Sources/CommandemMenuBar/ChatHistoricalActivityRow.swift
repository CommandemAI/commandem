import SwiftUI

/// A source record is not a reconstructed live tool call. This leaf has no
/// approval, result-joining, retry, or execution action.
struct ChatHistoricalActivityRow: View, Equatable {
    let message: CommandemChat.ChatMessage
    let expanded: Bool
    let onToggleExcerpt: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.message == rhs.message && lhs.expanded == rhs.expanded
    }

    var body: some View {
        let text = ChatHistoryRows.activityText(message)
        let folded = ChatMessageRow.shouldFold(text)
        let shown = folded && !expanded ? ChatMessageRow.foldedPreview(text) : text
        VStack(alignment: .leading, spacing: 4) {
            Text(ChatHistoryRows.activityTitle(message))
                .font(.caption.weight(.semibold))
            Text(shown)
                .font(.system(size: 11, design: .monospaced))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
            if message.historyReportedError {
                Text("This source record reports a tool error.")
                    .font(.caption2)
            }
            if folded {
                Button(expanded ? "Collapse excerpt" : "Expand excerpt", action: onToggleExcerpt)
                    .buttonStyle(.borderless)
                    .font(.caption2)
            }
            if message.messageBodyTruncated {
                Text("The saved source preview is truncated.")
                    .font(.caption2)
            }
        }
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
