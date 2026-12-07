import Foundation

// The sidebar footer's menu (design review 21, owner decision 2026-11-13:
// "sidebar footer, native menu"). (owner request) is the owner; an (owner request) is a
// provider login. Everything here is pure: the menu is built from values the
// caller already holds in memory, so opening it runs no command, no XPC and
// no file read. ProfileMenuGuardTests pins that for this file.

enum ProfileMenuAction: Equatable {
    case setDefaultAccount(provider: String, account: String)
    case accountSignIn(provider: String)
    case manageAccounts
    case openLimitedChats
    case relaunch
    case setPrivacy(String)
    case privacySettings
    case setAgentMode(String)
    case openUsage
    case editProfile
    case openSettings
}

struct ProfileMenuRow: Equatable {
    enum Kind: Equatable { case item, header, separator }
    var kind: Kind = .item
    var title = ""
    /// Second line: the usage value for an account row.
    var detail = ""
    var checked = false
    var enabled = true
    var action: ProfileMenuAction? = nil
    var submenu: [ProfileMenuRow] = []
    /// What VoiceOver reads. Empty means the title is enough.
    var accessibilityLabel = ""
    var keyEquivalent = ""

    static let separator = ProfileMenuRow(kind: .separator)
    static func header(_ title: String) -> ProfileMenuRow { ProfileMenuRow(kind: .header, title: title, enabled: false) }
}

struct ProfileMenuInput {
    var ownerName = ""
    /// nil until the shared usage store has read once this launch.
    var rows: [FleetUsageRow]? = nil
    var usageError: String? = nil
    /// provider -> the default account for new chats.
    var defaultAccounts: [String: String] = [:]
    /// provider -> known account names.
    var accounts: [String: [String]] = [:]
    /// "provider/account" -> what that profile bills, from background checks
    /// (AccountBillingStore.key). Missing means not checked this launch.
    var billing: [String: AccountBillingKindVocab] = [:]
    /// provider -> false when its CLI is known to be missing. Unknown shows the row.
    var installed: [String: Bool] = [:]
    /// Accounts at their limit that have chats on them (Go computes the join).
    var lanesAtLimit: [FleetLanesAtLimit] = []
    /// Only Go's new lanes_at_limit_coverage plus a successful recent read is complete.
    /// This local name does not read the frozen source-readability wire field.
    var lanesAtLimitStatus: String? = nil
    var lanesAtLimitCoverage: UsageLaneCoverageVocab? {
        lanesAtLimitStatus.flatMap(UsageLaneCoverageVocab.init(rawValue:))
    }
    /// A newer build is installed and this process is still the old one.
    var updatePending = false
    var chatsMidTurn = 0
    var privacy: ProfilePosture? = nil
    var agentMode: ProfilePosture? = nil
    var now = Date()
    var timeZone = TimeZone.current
}

/// A setting shown as "Name: value" with its choices one level down.
struct ProfilePosture: Equatable {
    struct Option: Equatable {
        var id: String
        var label: String
        var enabled = true
    }
    var current: String
    var options: [Option]

    var currentLabel: String { options.first { $0.id == current }?.label ?? current }
}

/// One account's usage as menu text and as speech.
enum ProfileUsageText {
    /// Fixed order. Local models have no quota and are left out.
    static let providers = ["claude", "codex", "antigravity", "gemini"]
    /// Providers whose default account can be switched.
    static let switchable: Set<String> = ["claude", "codex", "gemini", "antigravity"]

    static func label(_ provider: String) -> String {
        ChatAgentPrefs.label(provider)
    }

    struct Value: Equatable {
        var text: String
        var spoken: String
        var state: UsageLimitStateVocab = .unknown
        var stale = false
    }

    static let checking = "checking…"
    static let notReported = "usage not reported"
    static let awaitingFirstTurn = "reset, awaiting first turn"
    static let nothingRecorded = "not measured yet"
    static let readFailed = "Usage could not be read. Open Usage for details."

    static func stateWord(_ state: UsageLimitStateVocab) -> String? {
        switch state {
        case .at: "At limit"
        case .near: "Near limit"
        case .ok, .unknown: nil
        }
    }

    static func subscriptionRows(_ rows: [FleetUsageRow], provider: String, account: String) -> [FleetUsageRow] {
        rows.filter {
            $0.provider == provider && $0.kind == "subscription"
                && (($0.account ?? "").isEmpty ? "default" : $0.account!) == account
        }
    }

    static func value(rows: [FleetUsageRow]?, provider: String, account: String,
                      now: Date, timeZone: TimeZone) -> Value {
        guard let rows else { return Value(text: checking, spoken: "Checking usage.") }
        let mine = AccountUsageFreshness.rows(subscriptionRows(rows, provider: provider, account: account),
                                             capturedAt: nil, now: now, forceStale: false)
        let windows = Array(mine.filter { ($0.used_pct ?? .nan).isFinite }.prefix(2))
        // A reported limit with no percentage (Antigravity's recorded quota
        // error): Go set limit_state at and resets_at; show when it lifts.
        if windows.isEmpty,
           let out = mine.first(where: { $0.limitState == .at && $0.evidence == "reported" }),
           let until = out.resets_at.flatMap(SharedLiteralISO8601Dates.parseWhole), until > now {
            let day = format(until, "EEE HH:mm", timeZone)
            let spoken = format(until, "EEEE h:mm a", timeZone)
            return Value(text: "out until " + day, spoken: "Out until " + spoken + ".", state: .at)
        }
        guard !windows.isEmpty else {
            // A window Go has evidence for but no percentage is one that reset.
            if mine.contains(where: { $0.evidence == "unavailable" && $0.cacheState != nil && $0.cacheState != .empty }) {
                return Value(text: awaitingFirstTurn, spoken: "Window reset. Waiting for the first turn.")
            }
            if mine.contains(where: { $0.cacheState == .empty }) {
                return Value(text: nothingRecorded, spoken: "Not measured yet.")
            }
            return Value(text: notReported, spoken: "Usage not reported.")
        }
        var parts: [String] = []
        var spoken: [String] = []
        var state = UsageLimitStateVocab.unknown
        for row in windows {
            let pct = Int((row.used_pct ?? 0).rounded())
            parts.append("\(windowName(row.window)) \(pct)%")
            spoken.append("\(windowSpoken(row.window)) \(pct) percent.")
            state = worse(state, row.limitState)
        }
        let resets = windows.compactMap { $0.resets_at.flatMap(SharedLiteralISO8601Dates.parseWhole) }.filter { $0 > now }
        if let soonest = resets.min() {
            parts.append("resets " + format(soonest, "EEE HH:mm", timeZone))
            let minutes = Calendar(identifier: .gregorian).dateComponents(in: timeZone, from: soonest).minute ?? 0
            spoken.append("Resets " + format(soonest, minutes == 0 ? "EEEE h a" : "EEEE h:mm a", timeZone) + ".")
        }
        let stale = windows.contains(where: { $0.cacheState == .stale })
        if stale {
            parts.append("stale")
            spoken.append("Stale usage.")
            let ages = windows.compactMap { $0.freshness }
            let age = ages.count == windows.count ? ages.max() : nil
            let ageText = AccountUsageFreshness.ageLabel(age)
            parts.append(ageText)
            spoken.append(ageText + ".")
            // A stale number is kept and labelled, never shown as current.
            if let at = windows.compactMap({ $0.as_of.flatMap(SharedLiteralISO8601Dates.parseWhole) }).filter({ $0 <= now }).min() {
                parts.append("as of " + format(at, "HH:mm", timeZone))
                spoken.append("As of " + format(at, "h:mm a", timeZone) + ".")
            } else {
                parts.append("not current")
                spoken.append("Not current.")
            }
        }
        if let word = stateWord(state) {
            let qualified = stale ? "Last reported " + word.lowercased() : word
            parts.insert(qualified, at: 0)
            spoken.insert(qualified + ".", at: 0)
        }
        return Value(text: parts.joined(separator: " · "), spoken: spoken.joined(separator: " "), state: state, stale: stale)
    }

    static func worse(_ a: UsageLimitStateVocab, _ b: UsageLimitStateVocab) -> UsageLimitStateVocab {
        func rank(_ s: UsageLimitStateVocab) -> Int {
            switch s { case .at: 3; case .near: 2; case .ok: 1; case .unknown: 0 }
        }
        return rank(b) > rank(a) ? b : a
    }

    private static func windowName(_ window: String) -> String { window == "7d" ? "week" : window }
    private static func windowSpoken(_ window: String) -> String {
        switch window {
        case "5h": "Five hour window"
        case "7d": "Weekly"
        default: "\(window) window"
        }
    }
    private static func format(_ date: Date, _ pattern: String, _ timeZone: TimeZone) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = timeZone
        f.dateFormat = pattern
        return f.string(from: date)
    }
}

enum ProfileMenuBuilder {
    /// Capture-only: COMMANDEM_CAPTURE_HIDE_PROVIDERS (comma-separated ids) omits providers from
    /// the account list so marketing captures can leave one out. Unset in every normal run.
    /// Read once per menu build, never per frame.
    static func rows(_ input: ProfileMenuInput,
                     environment: [String: String] = ProcessInfo.processInfo.environment) -> [ProfileMenuRow] {
        let hidden = Set((environment["COMMANDEM_CAPTURE_HIDE_PROVIDERS"] ?? "")
            .split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces).lowercased() })
        var out: [ProfileMenuRow] = []
        let name = input.ownerName.trimmingCharacters(in: .whitespaces)
        out.append(.header(name.isEmpty ? "Profile" : name))
        out.append(.separator)
        out.append(.header("Accounts"))
        for provider in ProfileUsageText.providers where input.installed[provider] != false && !hidden.contains(provider) {
            out.append(providerRow(provider, input))
        }
        // The 2026-10-30 failure, as one quiet row that exists only when true.
        let limited = input.lanesAtLimit.reduce(0) { $0 + max(0, $1.tabs) }
        if limited > 0 {
            let complete = input.lanesAtLimitCoverage == .available && input.usageError == nil
            let text = complete ? limitedChatsTitle(limited)
                : "Last recorded: " + limitedChatsTitle(limited) + "; coverage incomplete"
            out.append(ProfileMenuRow(title: text, action: .openLimitedChats, accessibilityLabel: text + "."))
        }
        if limited == 0 && input.lanesAtLimitCoverage != .available {
            out.append(ProfileMenuRow(title: "Limited-chat count is unknown; coverage incomplete", enabled: false))
        }
        if input.usageError != nil {
            out.append(ProfileMenuRow(title: ProfileUsageText.readFailed, enabled: false))
        }
        if input.updatePending {
            // Present only when a click here costs something: a relaunch waits
            // briefly for each mid-turn chat, so the row says how many there are.
            out.append(.separator)
            out.append(ProfileMenuRow(title: RelaunchProgress.menuTitle(midTurn: input.chatsMidTurn),
                                      action: .relaunch,
                                      accessibilityLabel: RelaunchProgress.menuSpoken(midTurn: input.chatsMidTurn)))
        }
        let posture = [
            input.privacy.map { postureRow("Privacy", $0, pick: { .setPrivacy($0) },
                                           footer: ProfileMenuRow(title: "Privacy Settings…", action: .privacySettings)) },
            input.agentMode.map { postureRow("Agent mode for new chats", $0, pick: { .setAgentMode($0) }, footer: nil) },
        ].compactMap { $0 }
        if !posture.isEmpty {
            out.append(.separator)
            out += posture
        }
        out.append(.separator)
        out.append(ProfileMenuRow(title: "Usage…", action: .openUsage))
        out.append(ProfileMenuRow(title: "Edit profile…", action: .editProfile))
        out.append(ProfileMenuRow(title: "Settings…", action: .openSettings, keyEquivalent: ","))
        return out
    }

    static func limitedChatsTitle(_ count: Int) -> String {
        count == 1 ? "1 chat is on an account at its limit" : "\(count) chats are on an account at its limit"
    }

    /// A value row: the current choice in the title, the choices in a submenu.
    static func postureRow(_ name: String, _ posture: ProfilePosture, pick: (String) -> ProfileMenuAction,
                           footer: ProfileMenuRow?) -> ProfileMenuRow {
        var submenu = posture.options.map {
            ProfileMenuRow(title: $0.label, checked: $0.id == posture.current, enabled: $0.enabled, action: pick($0.id))
        }
        if let footer { submenu += [.separator, footer] }
        return ProfileMenuRow(title: "\(name): \(posture.currentLabel)", submenu: submenu,
                              accessibilityLabel: "\(name), \(posture.currentLabel)")
    }

    static func providerRow(_ provider: String, _ input: ProfileMenuInput) -> ProfileMenuRow {
        let label = ProfileUsageText.label(provider)
        let selected = input.defaultAccounts[provider] ?? "default"
        let value = ProfileUsageText.value(rows: input.rows, provider: provider, account: selected,
                                           now: input.now, timeZone: input.timeZone)
        guard ProfileUsageText.switchable.contains(provider) else {
            // No accounts to switch: a value row, read but not actionable.
            return ProfileMenuRow(title: label, detail: value.text, enabled: false,
                                  accessibilityLabel: "\(label). \(value.spoken)")
        }
        var names = input.accounts[provider] ?? ["default"]
        // A failed account refresh must not hide the saved selection.
        if !names.contains(selected) { names.append(selected) }
        var submenu = names.map { account -> ProfileMenuRow in
            let v = ProfileUsageText.value(rows: input.rows, provider: provider, account: account,
                                           now: input.now, timeZone: input.timeZone)
            let bills = input.billing[AccountBillingStore.key(provider, account)]?.label
            return ProfileMenuRow(title: bills.map { "\(account) · \($0)" } ?? account, detail: v.text,
                                  checked: account == selected,
                                  action: .setDefaultAccount(provider: provider, account: account),
                                  accessibilityLabel: spoken(label, account, v, checked: account == selected,
                                                             bills: bills))
        }
        submenu.append(.separator)
        submenu.append(ProfileMenuRow(title: "Account & sign-in…", action: .accountSignIn(provider: provider)))
        submenu.append(ProfileMenuRow(title: "Manage accounts…", action: .manageAccounts))
        return ProfileMenuRow(title: "\(label) · \(selected)", detail: value.text, submenu: submenu,
                              accessibilityLabel: spoken(label, selected, value, checked: false))
    }

    /// The state word is spoken first, so it is never carried by colour alone.
    private static func spoken(_ label: String, _ account: String, _ value: ProfileUsageText.Value,
                               checked: Bool, bills: String? = nil) -> String {
        let lead = ProfileUsageText.stateWord(value.state).map { (value.stale ? "Last reported " + $0.lowercased() : $0) + ". " } ?? ""
        let body = value.spoken.hasPrefix(lead) ? String(value.spoken.dropFirst(lead.count)) : value.spoken
        return "\(lead)\(label), account \(account)\(bills.map { ", billed to \($0.lowercased())" } ?? "")\(checked ? ", default for new chats" : ""). \(body)"
    }
}

/// What the closed footer row shows: nothing until usage matters.
struct ProfileFooterSummary: Equatable {
    /// Display threshold only. The near and at-limit thresholds are Go's.
    static let showAtPercent = 80.0

    var percent: Int? = nil
    var state: UsageLimitStateVocab = .unknown
    var provider = ""
    var account = ""
    var stale = false
    var ageSeconds: Int? = nil

    /// The highest window among the default accounts, shown from 80 percent.
    static func make(rows: [FleetUsageRow]?, defaultAccounts: [String: String], focus: String? = nil,
                     now: Date = Date()) -> ProfileFooterSummary {
        guard let rows else { return ProfileFooterSummary() }
        let presentedRows = AccountUsageFreshness.rows(rows, capturedAt: nil, now: now, forceStale: false)
        var best: (pct: Double, row: FleetUsageRow, account: String)?
        for provider in ProfileUsageText.providers {
            let account = defaultAccounts[provider] ?? "default"
            for row in ProfileUsageText.subscriptionRows(presentedRows, provider: provider, account: account) {
                guard let pct = row.used_pct, pct.isFinite, pct >= (best?.pct ?? showAtPercent) else { continue }
                if best == nil || pct > best!.pct { best = (pct, row, account) }
            }
        }
        // Nothing is at risk: show the provider the owner just acted on (the
        // account they switched to), at any value, so a switch to a quiet
        // account does not blank the row (owner report 2026-12-07).
        if best == nil, let focus {
            let account = defaultAccounts[focus] ?? "default"
            for row in ProfileUsageText.subscriptionRows(presentedRows, provider: focus, account: account) {
                guard let pct = row.used_pct, pct.isFinite, pct >= (best?.pct ?? 0) else { continue }
                best = (pct, row, account)
            }
        }
        guard let best else { return ProfileFooterSummary() }
        return ProfileFooterSummary(percent: Int(best.pct.rounded()), state: best.row.limitState,
                                    provider: best.row.provider, account: best.account,
                                    stale: best.row.cacheState == .stale, ageSeconds: best.row.freshness)
    }

    var figure: String? { percent.map { "\($0)%" + (stale ? " · stale · " + AccountUsageFreshness.ageLabel(ageSeconds) : "") } }
    var isAtLimit: Bool { state == .at }

    func accessibilityLabel(name: String, updatePending: Bool = false) -> String {
        let who = name.trimmingCharacters(in: .whitespaces)
        var text = "Profile and accounts" + (who.isEmpty ? "." : ", \(who).")
        if let percent {
            text += " \(stale ? "Last reported highest usage" : "Highest usage") \(percent) percent, \(ProfileUsageText.label(provider)) \(account)."
            if stale { text += " Stale usage, " + AccountUsageFreshness.ageLabel(ageSeconds) + "." }
        }
        if updatePending { text += " Update installed." }
        return text
    }
}
