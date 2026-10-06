import Foundation

/// Content-free projection of `commandem privacy evaluate`. The composer keeps
/// this deliberately small: users need to see the project classification,
/// selected Profile, and provider posture before Send, but no scan details or
/// matched material should ever cross into SwiftUI state.
struct PrivacyPreflight: Equatable {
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
         unknowns: [String] = [], modeDecisions: [String: String] = [:]) {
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
        [classification, account, posture]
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
        if !allowsLaunch { return "Privacy: Blocked" }
        let parts = [classification] + (posture == "unknown" ? [] : [posture])
        return parts.map(Self.display).joined(separator: " · ")
    }

    func toolbarLabel(for mode: PrivacyMode) -> String {
        allows(mode) ? toolbarLabel : "Privacy: Blocked"
    }

    var allowsLaunch: Bool { decision == "allow" }

    func allows(_ mode: PrivacyMode) -> Bool {
        let modeAllows = (modeDecisions[mode.rawValue] ?? decision) == "allow"
        return modeAllows && (mode == .standard || retentionLevel == "supported")
    }

    func explanation(for mode: PrivacyMode) -> String {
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
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["privacy", "evaluate", project, "--agent", agent,
             "--account", account, "--mode", privacyMode.rawValue, "--json"],
            timeout: 20)
        // A privacy refusal intentionally exits 3 while still returning the
        // complete content-free JSON decision on stdout.
        guard result.ok || result.exitCode == 3,
              let data = result.output.data(using: .utf8),
              let payload = decodeJSON(Payload.self, from: data,
                                       context: "composer privacy preflight"),
              let posture = payload.posture,
              let decision = payload.decision else { return nil }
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
