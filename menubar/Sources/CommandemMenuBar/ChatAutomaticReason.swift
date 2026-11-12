import Foundation

/// Presentation provenance. Never pending-work, privacy, or approval authority.
enum ChatAutomaticReason: String, Codable, Hashable {
    case operatorNote = "operator_note"
    case idleContinue = "idle_continue"
    case quotaResume = "quota_resume"
    case contextRetry = "context_retry"
    case reconnect = "reconnect"
    case restoredMessage = "restored_message"
    case providerRetry = "provider_retry"
    case routedMessage = "routed_message"
    case deferredMessage = "deferred_message"

    var caption: String {
        let detail: String
        switch self {
        case .operatorNote: detail = "operator note"
        case .idleContinue: detail = "idle continuation"
        case .quotaResume: detail = "usage-limit retry"
        case .contextRetry: detail = "context retry"
        case .reconnect: detail = "connection retry"
        case .restoredMessage: detail = "restored queued message"
        case .providerRetry: detail = "provider retry"
        case .routedMessage: detail = "routed message"
        case .deferredMessage: detail = "deferred message"
        }
        return "Automatic · " + detail
    }

    var wirePrefix: String { "⟳ commandem automatic v1: " + rawValue + "\n\n" }

    struct ReportedMarker {
        let reason: ChatAutomaticReason
        let body: String
    }

    static func reportedMarker(_ text: String) -> ReportedMarker? {
        let stem = "⟳ commandem automatic v1: "
        guard text.hasPrefix(stem), let boundary = text.range(of: "\n\n") else { return nil }
        let token = String(text[..<boundary.lowerBound].dropFirst(stem.count))
        guard let reason = ChatAutomaticReason(rawValue: token) else { return nil }
        let body = String(text[boundary.upperBound...])
        guard !body.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return ReportedMarker(reason: reason, body: body)
    }

    /// Only called at an actual sender using its structured provenance.
    /// Never inspect raw owner text to decide whether it is already wrapped.
    static func envelope(_ text: String, reason: ChatAutomaticReason?) -> String {
        guard let reason else { return text }
        return reason.wirePrefix + text
    }

    /// Transport unwrap only. Painting transforms must never rewrite a retry payload.
    static func payloadBody(_ text: String, known: ChatAutomaticReason?) -> String {
        guard let known, let marker = reportedMarker(text), marker.reason == known else { return text }
        return marker.body
    }

    // Preserve the existing compact idle budget/kind while stating Automatic once.
    private static func displayBody(_ body: String, reason: ChatAutomaticReason) -> String {
        let compactPrefix = "⟳ auto-continue"
        if reason == .idleContinue, body.hasPrefix(compactPrefix) {
            let detail = String(body.dropFirst(compactPrefix.count))
            return detail.hasPrefix(": ") ? String(detail.dropFirst(2)) : detail.trimmingCharacters(in: .whitespaces)
        }
        return body
    }

    struct Presentation {
        let caption: String?
        let body: String
        let reportedByReplayMarker: Bool
        /// The recognised reason (known live, or reported by a history marker).
        var reason: ChatAutomaticReason? = nil
    }

    static func presentation(role: String, known: ChatAutomaticReason?, historical: Bool,
                             text: String) -> Presentation {
        guard role == "user" else {
            return Presentation(caption: nil, body: text, reportedByReplayMarker: false)
        }
        if let known {
            return Presentation(caption: known.caption,
                body: displayBody(payloadBody(text, known: known), reason: known),
                reportedByReplayMarker: false, reason: known)
        }
        if historical, let marker = reportedMarker(text) {
            return Presentation(caption: marker.reason.caption + " (reported, unverified)",
                body: marker.body, reportedByReplayMarker: true, reason: marker.reason)
        }
        return Presentation(caption: nil, body: text, reportedByReplayMarker: false)
    }
}
