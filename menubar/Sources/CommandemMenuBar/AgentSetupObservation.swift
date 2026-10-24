import Foundation

/// Projects existing Go setup evidence without probing, storing credentials, or
/// interpreting a returned fix as a command. CLI, account and catalog evidence
/// stay independent: an API key or old failed run cannot certify a native CLI.
enum AgentSetupObservation {
    enum CLIAvailability: Equatable { case unknown, available, missing }
    enum AccountState: Equatable {
        case notChecked, checkPassed, signedOut, authenticationFailed, configurationOnly, unavailable
    }
    enum CatalogState: Equatable { case notChecked, available, unavailable }

    struct Snapshot: Equatable {
        let provider: String
        let profile: String
        var cli: CLIAvailability
        var account: AccountState
        var catalog: CatalogState
        let reason: String
        let checkedAt: Date?

        init(provider: String, profile: String, cli: CLIAvailability = .unknown,
             account: AccountState = .notChecked, catalog: CatalogState = .notChecked,
             reason: String = "not_checked", checkedAt: Date? = nil) {
            self.provider = provider
            self.profile = profile
            self.cli = cli
            self.account = account
            self.catalog = catalog
            self.reason = reason
            self.checkedAt = checkedAt
        }
    }

    static func unavailable(provider: String, profile: String) -> Snapshot {
        Snapshot(provider: provider, profile: profile, account: .unavailable, reason: "check_unavailable")
    }

    /// Only stdout from an admitted `setup --json --only agent.vendor.profile`
    /// belongs here. Transport failures remain the caller's responsibility.
    static func setup(_ output: String, provider: String, profile: String) -> Snapshot {
        func rejected(_ reason: String) -> Snapshot {
            Snapshot(provider: provider, profile: profile, account: .unavailable, reason: reason)
        }
        guard ["claude", "codex", "gemini"].contains(provider),
              let match = profile.range(of: "^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$", options: .regularExpression),
              match == (profile.startIndex..<profile.endIndex) else {
            return rejected("unsupported_target")
        }
        guard let report = try? JSONDecoder().decode(SetupReport.self, from: Data(output.utf8)) else {
            return rejected("invalid_report")
        }
        guard report.schemaVersion == 1, report.inventoryScope == "agents" else {
            return rejected("unsupported_report")
        }
        // An exact selector has one observation. Do not hide a duplicate or
        // borrow another Profile's result when its own observation is absent.
        guard report.items.count == 1, let item = report.items.first else {
            return rejected("observation_count_invalid")
        }
        guard item.id == "agent.\(provider).\(profile)", item.kind == "agent",
              item.vendor == provider, item.profile == profile else {
            return rejected("observation_target_mismatch")
        }
        let expectedProbe: String
        switch provider {
        case "claude": expectedProbe = "claude auth status --json"
        case "codex": expectedProbe = "codex login status"
        default: expectedProbe = "selected profile settings"
        }
        guard item.evidence.free, item.evidence.probe == expectedProbe,
              let checkedAt = observationDate(item.evidence.checkedAt),
              ["unknown", "ok", "auth_failed", "ambiguous"].contains(item.evidence.lastRealUseState) else {
            return rejected("observation_evidence_invalid")
        }
        func observed(_ account: AccountState, cli: CLIAvailability = .unknown) -> Snapshot {
            Snapshot(provider: provider, profile: profile, cli: cli, account: account,
                     reason: item.reason, checkedAt: checkedAt)
        }
        if item.state == "needs_attention", item.reason == "last_real_use_auth_failed",
           item.evidence.lastRealUseState == "auth_failed" {
            return observed(.authenticationFailed)
        }
        // Go's last-real-use failure/ambiguity overrides the native probe.
        // Contradictory positive fixtures cannot erase that distinction.
        guard item.evidence.lastRealUseState != "auth_failed",
              item.evidence.lastRealUseState != "ambiguous" else {
            return rejected("observation_evidence_conflict")
        }
        if provider == "claude" || provider == "codex" {
            if item.state == "ok", item.reason == "native_status_signed_in" {
                return observed(.checkPassed, cli: .available)
            }
            if item.state == "needs_setup", item.reason == "native_status_signed_out" {
                return observed(.signedOut, cli: .available)
            }
        }
        if provider == "gemini", item.state == "unknown", item.reason == "profile_configured",
           item.configured == true {
            return observed(.configurationOnly)
        }
        let unknownReasons = ["probe_timeout", "probe_failed", "probe_unavailable", "probe_output_invalid",
                              "probe_cancelled", "probe_unknown", "profile_configuration_unknown"]
        if item.state == "unknown", unknownReasons.contains(item.reason) {
            return observed(.unavailable)
        }
        return rejected("observation_state_unknown")
    }

    /// `doctor --deps --json` has a dedicated Claude executable row. Its
    /// OpenAI/Gemini rows combine API and CLI paths, so they cannot certify a
    /// selected native executable. Human detail/fix text is never parsed.
    static func dependencies(_ output: String, provider: String) -> CLIAvailability {
        guard provider == "claude",
              let report = try? JSONDecoder().decode(DependencyReport.self, from: Data(output.utf8)) else {
            return .unknown
        }
        let matching = report.deps.filter { $0.name == "claude" }
        guard matching.count == 1, let item = matching.first, item.required else { return .unknown }
        switch (item.status, item.ok) {
        case ("ok", true): return .available
        case ("missing", false): return .missing
        default: return .unknown
        }
    }

    private static func observationDate(_ value: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let date = formatter.date(from: value) { return date }
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.date(from: value)
    }

    private struct SetupReport: Decodable {
        let schemaVersion: Int
        let inventoryScope: String
        let items: [SetupItem]
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", inventoryScope = "inventory_scope", items
        }
    }
    private struct SetupItem: Decodable {
        let id: String
        let kind: String
        let vendor: String
        let profile: String
        let state: String
        let reason: String
        let configured: Bool?
        let evidence: SetupEvidence
    }
    private struct SetupEvidence: Decodable {
        let probe: String
        let free: Bool
        let checkedAt: String
        let lastRealUseState: String
        enum CodingKeys: String, CodingKey {
            case probe, free, checkedAt = "checked_at", lastRealUseState = "last_real_use_state"
        }
    }
    private struct DependencyReport: Decodable { let deps: [DependencyItem] }
    private struct DependencyItem: Decodable {
        let name: String
        let ok: Bool
        let status: String
        let required: Bool
        let detail: String
    }
}
