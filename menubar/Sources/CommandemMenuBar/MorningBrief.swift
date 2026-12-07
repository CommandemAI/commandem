import SwiftUI

// The morning brief card at the top of the Bridge (Mission m-179a8ce1).
// `commandem brief --morning --json` is the one source and is built from
// deterministic Go data (the run ledger, owner steps, the nightly result, cached
// usage); nothing here recomputes it and no model writes any of it. Dismiss
// runs `commandem brief --morning --dismiss` once per tap (persisted per day by
// the verb): no preference is written and nothing is written per keystroke.

struct MorningBriefLine: Equatable {
    let project: String
    let text: String
}

/// One entry of the Go `failed_runs` list (same set as `failed_count`).
struct MorningBriefFailedRun: Equatable {
    let project: String
    let runID: String
    let label: String
    let endedAt: String
    let kind: String   // failed or killed
    var branch: String? = nil
}

struct MorningBrief: Equatable {
    var day: String
    var headline: String
    var quiet: Bool
    var landedCount: Int
    var landed: [MorningBriefLine]
    var failedCount: Int
    var failed: [MorningBriefLine]
    /// The window the Go failed count covers, and its per-project split (additive keys).
    var failedWindowHours: Int = 24
    var failedByProject: [String: Int] = [:]
    var failedRuns: [MorningBriefFailedRun] = []
    var stepsCount: Int
    var steps: [MorningBriefLine]
    var nightlyState: String
    var usageLines: [String]
    var dismissed: Bool

    /// Tolerant decode of {"morning_brief": {...}}: unknown fields are ignored,
    /// a missing verb or malformed output is nil (the card then stays hidden).
    static func decode(ok: Bool, output: String) -> MorningBrief? {
        guard ok, let data = output.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
              let b = root["morning_brief"] as? [String: Any] else { return nil }
        func str(_ v: Any?) -> String { (v as? String) ?? "" }
        func int(_ v: Any?) -> Int { (v as? Int) ?? 0 }
        func lines(_ v: Any?) -> [MorningBriefLine] {
            ((v as? [Any]) ?? []).compactMap { raw in
                guard let e = raw as? [String: Any] else { return nil }
                return MorningBriefLine(project: str(e["project"]), text: str(e["text"]))
            }
        }
        let steps = (b["owner_steps"] as? [String: Any]) ?? [:]
        let nightly = (b["nightly"] as? [String: Any]) ?? [:]
        let usage: [String] = ((b["usage"] as? [Any]) ?? []).compactMap { raw in
            guard let u = raw as? [String: Any] else { return nil }
            let who = [str(u["provider"]), str(u["account"])].filter { !$0.isEmpty }.joined(separator: " ")
            let used = (u["used_pct"] as? Double).map { String(format: "%.0f%% used", $0) } ?? "unknown"
            return "\(who): \(used)"
        }
        let failedRuns: [MorningBriefFailedRun] = ((b["failed_runs"] as? [Any]) ?? []).compactMap { raw in
            guard let e = raw as? [String: Any] else { return nil }
            return MorningBriefFailedRun(project: str(e["project"]), runID: str(e["run_id"]), label: str(e["label"]),
                                         endedAt: str(e["ended_at"]), kind: str(e["kind"]),
                                         branch: (e["branch"] as? String).flatMap { $0.isEmpty ? nil : $0 })
        }
        let byProject = ((b["failed_by_project"] as? [String: Any]) ?? [:]).compactMapValues { $0 as? Int }
        return MorningBrief(
            day: str(b["day"]), headline: str(b["headline"]), quiet: (b["quiet"] as? Bool) ?? false,
            landedCount: int(b["landed_count"]), landed: lines(b["landed"]),
            failedCount: int(b["failed_count"]), failed: lines(b["failed"]),
            failedWindowHours: (b["failed_window_hours"] as? Int) ?? 24, failedByProject: byProject, failedRuns: failedRuns,
            stepsCount: int(steps["count"]), steps: lines(steps["items"]),
            nightlyState: str(nightly["state"]), usageLines: usage,
            dismissed: (b["dismissed"] as? Bool) ?? false)
    }

    /// The card body as ONE string (one Text, no stack of rows): capped lists
    /// from the verb, "and N more" when the count is larger than the list.
    var bodyText: String {
        var out: [String] = []
        func section(_ title: String, _ items: [MorningBriefLine], _ count: Int) {
            guard count > 0 else { return }
            if !out.isEmpty { out.append("") }
            out.append("\(title) (\(count))")
            out.append(contentsOf: items.map { "  \($0.project): \($0.text)" })
            if count > items.count { out.append("  and \(count - items.count) more") }
        }
        section("Finished overnight", landed, landedCount)
        section("Failed in the last 24 hours", failed, failedCount)
        section("Waiting on you", steps, stepsCount)
        if !out.isEmpty { out.append("") }
        if nightlyState != "" { out.append("Nightly: \(nightlyState)") }
        if let tight = usageLines.first { out.append("Tightest usage: \(tight)") }
        return out.joined(separator: "\n")
    }
}

@MainActor
final class MorningBriefStore: ObservableObject {
    static let shared = MorningBriefStore()

    @Published private(set) var brief: MorningBrief?
    private var inFlight = false

    init(brief: MorningBrief? = nil) { self.brief = brief }

    /// A frozen store for previews and snapshots.
    static func fixture(_ brief: MorningBrief?) -> MorningBriefStore { MorningBriefStore(brief: brief) }

    /// Off the main thread (CommandemExec.capture is nonisolated); a missing verb
    /// leaves the last good brief, and the card stays hidden until there is one.
    func refresh(commandemPath: String?) async {
        guard !inFlight else { return }
        inFlight = true
        defer { inFlight = false }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["brief", "--morning", "--json"], timeout: 15)
        if let next = MorningBrief.decode(ok: r.ok, output: r.output), next != brief { brief = next }
    }

    /// Hides the card at once and records the day through the verb (one call).
    func dismiss(commandemPath: String?) {
        guard var b = brief, !b.dismissed else { return }
        b.dismissed = true
        brief = b
        Task { _ = await CommandemExec.capture(commandemPath: commandemPath, ["brief", "--morning", "--dismiss"], timeout: 15) }
    }
}

/// The card. It alone observes the store, so a refresh re-evaluates this card
/// and not the whole Bridge. The Dismiss button sits beside the headline it
/// dismisses.
struct MorningBriefCard: View {
    var commandemPath: String?
    @ObservedObject var store: MorningBriefStore = .shared
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let _ = RenderWatch.tick("MorningBriefCard")
        if let b = store.brief, !b.dismissed {
            VStack(alignment: .leading, spacing: Space.sm) {
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    DashSectionHeader(title: "Morning brief", systemImage: "sunrise.fill", count: nil,
                                      tone: b.failedCount > 0 || b.nightlyState == "failing" ? .failed : (b.stepsCount > 0 ? .needsYou : .neutral),
                                      line: b.headline)
                    Spacer(minLength: Space.sm)
                    Button("Dismiss for today") { store.dismiss(commandemPath: commandemPath) }
                        .controlSize(.small)
                        .accessibilityIdentifier("bridge.morningBrief.dismiss")
                }
                if !b.quiet {
                    Text(b.bodyText).font(HomeType.secondary).foregroundStyle(appearance.secondary)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("bridge.morningBrief")
        }
    }
}
