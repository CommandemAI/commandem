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
    case restartBrief = "restart_brief"

    /// The reasons that are probes (Mission 1142): Commandem's own automatic continues and retries. Their caption
    /// carries the brand noun from the vocab; the rest keep "Automatic".
    private var probeDetail: String? {
        switch self {
        case .idleContinue: return "idle"
        case .quotaResume: return "limit reset"
        case .reconnect: return "restart"
        case .providerRetry: return "retry"
        default: return nil
        }
    }

    private var plainDetail: String {
        switch self {
        case .operatorNote: return "operator note"
        case .idleContinue: return "idle continuation"
        case .quotaResume: return "usage-limit retry"
        case .contextRetry: return "context retry"
        case .reconnect: return "connection retry"
        case .restoredMessage: return "restored queued message"
        case .providerRetry: return "provider retry"
        case .routedMessage: return "routed message"
        case .deferredMessage: return "deferred message"
        case .restartBrief: return "restart brief"
        }
    }

    var caption: String {
        if let detail = probeDetail { return ProbeVocab.singular.capitalized + " \u{00B7} " + detail }
        return "Automatic \u{00B7} " + plainDetail
    }

    /// What VoiceOver reads: descriptive, not the compact visible label.
    var accessibilityCaption: String {
        probeDetail == nil ? caption : "Automatic message from a \(ProbeVocab.singular): " + plainDetail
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
        var accessibilityCaption: String? = nil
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
            return Presentation(caption: known.caption, accessibilityCaption: known.accessibilityCaption,
                body: displayBody(payloadBody(text, known: known), reason: known),
                reportedByReplayMarker: false, reason: known)
        }
        if historical, let marker = reportedMarker(text) {
            return Presentation(caption: marker.reason.caption + " (reported, unverified)",
                accessibilityCaption: marker.reason.accessibilityCaption + " (reported, unverified)",
                body: marker.body, reportedByReplayMarker: true, reason: marker.reason)
        }
        return Presentation(caption: nil, body: hidingAdmiralAddress(text), reportedByReplayMarker: false)
    }

    /// The owner's turn without the routing mention `AdmiralTab.addressed`
    /// adds to every turn typed in the Admiral tab. Display only: the stored
    /// and sent text keep it. Bracketed forms (owner-step posts, project
    /// handoffs) are matched on the prefix elsewhere and stay as they are.
    static func hidingAdmiralAddress(_ text: String) -> String {
        let prefix = "@\(AdmiralBranding.name) "
        guard text.hasPrefix(prefix) else { return text }
        let rest = text.dropFirst(prefix.count)
        guard !rest.isEmpty, rest.first != "[" else { return text }
        return String(rest)
    }
}
