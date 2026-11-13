import SwiftUI

// SwarmLiveDoc decorates SwarmListDoc's read-only detail builder with
// PER-WORKER LINK RUNS -- S14, docs/design-swarms-workspace.md section 5 +
// section 9's affordance ledger ("Per worker: [steer] [kill] [budget]
// [remove] (pending only), [timeline] (opens a run), [receipt]"). The
// document itself stays SwarmListDoc.detailText's; this only supplies the
// `workerLinks` closure that builder now accepts, so the live page and the
// plain read-only detail pane never drift into two separate renderers of
// the same roster.
//
// DiffDoc's Stage/Discard precedent: an affordance INSIDE a document is a
// `.link` run routed through the host view's `.environment(\.openURL, ...)`,
// never a button embedded in the text (SwiftUI can't do that) and never a
// reason to promote this document to an NSTextView -- SwarmListDocView
// already established that a bounded, short-lived document like this one
// stays a plain `Text(AttributedString)` (its own doc comment explains why:
// no decorations, a few hundred rows at most).
//
// Gating is a RENDER decision stated explicitly by the design doc, not a
// policy duplication: [Remove] only where state is pending (the CLI's own
// message for a launched worker just redirects to `swarm kill`, so showing
// [Remove] there would promise the wrong verb); [Steer]/[Kill]/[Budget]
// only where state is launched AND the run's own PHASE is still in flight
// (not done/failed/killed) -- a worker's roster `state` never reverts from
// "launched" once it launches, even long after its run finishes, so state
// alone can't tell a currently-executing worker from a finished one.
// [Open run] shows whenever a run id exists, live or terminal -- inspecting
// a FINISHED worker's run is exactly "open a worker's run" too.
enum SwarmLiveDoc {
    static let actionScheme = "commandem"
    static let actionHost = "swarm-worker"

    /// The CLI verb each action maps to, named here once so the view layer
    /// and this doc agree on the vocabulary without a second source of truth.
    enum Action: String {
        case openRun = "open-run"
        case steer
        case kill
        case budget
        case remove
    }

    static func workerActionURL(swarm: String, worker: String, action: Action) -> URL? {
        var comps = URLComponents()
        comps.scheme = actionScheme
        comps.host = actionHost
        comps.path = "/" + worker
        comps.queryItems = [URLQueryItem(name: "swarm", value: swarm), URLQueryItem(name: "action", value: action.rawValue)]
        return comps.url
    }

    /// Parses a worker-action link back into (swarm, worker, action); nil
    /// for any foreign URL (including SwarmListDoc's own `commandem://swarm/
    /// <id>` navigation link, which has a different host) so a host view's
    /// openURL handler can try both parsers and fall through cleanly.
    static func parseWorkerAction(_ url: URL) -> (swarm: String, worker: String, action: Action)? {
        guard url.scheme == actionScheme, url.host == actionHost else { return nil }
        let worker = url.pathComponents.dropFirst().joined(separator: "/")
        guard !worker.isEmpty else { return nil }
        let items = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        guard let swarmID = items.first(where: { $0.name == "swarm" })?.value,
              let actionRaw = items.first(where: { $0.name == "action" })?.value,
              let action = Action(rawValue: actionRaw)
        else { return nil }
        return (swarmID, worker.removingPercentEncoding ?? worker, action)
    }

    /// The whole live-page document: SwarmListDoc's own detail builder,
    /// decorated with this swarm's per-worker link runs. Returns the plain
    /// (no-links) rendering when neither record nor report carries an id
    /// (nothing selected yet), matching SwarmListDoc.detailText's own
    /// "Select a squadron." fallback.
    static func docText(record: SwarmsModel.Record?, report: SwarmsModel.Report?,
                        now: Date = Date()) -> AttributedString {
        guard let swarmID = record?.id ?? report?.id else {
            return SwarmListDoc.detailText(record: record, report: report, now: now)
        }
        return SwarmListDoc.detailText(record: record, report: report, now: now) { id, state, phase, runID in
            actionsLine(swarm: swarmID, workerID: id, state: state, phase: phase, runID: runID)
        }
    }

    /// Run phases (vocab agent_phases) that mean "this worker's run is over,
    /// no live control still applies" -- a worker's roster STATE stays
    /// "launched" forever once it launches, so this is the only signal that
    /// tells a currently-executing worker apart from a finished one.
    private static let terminalRunPhases: Set<String> = ["done", "failed", "killed"]

    /// One worker's trailing link-run line, or nil when it has no live
    /// action and no run to open (a pending worker with nothing to remove
    /// is still possible to add this returns nil for, matching the "no
    /// extra line" contract).
    static func actionsLine(swarm: String, workerID: String, state: String?, phase: String?, runID: String?) -> AttributedString? {
        var runs: [AttributedString] = []
        if let runID, !runID.isEmpty {
            runs.append(link("Open run", swarm: swarm, worker: workerID, action: .openRun, color: .accentColor))
        }
        switch state {
        case SwarmWorkerStateVocab.launched.rawValue:
            let stillLive = !(phase.map { terminalRunPhases.contains($0) } ?? false)
            if stillLive {
                runs.append(link("Steer", swarm: swarm, worker: workerID, action: .steer, color: .accentColor))
                runs.append(link("Budget", swarm: swarm, worker: workerID, action: .budget, color: .accentColor))
                runs.append(link("Kill", swarm: swarm, worker: workerID, action: .kill, color: StatusPalette.bad))
            }
        case SwarmWorkerStateVocab.pending.rawValue:
            runs.append(link("Remove", swarm: swarm, worker: workerID, action: .remove, color: .secondary))
        default:
            break
        }
        guard !runs.isEmpty else { return nil }
        var out = AttributedString("  ")
        out.font = .caption2
        for (i, r) in runs.enumerated() {
            if i > 0 { out += AttributedString("  ·  ") }
            out += r
        }
        out += AttributedString("\n")
        return out
    }

    private static func link(_ label: String, swarm: String, worker: String, action: Action, color: Color) -> AttributedString {
        var s = AttributedString("[\(label)]")
        s.font = .system(.caption2, weight: .semibold)
        s.foregroundColor = color
        s.underlineStyle = .single
        s.link = workerActionURL(swarm: swarm, worker: worker, action: action)
        return s
    }
}
