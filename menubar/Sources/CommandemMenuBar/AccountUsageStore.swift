import AppKit
import Foundation
import Observation

/// The label `usage --fleet --json --cached` puts on the report as a whole.
struct FleetUsageCache: Decodable, Equatable {
    let state: String
    var as_of: String? = nil
    var detail: String? = nil

    var cacheState: UsageCacheStateVocab? { UsageCacheStateVocab(rawValue: state) }
}

/// One account at its limit and how many chats sit on it (Go computes the join).
struct FleetLanesAtLimit: Decodable, Equatable {
    let provider: String
    let account: String
    let tabs: Int
}

extension FleetUsageRow {
    /// Go owns the thresholds. An absent or unrecognised value is unknown.
    var limitState: UsageLimitStateVocab {
        limit_state.flatMap(UsageLimitStateVocab.init(rawValue:)) ?? .unknown
    }
    var cacheState: UsageCacheStateVocab? {
        cache_state.flatMap(UsageCacheStateVocab.init(rawValue:))
    }
}

/// The one copy of per-account usage in the app.
///
/// Trigger (design review 21, 2026-11-13): the rows were private state of the
/// Home screen, fetched only while one widget was mounted, so no menu could
/// show usage next to an account. The probing verb measured 18.9 s under load,
/// so nothing on a click may call it. This store reads the cache-only verb on
/// a timer and on app activation, off the main thread, and every surface reads
/// the result from memory. Opening a menu never triggers a read.
///
/// A failed read keeps the previous rows and records the error; an empty or
/// stale cache arrives labelled from Go and is kept as that label.
@MainActor @Observable
final class AccountUsageStore {
    static let shared = AccountUsageStore()

    struct Snapshot: Equatable {
        var rows: [FleetUsageRow]
        var cache: FleetUsageCache?
        var lanesAtLimit: [FleetLanesAtLimit]
        // Local coverage state from lanes_at_limit_coverage, never the legacy source-status key.
        var lanesAtLimitStatus: String? = nil
        var sameAccount: [FleetSameAccount] = []
    }

    /// nil until the first successful read of this launch ("checking…").
    private(set) var snapshot: Snapshot?
    private(set) var lastSuccess: Date?
    /// The last read's failure, cleared by the next success.
    private(set) var lastError: String?
    private(set) var lastWarmError: String?

    // Kept raw snapshots are historical evidence. Presentation ages them on
    // every read, including when repeated refreshes fail for the same reason.
    private(set) var lastObservation: Date?
    private(set) var lastSuccessfulReadStarted: Date?
    var rows: [FleetUsageRow]? {
        _ = lastObservation
        return snapshot.map { AccountUsageFreshness.rows($0.rows, capturedAt: lastSuccessfulReadStarted, now: now(), forceStale: lastError != nil || lastWarmError != nil) }
    }
    var lanesAtLimit: [FleetLanesAtLimit] { snapshot?.lanesAtLimit ?? [] }
    /// The same-account warning for one account of one provider, from memory.
    func sameAccountNotice(provider: String, account: String) -> String? {
        snapshot?.sameAccount
            .first { $0.provider == provider && $0.accounts.contains { $0.caseInsensitiveCompare(account) == .orderedSame } }?
            .notice(for: account)
    }
    var lanesAtLimitStatus: String? {
        _ = lastObservation
        guard let raw = snapshot?.lanesAtLimitStatus else { return nil }
        guard lastError == nil, lastWarmError == nil, let capturedAt = lastSuccessfulReadStarted, now() >= capturedAt,
              now().timeIntervalSince(capturedAt) <= AccountUsageFreshness.laneLifetime else { return UsageLaneCoverageVocab.stale.rawValue }
        return raw
    }

    typealias Fetch = @Sendable (_ commandemPath: String?, _ args: [String]) async -> CommandemExec.Result

    static let cachedArguments = ["usage", "--fleet", "--json", "--cached"]
    /// The probing read. It is what refreshes the Codex quota snapshot and the
    /// estimate cache the cached read serves; it is slow and never awaited by UI.
    static let warmArguments = ["usage", "--fleet", "--json"]
    static let refreshInterval: TimeInterval = 60
    static let warmInterval: TimeInterval = 600

    @ObservationIgnored private let fetch: Fetch
    @ObservationIgnored private let now: () -> Date
    @ObservationIgnored private var path: () -> String? = { nil }
    @ObservationIgnored private var loop: Task<Void, Never>?
    @ObservationIgnored private var activation: NSObjectProtocol?
    @ObservationIgnored private var refreshing = false
    @ObservationIgnored private var warming = false
    @ObservationIgnored private var lastWarm: Date?

    init(fetch: @escaping Fetch = { path, args in
             await CommandemExec.capture(commandemPath: path, args, timeout: 120)
         },
         now: @escaping () -> Date = Date.init) {
        self.fetch = fetch
        self.now = now
    }

    /// App lifetime: a slow timer plus app activation. Idempotent.
    func start(commandemPath: @escaping () -> String?) {
        guard loop == nil else { return }
        path = commandemPath
        activation = NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
                Task { @MainActor in await self?.refresh() }
        }
        loop = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.refresh()
                await self.warmIfDue()
                try? await Task.sleep(nanoseconds: UInt64(Self.refreshInterval * 1_000_000_000))
            }
        }
    }

    /// Count of switch-triggered refreshes (a test and diagnostics witness).
    @ObservationIgnored private(set) var switchRefreshRequests = 0

    /// The default account changed: re-read the cache now instead of waiting
    /// for the timer. The read runs off the main thread (async fetch).
    func refreshAfterAccountSwitch() {
        switchRefreshRequests += 1
        Task { [weak self] in await self?.refresh() }
    }

    /// Reads the cache-only verb. Never probes a provider.
    func refresh(commandemPath: String? = nil) async {
        guard !refreshing else { return }
        refreshing = true
        defer { refreshing = false }
        let startedAt = now()
        let result = await fetch(commandemPath ?? path(), Self.cachedArguments)
        apply(result, startedAt: startedAt)
    }

    /// Runs the probing verb for its side effect on the caches, then re-reads.
    /// Home calls this on its slow tick while the Usage widget is mounted.
    func warm(commandemPath: String? = nil) async {
        let resolved = commandemPath ?? path()
        if !warming {
            warming = true
            lastWarm = now()
            let result = await fetch(resolved, Self.warmArguments)
            if result.ok { lastWarmError = nil }
            else { lastWarmError = "The usage refresh failed; retained values are not current." }
            warming = false
        }
        await refresh(commandemPath: resolved)
    }

    private func warmIfDue() async {
        if let lastWarm, now().timeIntervalSince(lastWarm) < Self.warmInterval { return }
        await warm()
    }

    enum Decoded: Equatable {
        case snapshot(Snapshot)
        case failure(String)
    }

    /// Pure. A failed command, undecodable output and an unknown schema are all
    /// failures with a reason, never an empty list.
    nonisolated static func decode(ok: Bool, output: String, stderr: String) -> Decoded {
        guard ok else {
            let reason = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            return .failure(reason.isEmpty ? "The usage read failed." : reason)
        }
        guard let data = output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(FleetUsageEnvelope.self, from: data) else {
            return .failure("The usage read returned output that could not be decoded.")
        }
        guard envelope.schema_version == 1 else {
            return .failure("The usage read returned schema \(envelope.schema_version), which this app does not know.")
        }
        return .snapshot(Snapshot(rows: envelope.rows, cache: envelope.cache,
                                  lanesAtLimit: envelope.lanes_at_limit ?? [],
                                  lanesAtLimitStatus: envelope.lanes_at_limit_coverage,
                                  sameAccount: envelope.same_account ?? []))
    }

    private func apply(_ result: CommandemExec.Result, startedAt: Date) {
        lastObservation = now()
        switch Self.decode(ok: result.ok, output: result.output, stderr: result.stderr) {
        case .failure(let reason):
            if lastError != reason { lastError = reason }
        case .snapshot(let next):
            if snapshot != next { snapshot = next }
            if lastError != nil { lastError = nil }
            lastSuccess = now()
            lastSuccessfulReadStarted = startedAt
        }
    }

#if DEBUG
    /// Snapshot and test seam: install a state without running a command.
    func setForTesting(_ snapshot: Snapshot?, error: String? = nil) {
        self.snapshot = snapshot
        lastSuccess = snapshot == nil ? nil : now()
        lastSuccessfulReadStarted = lastSuccess
        lastObservation = now()
        lastError = error
        lastWarmError = nil
    }
#endif
}

/// Local presentation arithmetic only; no probe, file access or quota threshold.
enum AccountUsageFreshness {
    static let staleAfter: TimeInterval = 900
    static let laneLifetime: TimeInterval = 45
    static func age(_ row: FleetUsageRow, capturedAt: Date? = nil, now: Date) -> Int? {
        var candidates: [Int] = []
        if let raw = row.as_of {
            let parser = ISO8601DateFormatter()
            var stamp = parser.date(from: raw)
            if stamp == nil { parser.formatOptions.insert(.withFractionalSeconds); stamp = parser.date(from: raw) }
            guard let stamp, stamp <= now else { return nil }
            candidates.append(Int(now.timeIntervalSince(stamp)))
        }
        if let seconds = row.freshness {
            guard seconds >= 0 else { return nil }
            var elapsed = 0
            if let capturedAt {
                guard capturedAt <= now else { return nil }
                elapsed = Int(now.timeIntervalSince(capturedAt))
            }
            guard seconds <= Int.max - elapsed else { return nil }
            candidates.append(seconds + elapsed)
        }
        return candidates.max()
    }
    static func rows(_ rows: [FleetUsageRow], capturedAt: Date?, now: Date, forceStale: Bool) -> [FleetUsageRow] {
        rows.map { source in
            var row = source
            guard row.used_pct != nil else { return row } // unknown never becomes zero
            let age = age(row, capturedAt: capturedAt, now: now)
            row.freshness = age
            if forceStale || age == nil || Double(age ?? 0) > staleAfter || row.cacheState == .stale || row.cacheState == .empty {
                row.cache_state = UsageCacheStateVocab.stale.rawValue
            }
            return row
        }
    }
    static func ageLabel(_ seconds: Int?) -> String {
        guard let seconds else { return "age unknown" }
        if seconds < 60 { return "age \(seconds)s" }
        if seconds < 3600 { return "age \(seconds / 60)m" }
        return "age \(seconds / 3600)h \((seconds % 3600) / 60)m"
    }
}
