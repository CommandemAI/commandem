import Foundation

/// A source fragment is a navigation unit, not a claim of a complete tool run.
/// Only validated saved activity participates. Live rows and conversation keep
/// their own units. The renderer independently seals the actual folded output.
enum SavedHistoryReadingUnits {
    static let maximumFragmentRows = 400
    /// What one folded run (2+ saved steps, or 2+ reasoning records) is charged in the reading budget.
    /// An inline expansion must fit it (NoteLookCaps.savedInlineChars), or an expanded reading document
    /// outgrows the budget its window was selected against.
    static let foldedRunAllowance = 1_024
    struct Unit {
        let range: Range<Int>
        let cost: Int
    }

    static func activity(_ message: CommandemChat.ChatMessage) -> String? {
        guard message.historical, message.role == "history_activity" else { return nil }
        switch message.historyActivityKind {
        case "tool_call", "tool_output": return message.historyActivityKind
        case "thinking": return message.text.isEmpty ? "thinking_empty" : "thinking"
        default: return nil
        }
    }
    static func activity(_ row: HistoryPageWire.Row) -> String? {
        guard row.historical, row.event == "history_activity" else { return nil }
        switch row.historyActivityKind {
        case "tool_call", "tool_output": return row.historyActivityKind
        case "thinking": return (row.text ?? "").isEmpty ? "thinking_empty" : "thinking"
        default: return nil
        }
    }
    @MainActor static func entries(_ messages: [CommandemChat.ChatMessage]) -> [HistoryReadingWindow.Entry] {
        messages.map { .init(id: $0.id, cost: ChatHistoryReadingCost.cost($0), activity: activity($0)) }
    }
    static func make(_ entries: [HistoryReadingWindow.Entry]) -> [Unit] {
        var units: [Unit] = [], at = 0
        while at < entries.count {
            guard entries[at].activity != nil else {
                units.append(.init(range: at..<(at + 1), cost: entries[at].cost)); at += 1; continue
            }
            var end = at + 1
            while end < entries.count, entries[end].activity != nil { end += 1 }
            var count = (end - at - 1) % maximumFragmentRows + 1
            while at < end {
                let next = at + count, range = at..<next
                let tools = range.filter { ["tool_call", "tool_output"].contains(entries[$0].activity ?? "") }
                let thinking = range.filter { ["thinking", "thinking_empty"].contains(entries[$0].activity ?? "") }
                // Conservative folded-header allowance. A single readable
                // reasoning row retains the existing full preview cost.
                let toolCost = tools.count >= 2 ? foldedRunAllowance : (tools.first.map { entries[$0].cost } ?? 0)
                let reasoningCost = thinking.count >= 2 || thinking.contains(where: { entries[$0].activity == "thinking_empty" })
                    ? foldedRunAllowance : (thinking.first.map { entries[$0].cost } ?? 0)
                let sum = toolCost.addingReportingOverflow(reasoningCost)
                units.append(.init(range: range, cost: sum.overflow ? Int.max : sum.partialValue))
                at = next; count = maximumFragmentRows
            }
        }
        return units
    }
    static func bounded(_ entries: [HistoryReadingWindow.Entry]) -> Bool {
        guard entries.allSatisfy({ $0.cost >= 0 }), !entries.isEmpty, entries.count <= HistoryReadingWindow.maximumPaintedSourceRows,
              Set(entries.map(\.id)).count == entries.count else { return false }
        let units = make(entries)
        guard units.count <= HistoryReadingWindow.maximumPaintedRows else { return false }
        var total = 0
        for unit in units {
            guard unit.cost >= 0, unit.cost <= HistoryReadingWindow.maximumPaintedCost - total else { return false }
            total += unit.cost
        }
        return true
    }
    static func window(_ entries: [HistoryReadingWindow.Entry], newest: Bool, unitLimit: Int = 60, budget: Int = 12_000) -> Range<Int>? {
        guard !entries.isEmpty else { return nil }
        let units = make(entries), ordered = newest ? Array(units.reversed()) : units
        var low = newest ? entries.count : 0, high = low, cost = 0, count = 0
        let limit = max(0, unitLimit)
        let budget = max(0, min(budget, HistoryReadingWindow.maximumPaintedCost))
        for unit in ordered {
            guard count < limit, unit.range.count <= HistoryReadingWindow.maximumPaintedSourceRows - (high - low),
                  unit.cost >= 0, unit.cost <= budget - cost else { break }
            low = min(low, unit.range.lowerBound); high = max(high, unit.range.upperBound)
            cost += unit.cost; count += 1
        }
        return low < high ? low..<high : nil
    }
}
