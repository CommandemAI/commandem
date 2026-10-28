import Foundation

/// Display-only adapter. Source identities never become approval/turn identities.
/// Partial history activity is independent of live tool state: it cannot imply
/// that a call was observed, approved, completed, or successful.
@MainActor
enum ChatHistoryRows {
    enum Invalid: Error { case identity, event, role, activity }

    static func message(_ row: HistoryPageWire.Row, preserving id: UUID? = nil) throws
        -> CommandemChat.ChatMessage {
        guard row.historical, !row.sourceID.isEmpty, !row.recordRevision.isEmpty,
              row.sourceID.utf8.count <= 256, row.recordRevision.utf8.count <= 256 else {
            throw Invalid.identity
        }
        let role: String
        switch row.event {
        case "message":
            guard ["user", "assistant"].contains(row.role ?? ""), row.historyActivityKind == nil else {
                throw Invalid.role
            }
            role = row.role!
        case "history_activity":
            guard row.role == "assistant", row.historyPartial == true,
                  ["thinking", "tool_call", "tool_output"].contains(row.historyActivityKind ?? "") else {
                throw Invalid.activity
            }
            role = "history_activity"
        default: throw Invalid.event
        }
        var message = CommandemChat.ChatMessage(role: role, text: row.text ?? "",
            timestamp: parseEventTS(row.ts), historical: true)
        if let id { message.id = id }
        message.sourceID = row.sourceID
        message.recordRevision = row.recordRevision
        message.messageBodyTruncated = row.messageBodyTruncated ?? false
        message.historyPartial = row.historyPartial ?? false
        message.historyActivityKind = row.historyActivityKind ?? ""
        message.toolID = row.toolID ?? ""
        message.toolName = row.tool ?? ""
        message.toolInput = row.toolInput ?? ""
        message.filePath = row.filePath ?? ""
        message.historyReportedError = row.toolError ?? false
        // Never populate live toolResult/toolError from a partial historic activity.
        // Its typed kind and independent correlation are preserved for display.
        return message
    }

    /// Initial replay and fetched pages use the same source identity. Revisions
    /// update the existing UUID; equal text from another source remains distinct.
    static func messages(_ rows: [HistoryPageWire.Row], preserving existing: [CommandemChat.ChatMessage]) throws
        -> [CommandemChat.ChatMessage] {
        var identities: [String: UUID] = [:]
        for message in existing where !message.sourceID.isEmpty {
            guard identities[message.sourceID] == nil else { throw Invalid.identity }
            identities[message.sourceID] = message.id
        }
        var seen = Set<String>()
        return try rows.map { row in
            guard seen.insert(row.sourceID).inserted else { throw Invalid.identity }
            return try message(row, preserving: identities[row.sourceID])
        }
    }

    nonisolated static func activityTitle(_ message: CommandemChat.ChatMessage) -> String {
        switch message.historyActivityKind {
        case "thinking": return "Thinking (partial history)"
        case "tool_call":
            return message.toolName.isEmpty ? "Tool call (partial history)"
                : "Tool call: \(message.toolName) (partial history)"
        case "tool_output": return "Tool output (partial history)"
        default: return "Partial history activity"
        }
    }

    nonisolated static func activityText(_ message: CommandemChat.ChatMessage) -> String {
        let body = message.historyActivityKind == "tool_call" ? message.toolInput : message.text
        return body.isEmpty ? "This source record contains no display text." : body
    }
}
