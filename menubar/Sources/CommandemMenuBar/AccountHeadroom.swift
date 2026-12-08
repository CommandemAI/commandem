import Foundation

/// Which other accounts of a provider can take over when one hits its usage
/// limit (Mission m-a69a1f23). Pure over rows the app already holds
/// (`AccountUsageStore`); no probe, no subprocess, safe in a render path.
enum AccountHeadroom {
    enum Level: Equatable { case has, none, unknown }

    /// Providers whose usage Commandem cannot read as a percentage. Hard-coded
    /// here and nowhere else: the data cannot tell "does not report" from "has
    /// not captured yet" (Claude rows can also carry no percentage),
    /// so deciding from the rows alone would treat an uncaptured Claude account
    /// as free. Pinned by a test; widen it only with evidence from the verb.
    static let providersWithoutReportedUsage: Set<String> = ["antigravity", "gemini", "acp:copilot"]

    static func reportsUsage(_ provider: String) -> Bool {
        !providersWithoutReportedUsage.contains(provider)
    }

    static func normalized(_ account: String?) -> String {
        guard let account, !account.isEmpty else { return "default" }
        return account
    }

    /// Reporting-provider rule. `has` needs a fresh row and every row ok or
    /// near; any row at its limit is `none`; everything else is `unknown`.
    static func level(rows: [FleetUsageRow], provider: String, account: String) -> Level {
        let mine = ProfileUsageText.subscriptionRows(rows, provider: provider, account: normalized(account))
        if mine.contains(where: { $0.limitState == .at }) { return .none }
        guard !mine.isEmpty, mine.contains(where: { $0.cacheState == .fresh }),
              mine.allSatisfy({ $0.limitState == .ok || $0.limitState == .near }) else { return .unknown }
        return .has
    }

    /// A limit record that has not lifted: a row at its limit whose reset is
    /// still ahead. A record with no readable reset counts as active.
    static func hasActiveLimit(rows: [FleetUsageRow], provider: String, account: String, now: Date) -> Bool {
        ProfileUsageText.subscriptionRows(rows, provider: provider, account: normalized(account)).contains { row in
            guard row.limitState == .at else { return false }
            guard let raw = row.resets_at, !raw.isEmpty else { return true }
            guard let reset = SharedLiteralISO8601Dates.parseWhole(raw) else { return true }
            return reset > now
        }
    }

    struct Candidate: Equatable {
        let account: String
        /// True when the account's own usage rows show headroom; false when it
        /// is only known to have no active limit record.
        let reportsUsage: Bool
        let usedPct: Double
    }

    /// Other accounts the tab may move to, best first. `rows == nil` (no usage
    /// read yet) is no evidence at all and yields none.
    static func candidates(provider: String, current: String, left: Set<String>,
                           rows: [FleetUsageRow]?, accounts: [String],
                           isExcluded: (_ provider: String, _ account: String) -> Bool,
                           sameSignIn: [[String]] = [],
                           now: Date) -> [Candidate] {
        guard let rows else { return [] }
        let here = normalized(current)
        // An account signed in as the current one shares its quota: moving to it
        // lands on the same refusal (Antigravity, 2026-12-08).
        let sharing = Set(sameSignIn.filter { $0.contains { normalized($0) == here } }
            .flatMap { $0 }.map { normalized($0) })
        var seen = Set<String>()
        var out: [Candidate] = []
        for raw in accounts {
            let account = normalized(raw)
            guard seen.insert(account).inserted, account != here, !left.contains(account), !sharing.contains(account),
                  !isExcluded(provider, account) else { continue }
            let mine = ProfileUsageText.subscriptionRows(rows, provider: provider, account: account)
            let pcts = mine.compactMap { $0.used_pct }.filter { $0.isFinite }
            if !reportsUsage(provider), pcts.isEmpty {
                guard !hasActiveLimit(rows: rows, provider: provider, account: account, now: now) else { continue }
                out.append(Candidate(account: account, reportsUsage: false, usedPct: 0))
            } else if level(rows: rows, provider: provider, account: account) == .has {
                out.append(Candidate(account: account, reportsUsage: true, usedPct: pcts.max() ?? 0))
            }
        }
        return out.sorted { a, b in
            if a.reportsUsage != b.reportsUsage { return a.reportsUsage }
            if a.reportsUsage, a.usedPct != b.usedPct { return a.usedPct < b.usedPct }
            return a.account < b.account
        }
    }
}

/// What the quota-hold notice offers in place of "Open Usage".
struct AccountSwitchOffer: Equatable {
    let account: String
    let reportsUsage: Bool
    var buttonTitle: String {
        reportsUsage ? "Switch to \(account) (has quota)" : "Try \(account)"
    }
}

/// Per provider and account: never switch to this account on its own. Read
/// through the one seam `isExcluded`; written only when the owner flips the
/// toggle in the account dialog.
enum AccountSwitchExclusion {
    static let key = "commandem.accountSwitchExcluded"

    private static func load() -> [String: [String]] {
        TestPrefsOverride.defaults.dictionary(forKey: key) as? [String: [String]] ?? [:]
    }

    static func isExcluded(provider: String, account: String) -> Bool {
        load()[provider]?.contains(AccountHeadroom.normalized(account)) ?? false
    }

    static func set(_ excluded: Bool, provider: String, account: String) {
        var all = load()
        var names = Set(all[provider] ?? [])
        let name = AccountHeadroom.normalized(account)
        if excluded { names.insert(name) } else { names.remove(name) }
        all[provider] = names.isEmpty ? nil : names.sorted()
        if all.isEmpty {
            TestPrefsOverride.defaults.removeObject(forKey: key)
        } else {
            TestPrefsOverride.defaults.set(all, forKey: key)
        }
    }
}

/// What the notice row shows for an account-wide usage hold.
enum ChatQuotaHoldNotice {
    static func item(id: String, providerLabel: String, account: String?, hold: CommandemChat.QuotaHold,
                     offer: AccountSwitchOffer?, now: Date) -> ChatNoticeItem {
        ChatNoticeItem(id: id, kind: .quotaHold,
            title: ChatUsageLimitPresentation.title(provider: providerLabel, account: account),
            supportingText: ChatUsageLimitPresentation.resetHint(
                structuredReset: hold.resetsAt, reason: hold.reason, now: now,
                resumeSource: hold.resumeSource),
            primaryActionTitle: offer?.buttonTitle ?? "Open Usage",
            hasDetails: true, hasAvailableDetailAction: true)
    }

    /// Only an account-wide usage hold offers a switch: credits keep today's
    /// notice, and a per-model hold belongs to the model banner.
    static func offer(hold: CommandemChat.QuotaHold, agent: String, account: String,
                      rows: [FleetUsageRow]?, accounts: [String], left: Set<String>,
                      isExcluded: (String, String) -> Bool, sameSignIn: [[String]] = [],
                      now: Date) -> AccountSwitchOffer? {
        guard hold.kind == .limit, hold.family == nil, AgentAccountProfiles.supports(agent) else { return nil }
        return AccountHeadroom.candidates(provider: agent, current: account, left: left, rows: rows,
                                          accounts: accounts, isExcluded: isExcluded, sameSignIn: sameSignIn, now: now)
            .first.map { AccountSwitchOffer(account: $0.account, reportsUsage: $0.reportsUsage) }
    }
}

enum AccountLimitSwitchNotice {
    /// The account the provider's own refusal text names ("quota reached for X"),
    /// else the tab's label. The tab's label can differ from the account that
    /// actually ran, so the provider's words win when they name one.
    static func limitedAccount(reason: String, tabAccount: String) -> String {
        guard let range = reason.range(of: "quota reached for ", options: .caseInsensitive) else { return tabAccount }
        let name = reason[range.upperBound...].prefix { !$0.isWhitespace && $0 != "," }
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
        return name.isEmpty ? tabAccount : name
    }

    static func line(account: String, reportsUsage: Bool, old: String, until: Date?) -> String {
        var text = "Switched to \(account)" + (reportsUsage ? "" : " (its usage is not reported)")
            + " because \(old) reached its limit"
        if let until { text += " until " + ChatUsageLimitPresentation.resetLabel(until) }
        return text
    }
}
