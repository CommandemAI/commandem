import Foundation

/// Which account the usage meter shows. Owner request 2026-12-06: the meter
/// and profile footer follow the account chosen in the Profile default-account
/// picker; an open chat keeps its own account for work, and a tab on a
/// different account says so in a small secondary line.
enum ComposerMeterAccount {
    /// The account whose usage the strip displays.
    static func displayed(agent: String, tabAccount: String) -> String {
        AgentAccountPrefs.supports(agent) ? AgentAccountPrefs.global(agent: agent) : tabAccount
    }

    /// Secondary line naming the tab's own account when it differs from the
    /// displayed one, else nil.
    static func tabNote(agent: String, tabAccount: String) -> String? {
        let shown = displayed(agent: agent, tabAccount: tabAccount)
        guard AccountHeadroom.normalized(shown) != AccountHeadroom.normalized(tabAccount) else { return nil }
        return "chat \(AccountHeadroom.normalized(tabAccount))"
    }

    /// The weekly (7d) usage row for one account of one provider.
    static func weeklyRow(rows: [FleetUsageRow], provider: String, account: String) -> FleetUsageRow? {
        let want = AccountHeadroom.normalized(account)
        return rows.first { $0.provider == provider && $0.window == "7d"
            && AccountHeadroom.normalized($0.account ?? "default") == want }
    }

    /// The pane's usage and quota `.task(id:)`. A change of this string is what
    /// re-runs the fetch, so it must change when the selected default does.
    static func fetchKey(kind: String, project: String, agent: String, tabAccount: String) -> String {
        "\(kind)|\(project)|\(agent)|\(tabAccount)"
    }

    /// Whether `.commandemAgentAccountChanged` for `changedAgent` makes this
    /// pane re-resolve its meter (the pane bumps a nonce when this is true).
    static func refetchesOnAccountChange(changedAgent: String?, paneAgent: String) -> Bool {
        changedAgent == nil || changedAgent == paneAgent
    }
}
