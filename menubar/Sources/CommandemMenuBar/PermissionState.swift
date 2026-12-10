import Foundation

/// The state of one macOS permission for this app (design-accounts-wizard.md
/// section 5.2, roadmap 778 S1). Raw values are the wire strings in
/// contract/vocab.json `permission_states`; PermissionStateContractTests keeps
/// the two equal.
///
/// Pure: `derive` reads only its inputs. Every input is gathered OFF the main
/// thread by PermissionProbe, which never prompts. Nothing here is wired to
/// UI yet (S3/S4 render it).
enum PermissionState: String, CaseIterable, Equatable, Sendable {
    case notNeeded = "not_needed"
    case promptOnUse = "prompt_on_use"
    case needsGrant = "needs_grant"
    case awaitingUser = "awaiting_user"
    case granted
    case stale
    case needsRelaunch = "needs_relaunch"
    case denied
    case timedOut = "timed_out"
    case unknown
}

/// What the Go catalog says a feature needs. Only `notNeeded` changes the
/// derivation (it is never offered); the other levels are rendering hints.
enum PermissionNeed: String, Sendable {
    case required, recommended, optional
    case testOnly = "test_only"
    case notNeeded = "not_needed"
}

/// One row of the system TCC.db `access` table for this app, already decoded.
/// `authValue`: 0 denied, 2 allowed (Apple's encoding); other values are
/// treated as unknown. No client name or requirement text is kept.
struct TCCRow: Equatable, Sendable {
    let service: String
    let authValue: Int
    let lastModified: Date?
    var allowed: Bool { authValue == 2 }
    var deniedExplicitly: Bool { authValue == 0 }
}

/// Everything `derive` needs. All optional facts are nil when they could not
/// be read; nil never means "false".
struct PermissionInputs: Equatable, Sendable {
    /// Result of the preflight API (AXIsProcessTrusted, CGPreflight...), or
    /// nil when the permission has no preflight API (Files & Folders).
    var apiTrusted: Bool?
    /// The system TCC.db row, nil when absent or unreadable.
    var row: TCCRow?
    /// Whether the row's code requirement matches this running app, nil when
    /// it could not be evaluated.
    var rowMatchesSelf: Bool?
    var processLaunchedAt: Date
    var need: PermissionNeed
    /// A grant flow opened Settings and is still polling (S3).
    var awaitingUser = false
    /// That poll ran out of budget without a transition (S3).
    var pollTimedOut = false
    /// The API reported an explicit refusal (Automation -1743).
    var apiDenied = false
    /// The probe itself failed (Automation -600: target not running).
    var probeFailed = false
}

extension PermissionState {
    /// The design's table, in priority order. The 2026-10-13 case (an allowed
    /// row whose requirement names an older signing identity) must give
    /// `stale` even though the row says allowed.
    static func derive(_ i: PermissionInputs) -> PermissionState {
        if i.need == .notNeeded { return .notNeeded }
        if i.probeFailed { return .unknown }
        if i.apiTrusted == true { return .granted }
        if i.apiDenied { return .denied }
        if let row = i.row, row.allowed, i.rowMatchesSelf == false { return .stale }
        if let row = i.row, row.allowed, i.rowMatchesSelf == true, i.apiTrusted == false {
            // Granted in Settings after launch: macOS applies it on relaunch.
            if let modified = row.lastModified, modified > i.processLaunchedAt { return .needsRelaunch }
        }
        if i.pollTimedOut { return .timedOut }
        if i.awaitingUser { return .awaitingUser }
        if let row = i.row, row.deniedExplicitly { return .denied }
        guard let trusted = i.apiTrusted else {
            // No preflight API: only a recorded row says anything.
            return i.row == nil ? .promptOnUse : .unknown
        }
        return trusted ? .granted : .needsGrant
    }
}
