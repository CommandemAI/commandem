import Foundation

// The Admiral status model (Mission m-92ecc379, design slices S8 and S11).
// `commandem admiral status --json` is the one source; this file decodes it
// tolerantly, turns open escalations into a wake packet for the composer, and
// builds the Bridge tile. Shells render and dispatch: every number here comes
// from the Go verb, nothing is recomputed.
//
// Naming: the user-facing name lives in ONE place, `AdmiralBranding.name`.
// The existing persona and summon (CommanderSummon, the `commander` subagent,
// stored keys) keep their names; `@admiral` and `@commander` both route to it.

enum AdmiralBranding {
    /// The name shown on the tab, tile and drafts, and the @ handle that routes
    /// a turn to the super binding (CommanderSummon accepts it as an alias).
    /// One line to rename.
    static let name = "Admiral"
}

struct AdmiralEscalation: Equatable {
    let id: String
    let trigger: String
    let level: Int
    let project: String
    let subject: String
    let evidence: String
    let since: String
    let sourceRef: String
}

struct AdmiralSourceHealth: Equatable {
    let name: String
    let ok: Bool
    let error: String?
}

struct AdmiralStatus: Equatable {
    enum State: String, Equatable { case watching, paused, offline, noQuota = "no_quota", unknown }
    var state: State
    var generatedAt: Date?
    var lastTick: Date?
    var nextWake: Date?
    var landedToday: Int
    var escalations: [AdmiralEscalation]
    var sources: [AdmiralSourceHealth]

    /// Open escalations per level 0...3 (index = level); out-of-range levels clamp.
    var countsByLevel: [Int] {
        var c = [0, 0, 0, 0]
        for e in escalations { c[min(3, max(0, e.level))] += 1 }
        return c
    }
}

enum AdmiralStatusResult: Equatable {
    case ok(AdmiralStatus)
    case unavailable(String)

    /// Tolerant decode: unknown fields are ignored, optional facts may be
    /// missing, a missing verb or non-zero exit is `.unavailable` with the
    /// stderr reason, never a crash.
    static func decode(ok: Bool, output: String, stderr: String = "", exitCode: Int32 = 0) -> AdmiralStatusResult {
        guard ok else {
            let firstLine = stderr.split(whereSeparator: \.isNewline).first.map(String.init)
                ?? output.split(whereSeparator: \.isNewline).first.map(String.init)
            return .unavailable(firstLine?.trimmingCharacters(in: .whitespaces) ?? "exit code \(exitCode)")
        }
        guard let data = output.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
              let c = root["admiral"] as? [String: Any] else {
            return .unavailable("the verb did not return an admiral object")
        }
        func str(_ v: Any?) -> String { (v as? String) ?? "" }
        let escalations: [AdmiralEscalation] = ((c["escalations"] as? [Any]) ?? []).compactMap { raw in
            guard let e = raw as? [String: Any] else { return nil }
            return AdmiralEscalation(id: str(e["id"]), trigger: str(e["trigger"]),
                                       level: (e["level"] as? Int) ?? 0, project: str(e["project"]),
                                       subject: str(e["subject"]), evidence: str(e["evidence"]),
                                       since: str(e["since"]), sourceRef: str(e["source_ref"]))
        }
        let sources: [AdmiralSourceHealth] = ((c["sources"] as? [Any]) ?? []).compactMap { raw in
            guard let s = raw as? [String: Any], let name = s["name"] as? String else { return nil }
            return AdmiralSourceHealth(name: name, ok: (s["ok"] as? Bool) ?? false, error: s["error"] as? String)
        }
        return .ok(AdmiralStatus(
            state: AdmiralStatus.State(rawValue: str(c["state"])) ?? .unknown,
            generatedAt: AdmiralDates.parse(c["generated_at"]),
            lastTick: AdmiralDates.parse(c["last_tick"]),
            nextWake: AdmiralDates.parse(c["next_wake"]),
            landedToday: (c["landed_today"] as? Int) ?? 0,
            escalations: escalations, sources: sources))
    }
}

enum AdmiralDates {
    /// How many formatters this process has built. A test guard: parsing must
    /// not build one per call.
    nonisolated(unsafe) private static var builtCount = 0
    private static let countLock = NSLock()
    static var formatterBuildCount: Int { countLock.lock(); defer { countLock.unlock() }; return builtCount }

    private static func build(_ options: ISO8601DateFormatter.Options?) -> ISO8601DateFormatter {
        countLock.lock(); builtCount += 1; countLock.unlock()
        let f = ISO8601DateFormatter()
        if let options { f.formatOptions = options }
        return f
    }

    // ISO8601DateFormatter is documented thread-safe for date(from:), so one
    // pair is shared. Building one costs an ICU locale load (seen on the main
    // thread in Bridge hang samples), so never build per call.
    nonisolated(unsafe) private static let plain = build(nil)
    nonisolated(unsafe) private static let frac = build([.withInternetDateTime, .withFractionalSeconds])

    static func parse(_ any: Any?) -> Date? {
        guard let s = any as? String, !s.isEmpty else { return nil }
        if let d = plain.date(from: s) { return d }
        return frac.date(from: s)
    }

    /// "just now", "5m ago", "3h ago", "2d ago".
    static func age(from date: Date, now: Date) -> String {
        let s = max(0, Int(now.timeIntervalSince(date)))
        if s < 60 { return "just now" }
        if s < 3600 { return "\(s / 60)m ago" }
        if s < 86_400 { return "\(s / 3600)h ago" }
        return "\(s / 86_400)d ago"
    }
}

// MARK: wake packet

enum AdmiralWakePacket {
    static let maxListed = 20
    static let maxFieldLength = 400

    private static func oneLine(_ s: String) -> String {
        let flat = s.components(separatedBy: .newlines).joined(separator: " ")
            .trimmingCharacters(in: .whitespaces)
        return flat.count > maxFieldLength ? String(flat.prefix(maxFieldLength)) + "..." : flat
    }

    /// The composer draft for the owner to review and send. Starts with the @
    /// handle so the send routes to the super binding. Nil when nothing is open.
    static func draft(for status: AdmiralStatus, handle: String = AdmiralBranding.name) -> String? {
        guard !status.escalations.isEmpty else { return nil }
        return packet(escalations: status.escalations, lead: "@\(handle) wake")
    }

    /// The shared packet: `lead` then the count line, then one block per
    /// escalation. Check now and the delivered Lookout wake both use it.
    static func packet(escalations: [AdmiralEscalation], lead: String) -> String {
        let n = escalations.count
        var lines = ["\(lead): \(n) open escalation\(n == 1 ? "" : "s"). "
            + "Propose an action for each, and say which you would take yourself and which need me."]
        for (i, e) in escalations.prefix(maxListed).enumerated() {
            lines.append("")
            lines.append("\(i + 1). [\(e.trigger) L\(e.level)] \(oneLine(e.project)): \(oneLine(e.subject))")
            if !e.evidence.isEmpty { lines.append("   Evidence: \(oneLine(e.evidence))") }
            if !e.since.isEmpty { lines.append("   Since: \(oneLine(e.since))") }
            if !e.sourceRef.isEmpty { lines.append("   Source: \(oneLine(e.sourceRef))") }
        }
        if n > maxListed { lines.append(""); lines.append("(\(n - maxListed) more not listed; run `commandem admiral status`.)") }
        return lines.joined(separator: "\n")
    }
}

// MARK: store

/// The seam for delivering a wake packet. Today the only conformer drops it in
/// the composer as a draft for the owner to send. The watch loop (S2) adds a
/// delivery that announces it to the tab with confirmation; nothing else here
/// changes.
protocol AdmiralWakeDelivery {
    @MainActor func deliver(_ packet: String)
}

struct AdmiralDraftDelivery: AdmiralWakeDelivery {
    let put: @MainActor (String) -> Void
    @MainActor func deliver(_ packet: String) { put(packet) }
}

@MainActor
final class AdmiralStatusStore: ObservableObject {
    static let shared = AdmiralStatusStore()

    enum Phase: Equatable {
        case idle
        case loading
        case loaded(AdmiralStatus)
        case unavailable(String)
    }

    /// Runs the verb. Non-isolated and async so it never runs on the main
    /// thread; tests inject a fake.
    typealias Runner = @Sendable (_ commandemPath: String?) async -> CommandemExec.Result

    nonisolated static let defaultRunner: Runner = { path in
        await CommandemExec.capture(commandemPath: path, ["admiral", "status", "--json"], timeout: 15)
    }

    @Published private(set) var phase: Phase = .idle
    @Published private(set) var checkedAt: Date?
    @Published private(set) var note: String?
    private let runner: Runner
    private var inFlight = false

    func setPhaseForPreview(_ p: Phase) { phase = p }

    private var pollTask: Task<Void, Never>?
    /// The interval the running poll loop uses (read back by the soak harness).
    private(set) var pollInterval: Duration = .seconds(60)

    /// The toolbar badge needs a fresh status without any view being open.
    /// One loop on the main actor that only awaits: the runner (a subprocess)
    /// is nonisolated and runs off the main thread.
    func startPolling(commandemPath: @escaping @MainActor () -> String?, interval: Duration = .seconds(60)) {
        guard pollTask == nil else { return }
        pollInterval = interval
        pollTask = Task { @MainActor [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                _ = await self.refresh(commandemPath: commandemPath())
                try? await Task.sleep(for: interval)
            }
        }
    }

    func stopPolling() { pollTask?.cancel(); pollTask = nil }

    /// Open escalations for the toolbar badge: zero unless a status loaded.
    var openEscalationCount: Int {
        if case .loaded(let s) = phase { return s.escalations.count }
        return 0
    }

    init(runner: @escaping Runner = AdmiralStatusStore.defaultRunner) { self.runner = runner }

    /// Fetches and publishes the status. Re-entrant calls while one is running
    /// are dropped. Returns the decoded result.
    @discardableResult
    func refresh(commandemPath: String?) async -> AdmiralStatusResult? {
        guard !inFlight else { return nil }
        inFlight = true
        defer { inFlight = false }
        if case .idle = phase { phase = .loading }
        let r = await runner(commandemPath)
        let result = AdmiralStatusResult.decode(ok: r.ok, output: r.output, stderr: r.stderr, exitCode: r.exitCode)
        switch result {
        case .ok(let s): phase = .loaded(s)
        case .unavailable(let why): phase = .unavailable(why)
        }
        checkedAt = Date()
        return result
    }

    /// "Check now": refresh, and when escalations are open hand a wake packet
    /// to `delivery`. Returns the owner-facing note.
    @discardableResult
    func checkNow(commandemPath: String?, delivery: AdmiralWakeDelivery) async -> String {
        note = "Checking..."
        let name = AdmiralBranding.name
        let message: String
        switch await refresh(commandemPath: commandemPath) {
        case .none: message = "A check is already running."
        case .some(.unavailable(let why)): message = "\(name) status unavailable: \(why)"
        case .some(.ok(let s)):
            if let packet = AdmiralWakePacket.draft(for: s) {
                delivery.deliver(packet)
                let n = s.escalations.count
                message = "Drafted \(n) escalation\(n == 1 ? "" : "s") for \(name). Review and send."
            } else {
                message = "Nothing open. \(name) has no escalations."
            }
        }
        note = message
        return message
    }
}

// MARK: Bridge tile

enum AdmiralTile {
    static let id = "admiral"

    private static func tile(_ value: String, _ detail: String?, tone: HomeTone = .neutral,
                             unknown: Bool = false, help: String? = nil) -> OverviewTile {
        OverviewTile(id: id, label: AdmiralBranding.name, value: value, detail: detail, systemImage: AdmiralBadge.tileImageToken,
                     tone: tone, unknown: unknown, destinationLabel: "Open", help: help)
    }

    /// The tile's extra lines (landed today, Lookout last check age), drawn in the
    /// tile's extra slot because the detail line is one line.
    static func extraLines(phase: AdmiralStatusStore.Phase, now: Date) -> [String] {
        guard case .loaded(let s) = phase else { return [] }
        var lines = ["\(s.landedToday) landed today"]
        if let t = s.lastTick ?? s.generatedAt { lines.append("Lookout checked " + AdmiralDates.age(from: t, now: now)) }
        return lines
    }

    static func make(phase: AdmiralStatusStore.Phase, now: Date) -> OverviewTile {
        let name = AdmiralBranding.name
        switch phase {
        case .idle, .loading:
            return tile("Checking...", nil, unknown: true)
        case .unavailable(let why):
            return tile("Unavailable", why, unknown: true, help: "\(name) status unavailable: \(why)")
        case .loaded(let s):
            let counts = s.countsByLevel
            let open = s.escalations.count
            let escalationLine = open == 0 ? "No open escalations"
                : "\(open) open (" + (1...3).reversed().compactMap { counts[$0] > 0 ? "L\($0) \(counts[$0])" : nil }
                    .joined(separator: ", ") + (counts[0] > 0 ? ", L0 \(counts[0])" : "") + ")"
            var help = ["\(stateTitle(s.state)). The Lookout is the always-on watcher for \(name).", escalationLine + "."]
            if let n = s.nextWake { help.append("Next wake \(n.formatted(date: .omitted, time: .shortened)).") }
            let bad = s.sources.filter { !$0.ok }
            if !bad.isEmpty { help.append("Source problems: " + bad.map { $0.name + ($0.error.map { ": " + $0 } ?? "") }.joined(separator: "; ") + ".") }
            return tile(stateTitle(s.state), escalationLine, tone: tone(s),
                        unknown: s.state == .unknown, help: help.joined(separator: "\n"))
        }
    }

    static func stateTitle(_ s: AdmiralStatus.State) -> String {
        switch s {
        case .watching: return "Lookout watching"
        case .paused: return "Lookout paused"
        case .offline: return "Lookout offline"
        case .noQuota: return "Lookout out of quota"
        case .unknown: return "Lookout state unknown"
        }
    }

    static func tone(_ s: AdmiralStatus) -> HomeTone {
        if s.state == .offline || s.state == .noQuota { return .failed }
        if s.countsByLevel[3] > 0 || s.state == .paused { return .needsYou }
        return s.escalations.isEmpty && s.state == .watching ? .good : .neutral
    }
}
