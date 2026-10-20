import Foundation

/// Content-free projection of `commandem privacy evaluate`. The composer keeps
/// this deliberately small: users need to see the project classification,
/// selected Profile, and provider posture before Send, but no scan details or
/// matched material should ever cross into SwiftUI state.
struct PrivacyPreflight: Equatable {
    enum Availability: Equatable { case checked, checking, unavailable, failed }
    let availability: Availability
    let classification: String
    let account: String
    let posture: String
    let decision: String
    let reason: String
    let retentionLevel: String
    let retentionReason: String
    let unknowns: [String]
    let modeDecisions: [String: String]

    init(classification: String, account: String, posture: String,
         decision: String, reason: String, retentionLevel: String = "unknown",
         retentionReason: String = "Retention capability was not reported by this Commandem build.",
         unknowns: [String] = [], modeDecisions: [String: String] = [:],
         availability: Availability = .checked) {
        self.availability = availability
        self.classification = classification
        self.account = account
        self.posture = posture
        self.decision = decision
        self.reason = reason
        self.retentionLevel = retentionLevel
        self.retentionReason = retentionReason
        self.unknowns = unknowns
        self.modeDecisions = modeDecisions
    }

    var compactLabel: String {
        guard availability == .checked else { return "Preview not checked" }
        return [classification, account, posture]
            .map(Self.display)
            .joined(separator: " · ")
    }

    /// Header-sized privacy state. The Profile is already a neighboring
    /// control, so repeating it here spent scarce horizontal space without
    /// adding information. The full three-part evidence stays in compactLabel
    /// for the tooltip and Privacy details.
    ///
    /// Posture is omitted when (owner request) (owner, 2026-10-06: it read as dead
    /// weight sitting in the one row glanced at constantly). For a consumer
    /// subscription account (not an API key), the provider's own data-use
    /// setting is not programmatically readable at all -- see
    /// provider_postures.json -- so "Unknown" is not a transient gap, it is
    /// the PERMANENT state for that whole account type. Showing it as a
    /// resolved-looking two-part label every time implied there was
    /// something to learn by reading it; there wasn't. The full caveat
    /// (including the explicit "Unknown" wording) still reaches the user
    /// via explanation(for:) in the tooltip and Privacy settings -- this
    /// only stops repeating it as always-visible chrome.
    var toolbarLabel: String {
        switch availability {
        case .checking: return "Privacy: Checking…"
        case .unavailable: return "Privacy: Unavailable"
        case .failed: return "Privacy: Check failed"
        case .checked: break
        }
        if !allowsLaunch { return "Privacy: Blocked" }
        let parts = [classification] + (posture == "unknown" ? [] : [posture])
        return parts.map(Self.display).joined(separator: " · ")
    }

    func toolbarLabel(for mode: PrivacyMode) -> String {
        guard availability == .checked else { return toolbarLabel }
        return allows(mode) ? toolbarLabel : "Privacy: Blocked"
    }

    var allowsLaunch: Bool { availability == .checked && decision == "allow" }

    func allows(_ mode: PrivacyMode) -> Bool {
        guard availability == .checked else { return false }
        let modeAllows = (modeDecisions[mode.rawValue] ?? decision) == "allow"
        return modeAllows && (mode == .standard || retentionLevel == "supported")
    }

    // Menu capability is not launch permission. For an unavailable preview,
    // preserve the old nil-preview provider fallback without changing mode.
    func menuAllows(_ mode: PrivacyMode, agent: String) -> Bool {
        availability == .checked ? allows(mode) : mode.isSupported(agent: agent)
    }

    func showsWarning(for mode: PrivacyMode) -> Bool {
        availability == .failed || availability == .unavailable
            || (availability == .checked && !allows(mode))
    }

    static func checking(account: String) -> PrivacyPreflight {
        PrivacyPreflight(classification: "unknown", account: account, posture: "unknown",
            decision: "unknown", reason: "Checking the privacy preview. The privacy gate still checks when you send.",
            availability: .checking)
    }

    static func unavailable(account: String) -> PrivacyPreflight {
        PrivacyPreflight(classification: "unknown", account: account, posture: "unknown",
            decision: "unknown", reason: "The Commandem CLI is not available for a privacy preview. The privacy gate still checks when you send.",
            availability: .unavailable)
    }

    static func failed(account: String) -> PrivacyPreflight {
        PrivacyPreflight(classification: "unknown", account: account, posture: "unknown",
            decision: "unknown", reason: "The privacy preview could not be checked. The privacy gate still checks when you send.",
            availability: .failed)
    }

    func explanation(for mode: PrivacyMode) -> String {
        guard availability == .checked else { return reason }
        var parts = [reason]
        if mode.usesEphemeralRetention { parts.append(retentionReason) }
        if !unknowns.isEmpty {
            parts.append("Unknown: " + unknowns.map(Self.display).joined(separator: ", ") + ".")
        }
        return parts.joined(separator: " ")
    }

    static func fetch(commandemPath: String?, project: String,
                      agent: String, account: String,
                      privacyMode: PrivacyMode = .standard) async -> PrivacyPreflight? {
        guard let commandemPath, !commandemPath.isEmpty else {
            return PrivacyPreflight.unavailable(account: account)
        }
        guard !Task.isCancelled else { return PrivacyPreflight.failed(account: account) }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["privacy", "evaluate", project, "--agent", agent,
             "--account", account, "--mode", privacyMode.rawValue, "--json"],
            timeout: 20)
        // A privacy refusal intentionally exits 3 while still returning the
        // complete content-free JSON decision on stdout.
        guard !Task.isCancelled, result.ok || result.exitCode == 3 else {
            return PrivacyPreflight.failed(account: account)
        }
        // Decode without logging raw subprocess output or decoder diagnostics.
        // A schema failure has a fixed, content-free UI explanation.
        guard let payload = try? JSONDecoder().decode(Payload.self, from: Data(result.output.utf8)),
              let posture = payload.posture, !posture.status.isEmpty,
              let decision = payload.decision,
              ["allow", "require_ack", "block"].contains(decision.decision) else {
            return PrivacyPreflight.failed(account: account)
        }
        return PrivacyPreflight(
            classification: payload.policy.classification.isEmpty ? "internal" : payload.policy.classification,
            account: payload.account.isEmpty ? account : payload.account,
            posture: posture.status,
            decision: decision.decision,
            reason: decision.reason,
            retentionLevel: payload.retention?.level
                ?? (agent == "claude" ? "supported" : "unsupported"),
            retentionReason: payload.retention?.reason
                ?? "Retention capability was not reported by the installed Commandem CLI.",
            unknowns: payload.unknowns ?? [],
            modeDecisions: payload.modeDecisions?.mapValues(\.decision) ?? [:])
    }

    private static func display(_ raw: String) -> String {
        raw.replacingOccurrences(of: "_", with: " ")
            .split(separator: " ")
            .map { $0.prefix(1).uppercased() + $0.dropFirst() }
            .joined(separator: " ")
    }

    private struct Payload: Decodable {
        let policy: Policy
        let account: String
        let posture: Posture?
        let decision: Decision?
        let retention: Retention?
        let unknowns: [String]?
        let modeDecisions: [String: Decision]?

        enum CodingKeys: String, CodingKey {
            case policy, account, posture, decision, retention, unknowns
            case modeDecisions = "mode_decisions"
        }
    }
    private struct Policy: Decodable { let classification: String }
    private struct Posture: Decodable { let status: String }
    private struct Decision: Decodable {
        let decision: String
        let reason: String
    }
    private struct Retention: Decodable {
        let level: String
        let reason: String
    }
}

/// A preview publication belongs to this exact selection, never to a chat
/// permission. A fresh ticket also separates two requests for the same route.
struct PrivacyPreviewRequest: Equatable {
    let commandemPath: String?
    let project: String
    let agent: String
    let account: String
    let privacyMode: PrivacyMode

    static func == (lhs: Self, rhs: Self) -> Bool {
        let samePath: Bool
        switch (lhs.commandemPath, rhs.commandemPath) {
        case (nil, nil): samePath = true
        case let (left?, right?): samePath = left.utf8.elementsEqual(right.utf8)
        default: samePath = false
        }
        return samePath && lhs.project.utf8.elementsEqual(rhs.project.utf8)
            && lhs.agent.utf8.elementsEqual(rhs.agent.utf8)
            && lhs.account.utf8.elementsEqual(rhs.account.utf8)
            && lhs.privacyMode == rhs.privacyMode
    }
}

struct PrivacyPreviewState {
    private(set) var request: PrivacyPreviewRequest?
    private(set) var result: PrivacyPreflight?
    private var ticket = UUID()

    init() {}

    mutating func begin(_ request: PrivacyPreviewRequest) -> UUID {
        self.request = request
        result = nil
        ticket = UUID()
        return ticket
    }

    func presentation(for request: PrivacyPreviewRequest) -> PrivacyPreflight {
        guard let path = request.commandemPath, !path.isEmpty else {
            return PrivacyPreflight.unavailable(account: request.account)
        }
        guard self.request == request, let result else {
            return PrivacyPreflight.checking(account: request.account)
        }
        return result
    }

    mutating func finish(_ result: PrivacyPreflight?, for request: PrivacyPreviewRequest,
                         ticket: UUID, cancelled: Bool) {
        guard !cancelled, self.request == request, self.ticket == ticket else { return }
        self.result = result ?? PrivacyPreflight.failed(account: request.account)
    }
}
