import Foundation

extension ChatEvent {
    /// The display subset deliberately excludes every live approval/permission
    /// field even if a malformed producer combines it with historical metadata.
    var historySourceRow: HistoryPageWire.Row? {
        guard historical == true, let sourceID, !sourceID.isEmpty,
              let recordRevision, !recordRevision.isEmpty else { return nil }
        return HistoryPageWire.Row(event: event, ts: ts, role: role, text: text,
            tool: tool, toolID: toolID, toolInput: toolInput, toolError: toolError,
            filePath: filePath, historical: true, sourceID: sourceID,
            recordRevision: recordRevision, messageBodyTruncated: messageBodyTruncated,
            historyPartial: historyPartial, historyActivityKind: historyActivityKind,
            stepCount: stepCount, earlierSteps: earlierSteps)
    }
}
