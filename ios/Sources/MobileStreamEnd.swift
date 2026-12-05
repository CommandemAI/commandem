import Foundation

/// How a chat stream ended, in words for the owner (mobile audit item 9, Mission m-10ee9e67).
/// A transport error mid-reply, or a connection that closes before the turn's terminal event, must
/// read as an interrupted reply, not as a finished one.
enum MobileStreamEnd {
    static let interruptedPrefix = "The reply was interrupted. "
    static let closedEarly = "The connection closed before the reply finished."

    /// The notice to show, or nil when the turn ended normally or the owner stopped it.
    /// - sawTerminal: a `result` or `error` event arrived (the server said how the turn ended).
    static func notice(error: Error?, sawTerminal: Bool, cancelled: Bool) -> String? {
        if cancelled || (error as? URLError)?.code == .cancelled { return nil }
        if let error { return interruptedPrefix + MobileReadFailure.reason(for: error) }
        return sawTerminal ? nil : closedEarly
    }
}
