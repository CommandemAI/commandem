import ApplicationServices
import CoreGraphics
import Foundation

/// The system-db permissions the wizard can see without prompting
/// (design-accounts-wizard.md 5.1-5.3, roadmap 778 S1).
enum ProbedPermission: String, CaseIterable, Sendable {
    case accessibility, screenCapture = "screen_capture", listenEvent = "listen_event"

    var tccService: String {
        switch self {
        case .accessibility: "kTCCServiceAccessibility"
        case .screenCapture: "kTCCServiceScreenCapture"
        case .listenEvent: "kTCCServiceListenEvent"
        }
    }
}

/// Gathers PermissionInputs off the main thread and caches the derived
/// states. Read-only and prompt-free by construction: it calls only
/// AXIsProcessTrusted (no options dictionary, so no prompt),
/// CGPreflightScreenCaptureAccess and CGPreflightListenEventAccess (the
/// preflight variants never prompt), and TCCRowReader (a read-only file
/// open). It never calls a Request API.
///
/// Render paths read `cached` only; `refresh()` does the work on a detached
/// task. Nothing calls it yet: S3/S4 will.
final class PermissionProbe: @unchecked Sendable {
    static let shared = PermissionProbe()

    /// Facts the probe gathers; tests inject fakes.
    struct Sources: Sendable {
        var preflight: @Sendable (ProbedPermission) -> Bool?
        var rows: @Sendable (String) -> [String: TCCRowReader.Result]
        var bundleID: @Sendable () -> String?
        var launchedAt: @Sendable () -> Date

        static let live = Sources(
            preflight: { permission in
                switch permission {
                case .accessibility: AXIsProcessTrusted()
                case .screenCapture: CGPreflightScreenCaptureAccess()
                case .listenEvent: CGPreflightListenEventAccess()
                }
            },
            rows: { TCCRowReader.read(bundleID: $0) },
            bundleID: { Bundle.main.bundleIdentifier },
            launchedAt: { PermissionProbe.processLaunchDate })
    }

    static let processLaunchDate = Date()

    private let lock = NSLock()
    private var snapshot: [ProbedPermission: PermissionState] = [:]
    private var checkedAt: Date?
    private let sources: Sources
    /// Results younger than this are reused instead of probing again.
    let ttl: TimeInterval

    init(sources: Sources = .live, ttl: TimeInterval = 60) {
        self.sources = sources
        self.ttl = ttl
    }

    /// The last derived states; empty until the first refresh. Never probes.
    var cached: [ProbedPermission: PermissionState] {
        lock.lock(); defer { lock.unlock() }
        return snapshot
    }

    /// Probes off the main thread (unless the cache is fresh) and returns the
    /// derived states. `need` comes from the Go catalog; until that is wired
    /// every probed permission is treated as recommended.
    @discardableResult
    func refresh(force: Bool = false,
                 need: @escaping @Sendable (ProbedPermission) -> PermissionNeed = { _ in .recommended })
        async -> [ProbedPermission: PermissionState] {
        if !force, let fresh = freshSnapshot() { return fresh }
        let sources = self.sources
        let derived = await Task.detached(priority: .utility) {
            PermissionProbe.derive(sources: sources, need: need)
        }.value
        store(derived)
        return derived
    }

    private func store(_ derived: [ProbedPermission: PermissionState]) {
        lock.lock(); defer { lock.unlock() }
        snapshot = derived
        checkedAt = Date()
    }

    private func freshSnapshot() -> [ProbedPermission: PermissionState]? {
        lock.lock(); defer { lock.unlock() }
        guard let checkedAt, Date().timeIntervalSince(checkedAt) < ttl else { return nil }
        return snapshot
    }

    /// The synchronous gather + derive, exposed for tests. Must run off main.
    static func derive(sources: Sources,
                       need: (ProbedPermission) -> PermissionNeed) -> [ProbedPermission: PermissionState] {
        let rows = sources.bundleID().map(sources.rows) ?? [:]
        var out: [ProbedPermission: PermissionState] = [:]
        for permission in ProbedPermission.allCases {
            let found = rows[permission.tccService]
            let inputs = PermissionInputs(apiTrusted: sources.preflight(permission),
                                          row: found?.row,
                                          rowMatchesSelf: found?.matchesSelf,
                                          processLaunchedAt: sources.launchedAt(),
                                          need: need(permission))
            out[permission] = PermissionState.derive(inputs)
        }
        return out
    }
}
