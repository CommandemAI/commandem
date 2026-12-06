import Foundation

/// The "Retry now" control line for a reconnect wait. The proxy tags each wait
/// with a `reconnect_generation` token on its `reconnecting` event; the app
/// sends the token it last stored back beside `retry_now`, so a click made for
/// an earlier wait cannot skip a later one. Mirrors contract/vocab.json
/// `chat_reconnect_generation_field`.
enum ReconnectRetry {
    static let generationField = "reconnect_generation"

    /// The line to write for a click. `shown` is the generation the clicked
    /// banner was rendered for; `current` is the chat's live status. Nil means
    /// send nothing: no wait is active, or the click belongs to an earlier
    /// wait. An empty token on either side is the legacy, untagged retry.
    static func line(shown: String?, current: CommandemChat.ReconnectStatus?) -> Data? {
        guard let current else { return nil }
        let token = current.generation
        let clicked = shown ?? ""
        if token.isEmpty {
            // Untagged proxy: the legacy retry, only while a wait is active.
            return Data("{\"retry_now\":true}\n".utf8)
        }
        guard clicked == token else { return nil }
        let body: [String: Any] = ["retry_now": true, generationField: token]
        guard let data = try? JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]) else { return nil }
        return data + Data("\n".utf8)
    }
}
