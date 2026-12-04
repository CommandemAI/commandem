import Foundation

/// New Claude chats start on the account with the fewest live lanes, so one
/// account is not loaded while another sits idle. The pick is a pure function
/// of facts read off the render path (`commandem capacity --json`, cached in
/// `ClaudeLaneBalanceCache`). It never moves a live lane: it only chooses the
/// account a NEW chat starts on, and an explicit owner choice always wins
/// (see `ProfileDefaultAccountSwitch.account`).
struct AccountLaneLoad: Equatable {
    var name: String
    /// Live lanes on this account, or nil when the ledger could not say.
    var liveLanes: Int?
    /// Shared by profiles signed in as one login; those count as ONE account.
    var sameLogin: String?
    /// `billing_kind` from `usage --fleet --json` ("subscription" or
    /// "api_credits"), read from the sign-in itself. nil when not reported.
    var billingKind: String? = nil
}

enum ClaudeLaneBalancer {
    /// The account for a new chat, or nil when balancing is not possible (no
    /// candidates, or any candidate's lane count unknown), so the caller keeps
    /// its ordinary default. Candidates sharing a `sameLogin` count as one
    /// account: their lanes add up and the first of them in order represents
    /// the group, so a duplicate profile is never "balanced onto". Ties keep
    /// the earlier candidate.
    static func pick(candidates: [String], loads: [AccountLaneLoad]) -> String? {
        guard !candidates.isEmpty else { return nil }
        let byName = Dictionary(loads.map { ($0.name, $0) }, uniquingKeysWith: { first, _ in first })
        func unit(_ name: String) -> String { byName[name]?.sameLogin.map { "login:" + $0 } ?? "name:" + name }
        var totals: [String: Int] = [:]
        for name in candidates {
            guard let lanes = byName[name]?.liveLanes else { return nil }
            totals[unit(name), default: 0] += lanes
        }
        var best: (name: String, lanes: Int)?
        var seen = Set<String>()
        for name in candidates {
            let u = unit(name)
            guard seen.insert(u).inserted else { continue }
            let lanes = totals[u] ?? 0
            if best == nil || lanes < best!.lanes { best = (name, lanes) }
        }
        return best?.name
    }

    /// Only subscription accounts are candidates. The sign-in's own
    /// `billing_kind` (from `usage --fleet`) decides first: "api_credits" is
    /// never a candidate, "subscription" is. With no reported kind an account
    /// is a candidate only when its product-family metadata says "consumer"
    /// ("commercial" is API credits). Never decided by name; an unknown
    /// account is not a candidate.
    static func subscriptionCandidates(loads: [AccountLaneLoad],
                                       accounts: [AgentAccountProfiles.Account]) -> [String] {
        let consumer = Set(accounts.filter { $0.productFamily == "consumer" }.map(\.name))
        return loads.filter { load in
            switch load.billingKind {
            case "api_credits": return false
            case "subscription": return true
            default: return consumer.contains(load.name)
            }
        }.map(\.name)
    }

    /// Decodes the `accounts` of `commandem capacity --json` for one provider.
    static func loads(fromCapacityJSON data: Data, provider: String) -> [AccountLaneLoad]? {
        struct Row: Decodable {
            let provider: String
            let account: String
            let live_lanes: Int?
        }
        struct Report: Decodable { let accounts: [Row] }
        struct Envelope: Decodable { let capacity: Report }
        guard let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return nil }
        return env.capacity.accounts.filter { $0.provider == provider }
            .map { AccountLaneLoad(name: $0.account, liveLanes: $0.live_lanes, sameLogin: nil) }
    }

    /// Reads `same_account` from `commandem usage --fleet --cached --json`: the
    /// groups of profiles signed in as one login, as `[provider: [[names]]]`.
    static func sameLoginGroups(fromFleetJSON data: Data, provider: String) -> [[String]] {
        struct Group: Decodable { let provider: String; let accounts: [String] }
        struct Envelope: Decodable { let same_account: [Group]? }
        guard let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return [] }
        return (env.same_account ?? []).filter { $0.provider == provider }.map(\.accounts)
    }

    /// Reads each Claude account's `billing_kind` from the fleet usage rows
    /// (`rows[]`: a subscription account's 5h/7d rows or a credit account's
    /// spend row). Accounts with no reported kind are absent.
    static func billingKinds(fromFleetJSON data: Data) -> [String: String] {
        struct Row: Decodable { let provider: String; let account: String?; let billing_kind: String? }
        struct Envelope: Decodable { let rows: [Row]? }
        guard let env = try? JSONDecoder().decode(Envelope.self, from: data) else { return [:] }
        var out: [String: String] = [:]
        for row in env.rows ?? [] where row.provider == "claude" || row.provider == "anthropic" {
            guard let account = row.account, let kind = row.billing_kind, !kind.isEmpty else { continue }
            // Credits win if any row of an account says so.
            if out[account] != "api_credits" { out[account] = kind }
        }
        return out
    }

    /// Labels each account that sits in a same-login group with that group,
    /// and with its reported billing kind.
    static func labeled(_ loads: [AccountLaneLoad], groups: [[String]],
                        billing: [String: String] = [:]) -> [AccountLaneLoad] {
        loads.map { load in
            var out = load
            out.billingKind = billing[load.name]
            if let i = groups.firstIndex(where: { $0.contains(load.name) }) { out.sameLogin = "group\(i)" }
            return out
        }
    }
}

/// Holds the last lane counts. Refreshed by a CLI call made outside any view
/// body (when a chat tab is added); the render path only reads memory.
@MainActor
enum ClaudeLaneBalanceCache {
    private(set) static var loads: [AccountLaneLoad] = []
    /// Replaceable for tests; production runs the CLI.
    static var runner: (_ commandemPath: String?, _ args: [String]) async -> CommandemExec.Result = { path, args in
        await CommandemExec.capture(commandemPath: path, args, timeout: 20)
    }

    static func set(_ value: [AccountLaneLoad]) { loads = value }

    static func refresh(commandemPath: String?) async {
        let result = await runner(commandemPath, ["capacity", "--json"])
        guard result.ok, let data = result.output.data(using: .utf8),
              let decoded = ClaudeLaneBalancer.loads(fromCapacityJSON: data, provider: "claude") else { return }
        // Which profiles are one login comes from the cached fleet usage read.
        let fleet = await runner(commandemPath, ["usage", "--fleet", "--cached", "--json"])
        let groups = fleet.ok ? ClaudeLaneBalancer.sameLoginGroups(fromFleetJSON: Data(fleet.output.utf8), provider: "claude") : []
        let billing = fleet.ok ? ClaudeLaneBalancer.billingKinds(fromFleetJSON: Data(fleet.output.utf8)) : [:]
        loads = ClaudeLaneBalancer.labeled(decoded, groups: groups, billing: billing)
    }

    /// The balanced account for a new Claude chat from the cached counts, or nil.
    static func pick(accounts: [AgentAccountProfiles.Account]) -> String? {
        ClaudeLaneBalancer.pick(
            candidates: ClaudeLaneBalancer.subscriptionCandidates(loads: loads, accounts: accounts), loads: loads)
    }
}
