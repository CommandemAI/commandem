import Foundation

/// Tells a safety REFUSAL apart from an ordinary chat error.
///
/// The distinction matters because the two get opposite treatment: an ordinary
/// error ("No conversation found with session ID") is a red row with a
/// Reconnect button, while a refusal routes to the recovery banner with its
/// own named next steps. Misclassifying either one strands the user.
///
/// This MIRRORS `agents.IsUsagePolicyRefusal` in internal/agents/refusal.go.
/// Both sides match the same phrases, and `ChatRefusalDetectorTests` asserts
/// the shared fixture so the two cannot drift -- the same cross-boundary
/// discipline as WireVocab.
///
/// The phrasing itself is an EXTERNAL contract we do not control; if Anthropic
/// rewords the notice, a miss costs the nicer banner, never correctness (the
/// error still surfaces through the ordinary path).
enum ChatRefusalDetector {
    /// Phrases that identify claude declining a request outright.
    /// Lowercase; matched case-insensitively as substrings.
    static let markers = [
        "usage policy",
        "unable to respond to this request",
    ]

    static func isUsagePolicyRefusal(_ message: String) -> Bool {
        guard !message.isEmpty else { return false }
        let low = message.lowercased()
        return markers.contains { low.contains($0) }
    }
}
