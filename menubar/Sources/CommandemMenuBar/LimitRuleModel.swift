import Foundation

/// Pure presentation model for the quota-rule editor. It holds no policy: the
/// Go core (`internal/limitpolicy`) owns validation, precedence and TOML
/// writes. This file only turns the rule's JSON strings into editable rows and
/// back, and loses nothing a menu cannot represent.

/// One entry in a value menu: the wire value and what the owner reads.
struct FallbackChoice: Equatable, Identifiable {
    let value: String
    let label: String
    var id: String { value }
}

/// Everything the value menus offer, gathered from data the app already has.
struct FallbackChoices: Equatable {
    struct ModelGroup: Equatable, Identifiable {
        let agent: String
        let title: String
        let models: [FallbackChoice]
        var id: String { agent }
    }
    var models: [ModelGroup] = []
    /// Account profile names across providers (the Go side resolves the name
    /// against whichever agent is active when the link is tried).
    var accounts: [FallbackChoice] = []
    /// Installed agents in the owner's saved order. A value is `agent` or
    /// `agent@account` (the grammar's optional account, policy.go:308).
    var agents: [FallbackChoice] = []

    func label(kind: FallbackRow.Kind, value: String) -> String? {
        switch kind {
        case .model:
            for group in models { if let c = group.models.first(where: { $0.value == value }) { return c.label } }
        case .account:
            return accounts.first { $0.value == value }?.label
        case .agent:
            return agents.first { $0.value == value }?.label
        case .other:
            break
        }
        return nil
    }
}

/// One link of the fallback chain. `account:`, `model:` and `agent:` are the
/// kinds Go's `ValidateLink` accepts (internal/limitpolicy/policy.go:305-315);
/// anything else, or a link whose value is blank, is `.other` and keeps its
/// text exactly.
struct FallbackRow: Identifiable, Equatable {
    enum Kind: String, CaseIterable { case model, account, agent, other }

    let id: UUID
    var kind: Kind
    var value: String
    /// The text this row was parsed from; returned verbatim while the row is
    /// untouched, so whitespace or a future link kind survives a save.
    private let original: String?
    private let baseline: Baseline?
    private struct Baseline: Equatable { let kind: Kind; let value: String }

    init(kind: Kind, value: String, id: UUID = UUID()) {
        self.id = id
        self.kind = kind
        self.value = value
        original = nil
        baseline = nil
    }

    static func parse(_ link: String, id: UUID = UUID()) -> FallbackRow {
        let trimmed = link.trimmingCharacters(in: .whitespacesAndNewlines)
        var kind = Kind.other
        var value = link
        if let colon = trimmed.firstIndex(of: ":") {
            let head = String(trimmed[..<colon])
            let rest = trimmed[trimmed.index(after: colon)...].trimmingCharacters(in: .whitespacesAndNewlines)
            if let known = Kind(rawValue: head), known != .other, !rest.isEmpty {
                kind = known
                value = rest
            }
        }
        return FallbackRow(kind: kind, value: value, original: link, id: id)
    }

    private init(kind: Kind, value: String, original: String, id: UUID) {
        self.id = id
        self.kind = kind
        self.value = value
        self.original = original
        baseline = Baseline(kind: kind, value: value)
    }

    /// The wire text for this row.
    var link: String {
        if let original, baseline == Baseline(kind: kind, value: value) { return original }
        switch kind {
        case .other: return value
        default: return "\(kind.rawValue):\(value)"
        }
    }

    /// `agent:name[@account]` (policy.go:308).
    static func agentParts(_ value: String) -> (agent: String, account: String) {
        let parts = value.split(separator: "@", maxSplits: 1, omittingEmptySubsequences: false)
        let agent = parts.first.map(String.init) ?? ""
        let account = parts.count > 1 ? String(parts[1]) : ""
        return (agent.trimmingCharacters(in: .whitespaces), account.trimmingCharacters(in: .whitespaces))
    }

    static func agentValue(agent: String, account: String) -> String {
        account.isEmpty || account == "default" ? agent : "\(agent)@\(account)"
    }

    static func rows(from links: [String]) -> [FallbackRow] { links.map { parse($0) } }
    static func links(from rows: [FallbackRow]) -> [String] { rows.map(\.link) }

    func moved(in rows: [FallbackRow], by delta: Int) -> [FallbackRow] {
        guard let from = rows.firstIndex(where: { $0.id == id }) else { return rows }
        let to = from + delta
        guard rows.indices.contains(to) else { return rows }
        var copy = rows
        copy.swapAt(from, to)
        return copy
    }
}

/// One per-window override. Keys and actions are kept as the strings Go gave
/// us; the pickers only offer what Go validates, but a key or action the menu
/// does not know is shown as an "Other" row and saved unchanged.
struct WindowRow: Identifiable, Equatable {
    let id: UUID
    var key: String
    var action: String

    init(key: String, action: String, id: UUID = UUID()) {
        self.id = id
        self.key = key
        self.action = action
    }

    /// Known windows first, in the order Go publishes them, then any other key
    /// alphabetically (a JSON object has no order of its own).
    static func rows(from map: [String: String], known: [String]) -> [WindowRow] {
        let knownKeys = known.filter { map[$0] != nil }
        let extra = map.keys.filter { !known.contains($0) }.sorted()
        return (knownKeys + extra).map { WindowRow(key: $0, action: map[$0] ?? "") }
    }

    static func map(from rows: [WindowRow]) -> [String: String] {
        var out: [String: String] = [:]
        for row in rows { out[row.key] = row.action }
        return out
    }
}

enum LimitRuleModel {
    /// limits.failover is read by autopilot, runner and launch only; chats
    /// ignore it, so the editor says so next to the chain.
    static let chatNote = "The fallback chain applies to queued and autopilot runs, not chats."
    struct Option: Equatable { let value: String; let label: String }

    /// The four actions Go validates (policy.go:239-241).
    static let actions: [Option] = [
        .init(value: "wait", label: "Wait for reset"),
        .init(value: "failover", label: "Try fallback chain"),
        .init(value: "queue", label: "Return to queue"),
        .init(value: "stop", label: "Stop"),
    ]
    /// `then` accepts only queue or stop (policy.go:242).
    static let thenActions: [Option] = [
        .init(value: "queue", label: "Return to queue"),
        .init(value: "stop", label: "Stop"),
    ]

    struct WaitPreset: Equatable { let value: String; let label: String; let phrase: String }
    static let waitPresets: [WaitPreset] = [
        .init(value: "30m", label: "30 minutes", phrase: "30 minutes"),
        .init(value: "1h", label: "1 hour", phrase: "1 hour"),
        .init(value: "2h", label: "2 hours", phrase: "2 hours"),
        .init(value: "6h", label: "6 hours", phrase: "6 hours"),
        .init(value: "12h", label: "12 hours", phrase: "12 hours"),
        .init(value: "24h", label: "24 hours", phrase: "24 hours"),
    ]

    enum WaitSelection: Equatable { case inherit, preset(String), custom }

    /// A stored value that equals a preset shows as that preset; anything else
    /// shows as Custom with its own text. An empty value is "inherit" only in
    /// the project editor; the global editor never stores it. `customRequested`
    /// keeps the field open after the owner picks (owner request) before typing.
    static func waitSelection(_ value: String, allowInherit: Bool, customRequested: Bool) -> WaitSelection {
        let trimmed = value.trimmingCharacters(in: .whitespaces)
        if customRequested { return .custom }
        if trimmed.isEmpty { return allowInherit ? .inherit : .custom }
        if waitPresets.contains(where: { $0.value == trimmed }) { return .preset(trimmed) }
        return .custom
    }

    // MARK: Save errors

    enum ErrorField: Equatable { case waitMax, failover, then, windows, general }

    /// Go names the offending key in its own message (`limits.wait_max must be
    /// ...`, policy.go:240-258); the shell only routes that message to the
    /// control for the same key and shows Go's text unchanged.
    static func errorField(_ message: String) -> ErrorField {
        if message.contains("limits.wait_max") { return .waitMax }
        if message.contains("limits.failover") { return .failover }
        if message.contains("limits.then") { return .then }
        if message.contains("limits.windows") || message.contains("unknown limits window") { return .windows }
        return .general
    }

    // MARK: Preview

    /// Names for the preview sentence; the view supplies catalogue labels.
    struct Labels {
        var link: (FallbackRow) -> String = { row in
            switch row.kind {
            case .account: return "the \(row.value) account"
            case .model, .agent, .other: return row.value
            }
        }
    }

    /// Picker label for a window key; an unknown key shows as itself.
    static func windowLabel(_ key: String) -> String {
        switch key {
        case "five_hour": return "5-hour limit"
        case "seven_day": return "7-day limit"
        case "daily": return "Daily limit"
        case "unknown": return "Unknown limit type"
        default: return key
        }
    }

    static func windowPhrase(_ key: String) -> String {
        switch key {
        case "five_hour": return "the 5-hour limit"
        case "seven_day": return "the 7-day limit"
        case "daily": return "the daily limit"
        case "unknown": return "a limit of unknown type"
        default: return "the \(key) limit"
        }
    }

    private static func actionPhrase(_ action: String) -> String {
        switch action {
        case "wait": return "wait for the reset"
        case "failover": return "try the fallback chain"
        case "queue": return "return the work to the queue"
        case "stop": return "stop"
        default: return "use \"\(action)\""
        }
    }

    private static func thenPhrase(_ then: String) -> String {
        switch then {
        case "queue": return "return the work to the queue"
        case "stop": return "stop"
        case "": return "follow the inherited next step"
        default: return "use \"\(then)\""
        }
    }

    /// One plain sentence describing the rule, no policy of its own.
    static func preview(onExhausted: String, waitMax: String, then: String,
                        links: [FallbackRow], windows: [WindowRow],
                        labels: Labels = Labels()) -> String {
        let body: String
        switch onExhausted {
        case "":
            body = "follow the rule inherited from all projects"
        case "wait":
            let trimmed = waitMax.trimmingCharacters(in: .whitespaces)
            let duration = waitPresets.first { $0.value == trimmed }?.phrase ?? trimmed
            let wait = duration.isEmpty ? "wait for the reset" : "wait up to \(duration) for the reset"
            body = "\(wait), then \(thenPhrase(then))"
        case "failover":
            let names = links.map { labels.link($0) }
            let chain = names.isEmpty ? "try the fallback chain (none set yet)"
                : "try " + names.joined(separator: ", then ")
            body = "\(chain), then \(thenPhrase(then))"
        case "queue":
            body = "return the work to the queue"
        case "stop":
            body = "stop"
        default:
            body = "use \"\(onExhausted)\""
        }
        let overrides = windows.map { "; for \(windowPhrase($0.key)), \(actionPhrase($0.action))" }.joined()
        return "When a provider runs out during a queued or autopilot run: \(body)\(overrides)."
    }
}
