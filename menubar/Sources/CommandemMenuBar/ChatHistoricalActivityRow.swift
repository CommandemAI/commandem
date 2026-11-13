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
        if ChatHistoryRows.isEmptyThinking(message) {
            // An empty record has no text behind it: one dim line, never a
            // heading (see ChatHistoryRows.quietReasoningLine).
            Text(ChatHistoryRows.quietReasoningLine(message))
                .font(.system(size: 10, design: .monospaced))
                .foregroundStyle(.secondary)
                .help(ChatHistoryRows.reasoningUnavailableNote)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            populatedBody
        }
    }

    @ViewBuilder private var populatedBody: some View {
        let shown = ChatHistoryRows.activityBody(message, expanded: expanded)
        let expandable = ChatHistoryRows.activityExpandable(message)
        VStack(alignment: .leading, spacing: 4) {
            Text(ChatHistoryRows.activityTitle(message))
                .font(.caption.weight(.semibold))
                .help(ChatHistoryRows.activityHelp(message) ?? "")
            if !shown.isEmpty {
                Text(shown)
                    .font(.system(size: 11, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if message.historyReportedError {
                Text("This source record reports a tool error.")
                    .font(.caption2)
            }
            if expandable {
                Button(expanded ? "Collapse excerpt" : "Expand excerpt", action: onToggleExcerpt)
                    .buttonStyle(.borderless)
                    .font(.caption2)
            }
            if message.messageBodyTruncated {
                Text(ChatHistoryRows.previewLimitNote)
                    .font(.caption2)
            }
        }
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
