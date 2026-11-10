import Foundation

/// A saved source preview is not necessarily cheap enough for a native reading
/// window. Clip only an already bounded message preview; keep its raw wire body,
/// source ID and revision outside this display copy unchanged. Unknown larger
/// payloads never acquire this exception.
@MainActor
enum HistorySourceDisplayClipping {
    static func applying(to original: CommandemChat.ChatMessage) -> CommandemChat.ChatMessage {
        guard original.historical, !original.sourceID.isEmpty,
              ["user", "assistant"].contains(original.role),
              original.text.utf8.count <= 64_000, original.text.unicodeScalars.count <= 16_000,
              ChatHistoryReadingCost.cost(original) > HistoryReadingWindow.maximumPaintedCost else { return original }
        let notice = "\n[Saved preview clipped for this view; source identity is unchanged.]"
        let budget = 8_000 - notice.utf8.count - 40
        var prefix = "", cost = 0
        for scalar in original.text.unicodeScalars {
            let part = String(scalar)
            let increment = part.utf8.count + (scalar.value == 10 ? 40 : 0)
            guard increment <= budget - cost else { break }
            prefix += part; cost += increment
        }
        var result = original
        result.text = prefix + notice
        result.messageBodyTruncated = true
        return result
    }
}
