import Foundation

/// Process identity and presentation for the composer meter. The Profile
/// footer has its own default-account selection.
enum ComposerMeterAccount {
    static func displayed(tabAccount: String) -> String {
        AccountHeadroom.normalized(tabAccount)
    }

    static func processAccount(ledgerAccount: String? = nil, arguments: [String]) -> String {
        if let ledgerAccount, !ledgerAccount.isEmpty { return ledgerAccount }
        for i in arguments.indices {
            let argument = arguments[i]
            if argument == "--" { break }
            if argument == "--account" {
                let next = i + 1
                guard arguments.indices.contains(next), !arguments[next].hasPrefix("--") else { return "default" }
                return AccountHeadroom.normalized(arguments[next])
            }
            if argument.hasPrefix("--account=") {
                return AccountHeadroom.normalized(String(argument.dropFirst("--account=".count)))
            }
        }
        return "default"
    }

    static func scopedReading<T>(_ reading: T?, fetchedFor: String?, displaying account: String) -> T? {
        guard fetchedFor == account else { return nil }
        return reading
    }

    /// The weekly (7d) usage row for one account of one provider.
    static func weeklyRow(rows: [FleetUsageRow], provider: String, account: String) -> FleetUsageRow? {
        let want = AccountHeadroom.normalized(account)
        return rows.first { $0.provider == provider && $0.window == "7d"
            && AccountHeadroom.normalized($0.account ?? "default") == want }
    }

    /// The pane's usage and quota `.task(id:)`. A change of this string is what
    /// re-runs the fetch when the tab actually starts on a different account.
    static func fetchKey(kind: String, project: String, agent: String, tabAccount: String) -> String {
        "\(kind)|\(project)|\(agent)|\(tabAccount)"
    }
}
