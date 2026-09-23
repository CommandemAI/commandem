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

    var compactLabel: String {
        [classification, account, posture]
            .map(Self.display)
            .joined(separator: " · ")
    }

    /// Header-sized privacy state. The Profile is already a neighboring
    /// control, so repeating it here spent scarce horizontal space without
    /// adding information. The full three-part evidence stays in compactLabel
    /// for the tooltip and Privacy details.
    var toolbarLabel: String {
        if !allowsLaunch { return "Privacy: Blocked" }
        return [classification, posture]
            .map(Self.display)
            .joined(separator: " · ")
    }

    var allowsLaunch: Bool { decision == "allow" }

    static func fetch(commandemPath: String?, project: String,
                      agent: String, account: String) async -> PrivacyPreflight? {
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["privacy", "evaluate", project, "--agent", agent,
             "--account", account, "--json"],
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
            reason: decision.reason)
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
    }
    private struct Policy: Decodable { let classification: String }
    private struct Posture: Decodable { let status: String }
    private struct Decision: Decodable {
        let decision: String
        let reason: String
    }
}
