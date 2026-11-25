import Foundation

/// Smart terminals wire vocabulary. contract/vocab.json is the source;
/// TerminalVocabTests and internal/termshare/contract_test.go assert both
/// sides match.
enum TerminalVocab {
    static let origins = ["owner", "agent"]
    static let integrationStates = ["active", "missing", "unsupported_shell", "disabled"]
    static let markKinds = ["A", "B", "C", "D"]
    static let requestKinds = ["run", "type"]
    static let requestOutcomes = ["pending", "allowed", "denied", "expired", "refused", "failed"]
    static let checkActions = ["run", "paste", "blocked"]
    static let accessKinds = ["list", "read", "blocks", "run_request", "type_request"]
    static let accessResults = ["served", "refused"]
    static let allowReasons = ["owner_click", "full_mode_auto"]
    static let checkReasons = [
        "not_shared", "plan_mode", "unattended", "plugin", "policy_deny",
        "restricted_project", "multiline", "control_chars", "too_long", "rate_limited", "expired",
        "tab_gone", "not_at_prompt", "sandboxed", "policy_ask", "source_repo", "prompt_unknown", "already_decided", "not_simple",
    ]
    static let refusalReasons = [
        "not_shared", "plan_mode", "unattended", "plugin", "policy_deny",
        "restricted_project", "multiline", "control_chars", "too_long", "rate_limited", "expired",
        "tab_gone", "not_at_prompt", "sandboxed",
    ]
}

/// The outcome file the app writes for a staged terminal request
/// (contract/terminal-request-outcome-golden.json).
struct TerminalRequestOutcome: Codable, Equatable {
    var schemaVersion: Int
    var id: String
    var outcome: String
    var tab: String?
    var decidedAt: String
    var source: String
    var reason: String?

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version", id, outcome, tab
        case decidedAt = "decided_at", source, reason
    }
}
