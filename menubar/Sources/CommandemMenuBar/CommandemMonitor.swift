import Foundation

// CommandemMonitor reads `commandem monitor --json` -- HTTP health
// check results for projects with a health_url configured. Pure
// transport; the Go side owns the checking, state persistence,
// and attention-policy integration.
enum CommandemMonitor {
    // SubResult is one synthetic check within a project's rollup (the
    // [[check]] breakdown: status / body / SSL per endpoint).
    struct SubResult: Decodable, Identifiable {
        let url: String
        let name: String?
        let status: String
        let statusCode: Int?
        let error: String?
        var id: String { (name ?? "") + url }
        enum CodingKeys: String, CodingKey {
            case url, name, status, error
            case statusCode = "status_code"
        }
    }

    struct CheckResult: Decodable, Identifiable {
        let project: String
        let url: String
        let status: String  // "up", "down", "unknown" (aggregate)
        let statusCode: Int?
        let latencyMS: Int64
        let error: String?
        let checkedAt: String  // RFC3339
        let checks: [SubResult]?  // per-check breakdown (multi-endpoint)

        var id: String { project }

        enum CodingKeys: String, CodingKey {
            case project, url, status, error, checks
            case statusCode = "status_code"
            case latencyMS = "latency_ms"
            case checkedAt = "checked_at"
        }
    }

    struct Report: Decodable {
        let results: [CheckResult]
    }

    // Snapshot is the additive, versioned contract behind the full Monitor
    // workspace. Timestamps stay as RFC3339 strings at the transport boundary;
    // ISODateCache parses them only when a row is rendered or classified.
    struct Snapshot: Decodable, Equatable {
        let schemaVersion: Int
        let generation: String?
        let generatedAt: String
        let signals: [Signal]
        let sources: [String: SourceStatus]
        /// Signals in the payload that could not be decoded and were dropped.
        /// Carried in the value (not only logged) so the view can say so.
        var droppedSignals: Int = 0
        // Identifiable unreadable updates remain unresolved until repaired/removed.
        var rejectedSignalIDs: Set<String> = []
        /// `observe --json` bridge_schema: present only on a CLI that publishes tiers and
        /// fix links. nil = an older CLI, never "zero".
        var bridgeSchema: Int? = nil

        enum CodingKeys: String, CodingKey {
            case generation, signals, sources
            case bridgeSchema = "bridge_schema"
            case schemaVersion = "schema_version"
            case generatedAt = "generated_at"
        }
    }

    struct Delta: Decodable, Equatable {
        let schemaVersion: Int
        let baseGeneration: String
        let generation: String
        let generatedAt: String
        let upsert: [Signal]
        let remove: [String]
        let sources: [String: SourceStatus]
        /// Upserted signals that could not be decoded and were dropped.
        var droppedSignals: Int = 0
        // Identifiable unreadable updates remain unresolved until repaired/removed.
        var rejectedSignalIDs: Set<String> = []

        enum CodingKeys: String, CodingKey {
            case generation, upsert, remove, sources
            case schemaVersion = "schema_version"
            case baseGeneration = "base_generation"
            case generatedAt = "generated_at"
        }
    }

    struct Transition: Identifiable, Equatable {
        let id: String
        let generation: String
        let operation: String
        let signalID: String
        let kind: String
        let correlationKey: String?
        let observedAt: String
    }

    // Severity rank is a fixed, tiny lookup -- compute it ONCE per signal
    // instead of twice per pairwise comparison inside the sort (orchestration
    // evidence doc roadmap-stall-20261029/FINDINGS.md Mechanism 3: a sample
    // caught a two-dictionary-lookup comparator running inside a full resort
    // on every single stream line). Cheap, zero-risk per the finding's own
    // recommendation.
    private static let severityRank: [String: Int] = ["critical": 0, "warning": 1, "info": 2, "healthy": 3]

#if DEBUG
    // Test-only counting seam (NOT timing -- see CLAUDE.md's "a soak rate
    // measured on a busy machine is not evidence" lesson; this dispatch's
    // own machine is loaded by parallel lanes too). `sortInvocations` is how
    // many times a full resort actually ran; `dictionaryRebuilds` is how
    // many times the whole signal map was rebuilt from a Snapshot's array.
    // Both are exactly 1 per `applying(_:to:)` BATCH call (any batch size)
    // and exactly N for N sequential single-delta calls -- the number the
    // regression probe below pins. Reset with resetApplyProbe().
    static var sortInvocations = 0
    static var dictionaryRebuilds = 0
    static func resetApplyProbe() {
        sortInvocations = 0
        dictionaryRebuilds = 0
    }
#endif

    /// Sort signals into the exact severity/observedAt/id order `applying`
    /// has always produced, but rank each signal once up front rather than
    /// re-looking it up from the dictionary inside every pairwise compare.
    private static func sortedSignals<C: Collection>(_ values: C) -> [Signal] where C.Element == Signal {
#if DEBUG
        sortInvocations += 1
#endif
        // Stale signals rank below every current one (same rule as Go's
        // gatherObserve); inside each group the order is unchanged.
        return values.map { ($0, ($0.stale == true ? 8 : 0) + (severityRank[$0.severity] ?? 4)) }
            .sorted {
                if $0.1 != $1.1 { return $0.1 < $1.1 }
                if $0.0.observedAt != $1.0.observedAt { return $0.0.observedAt > $1.0.observedAt }
                return $0.0.id < $1.0.id
            }
            .map(\.0)
    }

    /// What the Monitor says about signals it could not read. A snapshot with
    /// NO readable signals but some dropped is a FAILED read, never "empty";
    /// a large share (half or more) dropped is a PARTIAL snapshot.
    struct UnreadableNotice: Equatable {
        let text: String
        let failed: Bool
    }

    static func unreadableNotice(dropped: Int, readable: Int) -> UnreadableNotice? {
        guard dropped > 0 else { return nil }
        let total = dropped + readable
        if readable == 0 {
            return UnreadableNotice(text: "Snapshot unreadable: all \(dropped) signal\(dropped == 1 ? "" : "s") could not be read",
                                    failed: true)
        }
        if dropped * 2 >= total {
            return UnreadableNotice(text: "Partial snapshot: \(dropped) of \(total) signals could not be read",
                                    failed: false)
        }
        return UnreadableNotice(text: "\(dropped) signal\(dropped == 1 ? "" : "s") could not be read", failed: false)
    }

    static func applying(_ delta: Delta, to snapshot: Snapshot) -> Snapshot? {
        applying([delta], to: snapshot)
    }

    /// Apply a BATCH of deltas, in order, in one pass: one dictionary
    /// mutation sweep and one final sort for the whole batch, instead of a
    /// full dictionary rebuild + full stable sort per delta. The result is
    /// exactly what a caller gets by folding each delta through the
    /// single-delta `applying` in sequence -- the base_generation chain is
    /// still validated delta-by-delta (deltas[1] must chain off
    /// deltas[0].generation, and so on); only the dictionary rebuild and the
    /// sort are deferred to the end, since neither depends on an
    /// intermediate Snapshot actually existing.
    //
    // Fixes Mechanism 3 (orchestration evidence doc
    // roadmap-stall-20261029/FINDINGS.md): CommandemStream used to call the
    // single-delta form once per queued `monitor_delta` LINE as each line
    // arrived, paying a full dictionary rebuild + full stable sort per line
    // with no coalescing. Under a backlog (main thread starved while lines
    // queued in the pipe) that cost grew ~linearly with backlog depth --
    // sampled at ~87-90% of main-thread time in two hang samples. The stream
    // now coalesces consecutive monitor_delta lines and calls this once per
    // batch; see CommandemStream.flushMonitorDeltas.
    static func applying<S: Sequence>(_ deltas: S, to snapshot: Snapshot) -> Snapshot? where S.Element == Delta {
        guard let startGeneration = snapshot.generation else { return nil }
#if DEBUG
        dictionaryRebuilds += 1
#endif
        var byID = Dictionary(snapshot.signals.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var expectedBase = startGeneration
        var last: Delta?
        var rejected = snapshot.rejectedSignalIDs
        var unidentified = max(0, snapshot.droppedSignals - rejected.count)
        for delta in deltas {
            guard delta.schemaVersion == snapshot.schemaVersion,
                  delta.baseGeneration == expectedBase else { return nil }
            for id in delta.remove { byID.removeValue(forKey: id); rejected.remove(id) }
            for signal in delta.upsert { byID[signal.id] = signal; rejected.remove(signal.id) }
            for id in delta.rejectedSignalIDs {
                rejected.insert(id)
                // Retain prior severity/actions: a decode failure is not recovery.
                if var prior = byID[id] { prior.unconfirmed = true; byID[id] = prior }
            }
            expectedBase = delta.generation
            unidentified += max(0, delta.droppedSignals - delta.rejectedSignalIDs.count)
            last = delta
        }
        // An empty batch is a no-op (never produced by the stream's own
        // flush, which only fires when pendingMonitorDeltas is non-empty;
        // kept total for callers/tests that fold over an empty sequence).
        guard let last else { return snapshot }
        return Snapshot(schemaVersion: snapshot.schemaVersion, generation: last.generation,
                        generatedAt: last.generatedAt, signals: sortedSignals(byID.values),
                        sources: last.sources, droppedSignals: unidentified + rejected.count,
                        rejectedSignalIDs: rejected, bridgeSchema: snapshot.bridgeSchema)
    }

    static func transitions(for delta: Delta) -> [Transition] {
        let changed = delta.upsert.map {
            Transition(id: delta.generation + ":upsert:" + $0.id, generation: delta.generation,
                       operation: "upsert", signalID: $0.id, kind: $0.kind,
                       correlationKey: $0.correlationKey, observedAt: $0.observedAt)
        }
        let removed = delta.remove.map {
            Transition(id: delta.generation + ":remove:" + $0, generation: delta.generation,
                       operation: "remove", signalID: $0, kind: "unknown",
                       correlationKey: nil, observedAt: delta.generatedAt)
        }
        return changed + removed
    }

    struct Signal: Decodable, Identifiable, Equatable {
        let id: String
        let source: String
        let kind: String
        let state: String
        let severity: String
        let summary: String
        let evidence: String
        let observedAt: String
        let freshUntil: String
        let project: String?
        let agent: String?
        let provider: String?
        let account: String?
        let node: String?
        let correlationKey: String?
        let references: [Reference]
        let actions: [String]
        /// Go's action classification; nil only for an older CLI or fixture.
        var needsAction: Bool? = nil
        var gate: GateResult? = nil
        /// Go-computed at generation (`commandem observe --json`): the freshness
        /// deadline had passed. Absent from an older binary; see `isStaleNow`.
        var stale: Bool? = nil
        /// "stale" for a stale signal, else the original `severity` (which is
        /// kept intact in `severity`). Absent from an older binary.
        var effectiveSeverity: String? = nil
        /// A condition (service, capacity, health) whose last sample is past its
        /// recheck deadline: still true until re-sampled, shown as "last known".
        var unconfirmed: Bool? = nil
        /// The source recorded no timestamp; unknown age is never read as stale.
        var ageUnknown: Bool? = nil
        /// When an event (finished run, receipt) stops counting as current.
        var agesOutAt: String? = nil
        /// Go-owned Bridge section: 0 waiting, 1 trouble, 2 running, 3 quiet. nil = an older CLI;
        /// Swift never regrades from severity or evidence.
        var tier: Int? = nil
        /// Link between this signal and the run staged to fix it. nil = not published.
        var fix: Fix? = nil
        /// Typed quota percentage and failure streak, when the source recorded them.
        var usedPct: Double? = nil
        var consecutiveFailures: Int? = nil

        struct Fix: Decodable, Equatable {
            let state: String
            let runID: String?
            let at: String?
            let reason: String?
            enum CodingKeys: String, CodingKey { case state, at, reason; case runID = "run_id" }
        }

        enum CodingKeys: String, CodingKey {
            case id, source, kind, state, severity, summary, evidence, project
            case agent, provider, account, node, references, actions, gate, stale
            case needsAction = "needs_action"
            case effectiveSeverity = "effective_severity"
            case unconfirmed
            case ageUnknown = "age_unknown"
            case agesOutAt = "ages_out_at"
            case tier, fix
            case usedPct = "used_pct"
            case consecutiveFailures = "consecutive_failures"
            case observedAt = "observed_at"
            case freshUntil = "fresh_until"
            case correlationKey = "correlation_key"
        }

        func isStale(at now: Date) -> Bool {
            guard let deadline = ISODateCache.parse(freshUntil) else { return true }
            return deadline < now
        }

        /// The producer's verdict when it gave one, else the deadline check.
        /// A signal in a snapshot that merely aged past a live collection
        /// window is NOT stale (the snapshot-age line says that instead).
        func isStaleNow(at now: Date) -> Bool {
            if stale == true { return true }
            // Re-evaluate an event's own deadline so an old snapshot cannot
            // keep an aged-out event current. Live signals carry none (their
            // fresh_until is a collection window, not an observation age).
            if let agesOutAt, let deadline = ISODateCache.parse(agesOutAt), ageUnknown != true {
                return deadline < now
            }
            return stale ?? isStale(at: now)
        }

        /// Severity as displayed and counted: a stale signal is never "critical".
        var displaySeverity: String {
            if stale == true { return "stale" }
            return effectiveSeverity ?? severity
        }
    }

    struct GateResult: Decodable, Equatable {
        let contractID: String
        let contractRevision: String
        let status: String
        let claims: [GateClaim]
        let protectedInputs: [GateProtectedInput]
        let evidence: [GateEvidence]
        let limitations: [String]
        let legacy: GateLegacy?

        enum CodingKeys: String, CodingKey {
            case status, claims, evidence, limitations, legacy
            case contractID = "contract_id"
            case contractRevision = "contract_revision"
            case protectedInputs = "protected_inputs"
        }
    }

    struct GateClaim: Decodable, Equatable, Identifiable {
        let claimID: String
        let statement: String
        let status: String
        let checks: [GateCheck]
        let detail: String?
        var id: String { claimID }

        enum CodingKeys: String, CodingKey {
            case statement, status, checks, detail
            case claimID = "claim_id"
        }
    }

    struct GateCheck: Decodable, Equatable, Identifiable {
        let checkID: String
        let status: String
        let durationMS: Int64
        let evidenceIDs: [String]
        let detail: String?
        var id: String { checkID }

        enum CodingKeys: String, CodingKey {
            case status, detail
            case checkID = "check_id"
            case durationMS = "duration_ms"
            case evidenceIDs = "evidence_ids"
        }
    }

    struct GateProtectedInput: Decodable, Equatable, Identifiable {
        let kind: String
        let path: String?
        let status: String
        var id: String { kind + "\t" + (path ?? "") }
    }

    struct GateEvidence: Decodable, Equatable, Identifiable {
        let id: String
        let kind: String
        let path: String?
        let redacted: Bool?
    }

    struct GateLegacy: Decodable, Equatable {
        let verifyFails: Int?
        let testsRestored: Int?
        let vacuousVerify: Bool?
        let graded: String?

        enum CodingKeys: String, CodingKey {
            case graded
            case verifyFails = "verify_fails"
            case testsRestored = "tests_restored"
            case vacuousVerify = "vacuous_verify"
        }
    }

    struct Reference: Decodable, Identifiable, Equatable {
        let kind: String
        let id: String
        let url: String?
    }

    struct SourceStatus: Decodable, Equatable {
        let capturedAt: String
        let freshUntil: String
        let durationMS: Int64
        let count: Int
        let error: String?
        /// Agent-workbench lane projects left out of this source by default.
        var hiddenWorkbenches: Int? = nil
        /// Health entries for names that are not registered projects (hidden by default).
        var hiddenUnregistered: Int? = nil
        /// Registry files that failed to parse; their health shows as unregistered.
        var invalidConfigs: Int? = nil

        enum CodingKeys: String, CodingKey {
            case count, error
            case hiddenWorkbenches = "hidden_workbenches"
            case hiddenUnregistered = "hidden_unregistered"
            case invalidConfigs = "invalid_configs"
            case capturedAt = "captured_at"
            case freshUntil = "fresh_until"
            case durationMS = "duration_ms"
        }
    }

    enum Scope: String, CaseIterable {
        case all, action, runs, providers, privacy, fleet, services, projects
    }

    enum QuickFilter: String {
        case running, queued, approval, failed, offline, down, limited, stale
    }

    struct OperationalCounts: Equatable {
        let running: Int
        let queued: Int
        let approval: Int
        let failed: Int
        let offline: Int
        let down: Int
        let limited: Int
        let stale: Int
    }

    static func scoped(_ signals: [Signal], scope: Scope, quickFilter: QuickFilter? = nil,
                       query: String = "", now: Date = Date()) -> [Signal] {
        let matched = signals.filter { signal in
            let scopeMatch: Bool
            switch scope {
            case .all: scopeMatch = true
            // Needs action means a CURRENT critical/warning signal; stale ones
            // stay reachable in their own scope and under the Stale filter.
            // A skipped health check failed nothing, so it needs no action.
            // ACTIONABLE only: a project-health finding is an engineering-hygiene
            // audit (its own Projects scope; a project that truly needs you has
            // an "attention" signal), and a provider that does not report a
            // quota is "unknown", which is neutral, not something to act on.
            case .action:
                // New producers own policy. Keep f83beed42 only as the legacy
                // fallback, and continue aging old event snapshots locally.
                let legacy = (signal.severity == "critical" || signal.severity == "warning") &&
                    signal.kind != "project-health" && signal.state != "unknown"
                scopeMatch = !signal.isStaleNow(at: now) && (signal.needsAction ?? legacy)
            case .runs: scopeMatch = signal.source == "runs"
            case .providers: scopeMatch = signal.kind == "capacity" || signal.kind == "quota"
            case .privacy: scopeMatch = signal.kind == "privacy" || signal.source == "privacy"
            case .fleet: scopeMatch = signal.kind == "node" || signal.source == "fleet"
            case .services: scopeMatch = signal.kind == "service"
            case .projects: scopeMatch = signal.kind == "project-health"
            }
            guard scopeMatch else { return false }
            if let quickFilter {
                let match: Bool
                // Every counter except Stale counts current signals only.
                if quickFilter != .stale && signal.isStaleNow(at: now) { return false }
                switch quickFilter {
                case .running: match = ["running", "planning", "executing"].contains(signal.state)
                case .queued: match = signal.state == "queued"
                case .approval: match = signal.kind == "approval" || ["planned", "awaiting-approval", "awaiting_context_review"].contains(signal.state)
                case .failed: match = signal.state == "failed"
                case .offline: match = signal.kind == "node" && signal.state == "offline"
                case .down: match = signal.kind == "service" && signal.state == "down"
                case .limited: match = signal.kind == "quota" ||
                    (signal.kind == "capacity" && ["limited", "constrained"].contains(signal.state))
                case .stale: match = signal.isStaleNow(at: now)
                }
                guard match else { return false }
            }
            let needle = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            guard !needle.isEmpty else { return true }
            return [signal.summary, signal.evidence, signal.project ?? "", signal.provider ?? "",
                    signal.account ?? "", signal.node ?? "", signal.state, signal.source]
                .contains { $0.lowercased().contains(needle) }
        }
        return matched
    }

    /// The one quiet line for what the default view leaves out; nil when nothing is hidden.
    static func hiddenLine(_ sources: [String: SourceStatus]) -> String? {
        let lanes = sources.values.compactMap(\.hiddenWorkbenches).reduce(0, +)
        let unregistered = sources.values.compactMap(\.hiddenUnregistered).reduce(0, +)
        var parts: [String] = []
        if lanes > 0 { parts.append("\(lanes.formatted()) workbench lanes") }
        if unregistered > 0 { parts.append("\(unregistered.formatted()) names no longer registered") }
        guard !parts.isEmpty else { return nil }
        return "Hidden: " + parts.joined(separator: ", ")
    }

    /// Registry files that failed to parse: their health shows as unregistered,
    /// so say so separately and plainly.
    static func invalidConfigLine(_ sources: [String: SourceStatus]) -> String? {
        let invalid = sources.values.compactMap(\.invalidConfigs).reduce(0, +)
        guard invalid > 0 else { return nil }
        return "\(invalid) project config\(invalid == 1 ? "" : "s") unreadable"
    }

    static let hiddenHelp = "Workbench lanes are hidden by default, as in Status and Projects, and so are health results for names that are no longer registered projects (removed, renamed or archived). Nothing is deleted. The observe command's help lists how to include them."

    /// What the source banner and header label say. A source is "stale" when
    /// the snapshot's capture of it is older than its refresh window: every
    /// source was collected without error, so that describes the snapshot's
    /// age, not missing data. Only a source ERROR makes Monitor "partial".
    struct SourceHealth: Equatable {
        let banner: String
        let label: String
    }

    static func sourceHealth(errors: [(String, String)], staleSources: [String],
                             generatedAt: String, now: Date = Date(),
                             title: (String) -> String) -> SourceHealth? {
        if !errors.isEmpty {
            let parts = errors.map { "\(title($0.0)): \($0.1)" }
            let n = errors.count
            return SourceHealth(banner: "All signals are incomplete: " + parts.joined(separator: " · "),
                                label: "\(n) source error\(n == 1 ? "" : "s")")
        }
        guard !staleSources.isEmpty else { return nil }
        let age = monitorAge(generatedAt, now: now)
        let old = age == "now" || age == "?" ? "just past its refresh window" : "\(age) old"
        return SourceHealth(
            banner: "This snapshot is \(old). All sources were collected; "
                + staleSources.map(title).joined(separator: ", ") + " are due a refresh.",
            label: "snapshot due a refresh")
    }

    static func operationalCounts(_ signals: [Signal], now: Date = Date()) -> OperationalCounts {
        func count(_ filter: QuickFilter) -> Int {
            scoped(signals, scope: .all, quickFilter: filter, now: now).count
        }
        return OperationalCounts(running: count(.running), queued: count(.queued), approval: count(.approval),
                                 failed: count(.failed), offline: count(.offline), down: count(.down),
                                 limited: count(.limited), stale: count(.stale))
    }

    static func fetch(commandemPath: String?) async -> Report? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["monitor", "--json"])
        // `commandem monitor --json` exits 0 on success. Accept any
        // exit code as long as stdout is valid JSON (a single down
        // endpoint is still a valid check, not an error).
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "monitor")
    }

    static func fetchSnapshot(commandemPath: String?) async -> Snapshot? {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["observe", "--json"])
        guard let data = result.output.data(using: .utf8) else { return nil }
        return decodeJSON(Snapshot.self, from: data, context: "observe")
    }
}

/// Format an RFC3339 timestamp as a short local time string.
/// Delegates to the shared formatShortTime (CommandemPanes.swift) which
/// uses pre-allocated static formatters.
func monitorShortTime(_ ts: String) -> String {
    formatShortTime(ts)
}

/// Map a monitor status string to its display color.
func monitorStatusColor(_ status: String) -> MonitorColor {
    switch MonitorStatus(rawValue: status) {
    case .up:   return .up
    case .down: return .down
    default:    return .unknown  // .unknown / nil (unrecognized wire string)
    }
}

/// Status color semantic tokens (testable without SwiftUI).
enum MonitorColor: String {
    case up, down, unknown
}


// MARK: - Tolerant `observe` decoding
//
// The Go side marshals with `omitempty` and may emit `null` for a nil slice, so
// every list can be absent or null. Requiring them failed the whole snapshot
// on one row (516 real signals, one gate result with no `evidence` key: the
// Monitor read "unavailable"). Rules: a list is absent/null == empty; one
// malformed signal drops that signal, not the snapshot; a malformed gate
// drops the gate, not its signal. Required scalar identity fields stay
// required (a row without an id is not a row).

private struct DiscardedElement: Decodable { init(from decoder: Decoder) throws {} }
private struct RejectedSignalIdentity: Decodable { let id: String? }

/// An array whose malformed elements are dropped (and counted) rather than
/// failing the whole array.
private struct LossyList<Element: Decodable>: Decodable {
    let items: [Element]
    let dropped: Int
    let rejectedIDs: Set<String>
    init(from decoder: Decoder) throws {
        var container = try decoder.unkeyedContainer()
        var out: [Element] = []
        var unidentified = 0
        var rejected: Set<String> = []
        while !container.isAtEnd {
            if let element = try? container.decode(Element.self) {
                out.append(element)
            } else {
                if let identity = try? container.decode(RejectedSignalIdentity.self) {
                    if let id = identity.id, !id.isEmpty { rejected.insert(id) } else { unidentified += 1 }
                } else {
                    unidentified += 1
                    _ = try? container.decode(DiscardedElement.self)
                }
            }
        }
        let dropped = unidentified + rejected.count
        if dropped > 0 {
            FileHandle.standardError.write(
                Data("commandem-menubar: observe dropped \(dropped) malformed signal(s)\n".utf8))
        }
        items = out
        self.dropped = dropped
        rejectedIDs = rejected
    }
}

extension KeyedDecodingContainer {
    fileprivate func list<T: Decodable>(_ type: T.Type, _ key: Key) throws -> [T] {
        try decodeIfPresent([T].self, forKey: key) ?? []
    }
    fileprivate func lossySignals(_ key: Key) throws -> (items: [CommandemMonitor.Signal], dropped: Int, rejected: Set<String>) {
        let list = try decodeIfPresent(LossyList<CommandemMonitor.Signal>.self, forKey: key)
        return (list?.items ?? [], list?.dropped ?? 0, list?.rejectedIDs ?? [])
    }
}

extension CommandemMonitor.Snapshot {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try c.decode(Int.self, forKey: .schemaVersion)
        generation = try c.decodeIfPresent(String.self, forKey: .generation)
        generatedAt = try c.decode(String.self, forKey: .generatedAt)
        let lossy = try c.lossySignals(.signals)
        signals = lossy.items
        droppedSignals = lossy.dropped
        rejectedSignalIDs = lossy.rejected
        bridgeSchema = try c.decodeIfPresent(Int.self, forKey: .bridgeSchema)
        sources = try c.decodeIfPresent([String: CommandemMonitor.SourceStatus].self, forKey: .sources) ?? [:]
    }
}

extension CommandemMonitor.Delta {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = try c.decode(Int.self, forKey: .schemaVersion)
        baseGeneration = try c.decode(String.self, forKey: .baseGeneration)
        generation = try c.decode(String.self, forKey: .generation)
        generatedAt = try c.decode(String.self, forKey: .generatedAt)
        let lossy = try c.lossySignals(.upsert)
        upsert = lossy.items
        droppedSignals = lossy.dropped
        rejectedSignalIDs = lossy.rejected
        remove = try c.list(String.self, .remove)
        sources = try c.decodeIfPresent([String: CommandemMonitor.SourceStatus].self, forKey: .sources) ?? [:]
    }
}

extension CommandemMonitor.Signal {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        source = try c.decode(String.self, forKey: .source)
        kind = try c.decode(String.self, forKey: .kind)
        state = try c.decode(String.self, forKey: .state)
        severity = try c.decode(String.self, forKey: .severity)
        summary = try c.decode(String.self, forKey: .summary)
        evidence = try c.decodeIfPresent(String.self, forKey: .evidence) ?? ""
        observedAt = try c.decode(String.self, forKey: .observedAt)
        freshUntil = try c.decode(String.self, forKey: .freshUntil)
        project = try c.decodeIfPresent(String.self, forKey: .project)
        agent = try c.decodeIfPresent(String.self, forKey: .agent)
        provider = try c.decodeIfPresent(String.self, forKey: .provider)
        account = try c.decodeIfPresent(String.self, forKey: .account)
        node = try c.decodeIfPresent(String.self, forKey: .node)
        correlationKey = try c.decodeIfPresent(String.self, forKey: .correlationKey)
        references = try c.list(CommandemMonitor.Reference.self, .references)
        actions = try c.list(String.self, .actions)
        needsAction = try c.decodeIfPresent(Bool.self, forKey: .needsAction)
        // A malformed gate drops the gate, never its signal.
        gate = (try? c.decodeIfPresent(CommandemMonitor.GateResult.self, forKey: .gate)) ?? nil
        stale = try c.decodeIfPresent(Bool.self, forKey: .stale)
        effectiveSeverity = try c.decodeIfPresent(String.self, forKey: .effectiveSeverity)
        unconfirmed = try c.decodeIfPresent(Bool.self, forKey: .unconfirmed)
        ageUnknown = try c.decodeIfPresent(Bool.self, forKey: .ageUnknown)
        agesOutAt = try c.decodeIfPresent(String.self, forKey: .agesOutAt)
        tier = try c.decodeIfPresent(Int.self, forKey: .tier)
        // A malformed fix drops the fix link, never its signal.
        fix = (try? c.decodeIfPresent(Fix.self, forKey: .fix)) ?? nil
        usedPct = try c.decodeIfPresent(Double.self, forKey: .usedPct)
        consecutiveFailures = try c.decodeIfPresent(Int.self, forKey: .consecutiveFailures)
    }
}

extension CommandemMonitor.GateResult {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        contractID = try c.decode(String.self, forKey: .contractID)
        contractRevision = try c.decode(String.self, forKey: .contractRevision)
        status = try c.decode(String.self, forKey: .status)
        claims = try c.list(CommandemMonitor.GateClaim.self, .claims)
        protectedInputs = try c.list(CommandemMonitor.GateProtectedInput.self, .protectedInputs)
        evidence = try c.list(CommandemMonitor.GateEvidence.self, .evidence)
        limitations = try c.list(String.self, .limitations)
        legacy = try c.decodeIfPresent(CommandemMonitor.GateLegacy.self, forKey: .legacy)
    }
}

extension CommandemMonitor.GateClaim {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        claimID = try c.decode(String.self, forKey: .claimID)
        statement = try c.decode(String.self, forKey: .statement)
        status = try c.decode(String.self, forKey: .status)
        checks = try c.list(CommandemMonitor.GateCheck.self, .checks)
        detail = try c.decodeIfPresent(String.self, forKey: .detail)
    }
}

extension CommandemMonitor.GateCheck {
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        checkID = try c.decode(String.self, forKey: .checkID)
        status = try c.decode(String.self, forKey: .status)
        durationMS = try c.decodeIfPresent(Int64.self, forKey: .durationMS) ?? 0
        evidenceIDs = try c.list(String.self, .evidenceIDs)
        detail = try c.decodeIfPresent(String.self, forKey: .detail)
    }
}

extension CommandemMonitor.GateProtectedInput {
    enum CodingKeys: String, CodingKey { case kind, path, status }
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decode(String.self, forKey: .kind)
        path = try c.decodeIfPresent(String.self, forKey: .path)
        // `status` is omitempty on the Go side.
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
    }
}
