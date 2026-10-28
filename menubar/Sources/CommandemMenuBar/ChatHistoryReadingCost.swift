import Foundation

/// Conservative display-body cost, computed at reading intent/revision adoption
/// only. It extends the existing text/newline policy to fields that source and
/// local activity documents can display; it is not a performance certificate.
@MainActor
enum ChatHistoryReadingCost {
    static func cost(_ message: CommandemChat.ChatMessage) -> Int {
        let parts: [String]
        switch message.role {
        case "history_activity": parts = [ChatHistoryRows.activityText(message)]
        case "tool": parts = [message.text, message.toolInput, message.toolResult ?? ""]
        case "sidecar": parts = [message.text, message.sidecarAnswer ?? ""]
        default: parts = [message.text]
        }
        var total = 0
        for part in parts {
            var lines = 0
            for byte in part.utf8.prefix(ChatTranscriptView.costScanCap)
                where byte == UInt8(ascii: "\n") { lines += 1 }
            let amount = part.utf8.count.addingReportingOverflow(40 * lines)
            guard !amount.overflow else { return Int.max }
            let sum = total.addingReportingOverflow(amount.partialValue)
            guard !sum.overflow else { return Int.max }
            total = sum.partialValue
        }
        return total
    }
}
