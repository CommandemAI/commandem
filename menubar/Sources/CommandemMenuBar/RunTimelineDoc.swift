import SwiftUI

// RunTimelineDoc renders the run-observability timeline (phase 382, the app
// half of `queue --timeline`): finished + in-flight runs grouped into lanes by
// dispatch kind, each lane line carrying the receipt join the Go core computed
// (turns, cost, verify-rejects, the phase-383 branch grade). The Go CLI is the
// source of truth (`queue --timeline --json`); this only draws it.
//
// RENDER DOCTRINE: the timeline is a potentially-long scrolled region, so it
// renders as ONE document (a single Text over an AttributedString), never a
// ForEach of composed rows. Finished runs carry no per-row action (kill is
// in-flight-only and stays in the row-based sections above), so the conversion
// costs no affordance -- the logDocText precedent. Caps ported per doctrine:
// a row budget + a per-task slice, since a read cap is not a render cap.
enum RunTimelineDoc {
    // One joined row of `queue --timeline --json`'s {"timeline":[{run,receipt}]}.
    // Decoded lossily field-by-field (contract-resilience doctrine: tolerate
    // absent receipt / unknown keys; never blank the pane on one bad row).
    struct Row: Decodable, Equatable {
        struct RunPart: Decodable, Equatable {
            let run_id: String
            let project: String
            let task: String?
            let phase: String
            let kind: String?
        }
        struct ReceiptPart: Decodable, Equatable {
            let turns: Int?
            let cost_usd: Double?
            let duration_s: Int?
            let verify_fails: Int?
            let branch: String?
            let graded: String?
        }
        let run: RunPart
        let receipt: ReceiptPart?
    }

    // One A2A bus ledger event (phase 388.6, additive "bus" key): the
    // stage/deliver/expire audit trail drawn as its own lane. Lossy decode.
    struct BusEvent: Decodable, Equatable {
        let ts: String?
        let event: String
        let to_project: String?
        let from_project: String?
    }

    private struct Wrapped: Decodable {
        let timeline: [Row]
        let bus: [BusEvent]?
    }

    static func decode(_ data: Data) -> [Row]? {
        decodeJSON(Wrapped.self, from: data, context: "queue-timeline")?.timeline
    }

    static func decodeBus(_ data: Data) -> [BusEvent] {
        decodeJSON(Wrapped.self, from: data, context: "queue-timeline")?.bus ?? []
    }

    /// Row budget: what a single Text LAYS OUT, not what the CLI returned.
    static let maxRows = 80
    /// Task slice: one pasted-novel task must not become an unbounded line.
    static let taskSlice = 60

    /// docText builds the whole timeline as one attributed document, grouped
    /// into kind lanes (conduct / orchestrate / single), newest lane content
    /// first as delivered by the CLI. Pure, so the contract is testable
    /// without a view. Returns the doc + how many rows the budget hid.
    /// Bus-lane budget: the ledger is capped CLI-side at 20; bound here too.
    static let maxBusRows = 20

    static func docText(_ rows: [Row], bus: [BusEvent] = []) -> (text: AttributedString, hidden: Int) {
        let shown = Array(rows.prefix(maxRows))
        let hidden = max(0, rows.count - shown.count)

        var lanes: [String: [Row]] = [:]
        var order: [String] = []
        for r in shown {
            let k = (r.run.kind?.isEmpty == false) ? r.run.kind! : "single"
            if lanes[k] == nil { order.append(k) }
            lanes[k, default: []].append(r)
        }

        var out = AttributedString()
        for (i, kind) in order.enumerated() {
            if i > 0 { out += AttributedString("\n") }
            var header = AttributedString("\(kind) lanes\n")
            header.font = .system(.caption, weight: .semibold)
            header.foregroundColor = .secondary
            out += header
            for r in lanes[kind] ?? [] {
                out += line(r)
            }
        }
        if !bus.isEmpty {
            var header = AttributedString("\nA2A bus (recent, project-keyed)\n")
            header.font = .system(.caption, weight: .semibold)
            header.foregroundColor = .secondary
            out += header
            for e in bus.prefix(maxBusRows) {
                var line = AttributedString("\(shortTS(e.ts))  ")
                line.font = .system(.caption, design: .monospaced)
                var ev = AttributedString(e.event)
                ev.font = .system(.caption, design: .monospaced, weight: .semibold)
                ev.foregroundColor = e.event == "delivered" ? StatusPalette.good
                    : (e.event == "expired" ? StatusPalette.warn : .secondary)
                line += ev
                var rest = AttributedString("  \(e.from_project ?? "operator") → \(e.to_project ?? "?")\n")
                rest.font = .system(.caption, design: .monospaced)
                rest.foregroundColor = .secondary
                line += rest
                out += line
            }
        }
        if hidden > 0 {
            var note = AttributedString("\n… \(hidden) older run(s) not shown (row budget \(maxRows)).")
            note.font = .caption
            note.foregroundColor = .secondary
            out += note
        }
        return (out, hidden)
    }

    private static func shortTS(_ iso: String?) -> String {
        guard let iso, iso.count >= 16 else { return "--:--" }
        // ISO 8601 "2026-09-11T02:05:27Z" -> "02:05" (display-only slice; the
        // full timestamp stays in the CLI/json).
        let t = iso.dropFirst(11).prefix(5)
        return String(t)
    }

    private static func line(_ r: Row) -> AttributedString {
        let rc = r.receipt
        var parts: [String] = []
        parts.append(shortID(r.run.run_id))
        parts.append(r.run.project)
        if let t = r.run.task, !t.isEmpty { parts.append(slice(t)) }
        var body = AttributedString(parts.joined(separator: "  ") + "  ")
        body.font = .system(.caption, design: .monospaced)

        var phase = AttributedString(r.run.phase)
        phase.font = .system(.caption, design: .monospaced, weight: .semibold)
        phase.foregroundColor = phaseColor(r.run.phase)
        body += phase

        var metrics: [String] = []
        if let d = rc?.duration_s, d > 0 { metrics.append("\(d)s") }
        if let t = rc?.turns, t > 0 { metrics.append("\(t)t") }
        if let c = rc?.cost_usd, c > 0 { metrics.append(String(format: "$%.2f", c)) }
        if let v = rc?.verify_fails, v > 0 { metrics.append("\(v)↺verify") }
        if !metrics.isEmpty {
            var m = AttributedString("  " + metrics.joined(separator: " · "))
            m.font = .system(.caption, design: .monospaced)
            m.foregroundColor = .secondary
            body += m
        }
        if let b = rc?.branch, !b.isEmpty {
            var br = AttributedString("  " + b)
            br.font = .system(.caption, design: .monospaced)
            br.foregroundColor = .secondary
            body += br
        }
        // The phase-383 grade badge: review is drawn to a FAILED branch check.
        switch rc?.graded {
        case "pass":
            var g = AttributedString("  ✓check")
            g.font = .system(.caption, design: .monospaced)
            g.foregroundColor = StatusPalette.good
            body += g
        case "fail":
            var g = AttributedString("  ✗check-FAILED")
            g.font = .system(.caption, design: .monospaced, weight: .semibold)
            g.foregroundColor = StatusPalette.bad
            body += g
        default: break
        }
        body += AttributedString("\n")
        return body
    }

    private static func phaseColor(_ p: String) -> Color {
        switch p {
        case "done": return StatusPalette.good
        case "failed", "killed": return StatusPalette.bad
        case "executing", "planning": return StatusPalette.info
        default: return .secondary
        }
    }

    private static func shortID(_ id: String) -> String {
        id.count > 14 ? String(id.suffix(14)) : id
    }

    private static func slice(_ s: String) -> String {
        s.count > taskSlice ? String(s.prefix(taskSlice)) + "…" : s
    }
}
