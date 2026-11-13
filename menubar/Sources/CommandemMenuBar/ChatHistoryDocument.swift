import AppKit

/// Saved source activity is display evidence, never a live execution card.
enum ChatHistoryDocument {
    static func cost(_ message: CommandemChat.ChatMessage) -> Int {
        let body = message.role == "history_activity"
            ? ChatHistoryRows.activityText(message) : message.text
        var lines = 0
        for byte in body.utf8.prefix(ChatTranscriptView.costScanCap)
            where byte == UInt8(ascii: "\n") { lines += 1 }
        return body.utf8.count + 40 * lines
    }

    static func fragment(_ message: CommandemChat.ChatMessage, style: TranscriptDoc.Style,
                         expanded: Bool) -> NSAttributedString {
        if ChatHistoryRows.isEmptyThinking(message) {
            // Quiet one-liner, never a heading (matches the live row and the
            // folded run line the document normally draws).
            return NSAttributedString(string: ChatHistoryRows.quietReasoningLine(message) + "\n", attributes: [
                .toolTip: ChatHistoryRows.reasoningUnavailableNote,
                .font: NSFont.monospacedSystemFont(ofSize: 10, weight: .regular),
                .foregroundColor: NSColor.secondaryLabelColor,
            ])
        }
        let out = NSMutableAttributedString()
        let paragraph = NSMutableParagraphStyle()
        paragraph.paragraphSpacingBefore = 8
        paragraph.paragraphSpacing = 4
        var heading: [NSAttributedString.Key: Any] = [
            .font: style.chrome, .foregroundColor: NSColor.secondaryLabelColor, .paragraphStyle: paragraph
        ]
        if let help = ChatHistoryRows.activityHelp(message) { heading[.toolTip] = help }
        out.append(NSAttributedString(string: ChatHistoryRows.activityTitle(message) + "\n", attributes: heading))
        let shown = ChatHistoryRows.activityBody(message, expanded: expanded)
        if !shown.isEmpty {
            out.append(NSAttributedString(string: shown + "\n", attributes: [
                .font: style.mono, .foregroundColor: NSColor.secondaryLabelColor
            ]))
        }
        if message.historyReportedError {
            out.append(NSAttributedString(string: "This source record reports a tool error.\n", attributes: [
                .font: style.chrome, .foregroundColor: NSColor.secondaryLabelColor
            ]))
        }
        if ChatHistoryRows.activityExpandable(message) {
            out.append(NSAttributedString(string: expanded ? "Collapse excerpt\n" : "Expand excerpt\n", attributes: [
                .font: style.chrome, .foregroundColor: NSColor.controlAccentColor,
                .link: TranscriptDoc.linkURL(action: "fold", message: message.id)
            ]))
        }
        if message.messageBodyTruncated {
            out.append(NSAttributedString(string: ChatHistoryRows.previewLimitNote + "\n", attributes: [
                .font: style.chrome, .foregroundColor: NSColor.tertiaryLabelColor
            ]))
        }
        return out
    }
}
