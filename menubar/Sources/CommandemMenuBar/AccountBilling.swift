import Foundation

/// Mirrors contract/vocab.json `account_billing_kinds` (internal/agentaccount
/// `BillingKinds`): which meter a signed-in profile spends, as reported in the
/// `billing_kind` field of `model --check-account`.
enum AccountBillingKindVocab: String, CaseIterable {
    case subscription
    case apiCredits = "api_credits"
    case unknown

    /// Short label shown beside a profile name; nil when Go could not tell.
    var label: String? {
        switch self {
        case .subscription: return "Subscription"
        case .apiCredits: return "API credits"
        case .unknown: return nil
        }
    }

    /// Reads `billing_kind` from a check-account report. A signed-out profile,
    /// a missing field or a value this build does not know is nil, never a
    /// guessed neighbor.
    static func from(checkAccountOutput text: String) -> AccountBillingKindVocab? {
        struct Report: Decodable { let logged_in: Bool?; let billing_kind: String? }
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(text.utf8)),
              report.logged_in == true,
              let raw = report.billing_kind else { return nil }
        return AccountBillingKindVocab(rawValue: raw)
    }
}

/// Which meter each account profile spends, learned from background
/// `model --check-account` runs (no model request). In memory only, so the
/// profile menu and the account view read it without running anything; a
/// profile that has not been checked this launch simply shows no label.
@MainActor
enum AccountBillingStore {
    typealias Runner = @MainActor (String?, [String]) async -> CommandemExec.Result

    /// Providers whose check-account reports billing_kind.
    static let providers = ["claude", "codex"]
    private(set) static var kinds: [String: AccountBillingKindVocab] = [:]

    nonisolated static func key(_ provider: String, _ account: String) -> String {
        provider + "/" + (account.isEmpty ? "default" : account)
    }

    static func kind(provider: String, account: String) -> AccountBillingKindVocab? {
        kinds[key(provider, account)]
    }

    /// Records one check result. A failed or signed-out check forgets the
    /// profile's label so a stale "API credits" is never shown after logout.
    static func record(_ result: CommandemExec.Result, provider: String, account: String) {
        let kind = result.ok ? AccountBillingKindVocab.from(checkAccountOutput: result.output) : nil
        kinds[key(provider, account)] = kind
    }

    /// Checks each profile in turn (one subprocess at a time, off the render
    /// path). Callers pass the account list they already hold.
    static func refresh(provider: String, accounts: [String], commandemPath: String?,
                        runner: Runner? = nil) async {
        guard providers.contains(provider), commandemPath != nil else { return }
        let run: Runner = runner ?? { path, arguments in
            await CommandemExec.capture(commandemPath: path, arguments)
        }
        for account in accounts {
            guard !Task.isCancelled else { return }
            let result = await run(commandemPath, ProviderAccountView.checkArguments(provider, account: account))
            record(result, provider: provider, account: account)
        }
    }

#if DEBUG
    static func resetForTesting(_ seed: [String: AccountBillingKindVocab] = [:]) { kinds = seed }
#endif
}
