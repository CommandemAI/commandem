// Affordance ledger (audit F2): no unselected signal keeps a live row.
// Only the selected signal stays live, spliced at its document position.
// Select and Open canonical source become link runs; guarded mutations stay
// in the existing inspector. Lost: per-row hover chrome. Selection/copy and
// severity, state, resource, freshness, summary and evidence remain readable.
import SwiftUI

enum SignalsDoc {
    // RunTimelineDoc's 80-row render budget; an independent UTF-8 cap also
    // bounds pathological summaries. These are render caps, not read caps.
    static let maxRows = 80
    static let maxBytes = 32 * 1024
    static let fieldBytes = 240

    struct Document {
        var before = AttributedString()
        var after = AttributedString()
        var selected: CommandemMonitor.Signal?
        var shown = 0
        var visited = 0
        var bytes = 0
        var hidden = 0
    }

    static func clip(_ value: String) -> String {
        String(decoding: value.utf8.prefix(fieldBytes), as: UTF8.self)
            .replacingOccurrences(of: "\n", with: " ")
    }

    static func color(_ severity: String) -> Color {
        switch severity {
        case "critical": return StatusPalette.bad
        case "warning": return StatusPalette.warn
        case "ok": return StatusPalette.good
        default: return .secondary
        }
    }

    static func line(_ signal: CommandemMonitor.Signal, index: Int, now: Date) -> AttributedString {
        let isStale = signal.isStaleNow(at: now)
        // A stale signal never reads as critical: plain "stale" label, the
        // original severity kept in parentheses and in the data.
        let head = isStale ? "stale (was \(clip(signal.severity)))" : clip(signal.severity)
        var out = AttributedString("\(head) · \(clip(signal.kind)) · \(clip(signal.state))\n")
        out.foregroundColor = color(isStale ? "stale" : signal.severity)
        var title = AttributedString(clip(signal.summary))
        title.link = URL(string: "commandem-signal://select/\(index)")
        out += title
        out += AttributedString("\n\(clip(signal.evidence))\n\(clip(signal.project ?? signal.node ?? signal.provider ?? "fleet")) · \(clip(signal.observedAt))\(freshnessNote(signal, isStale: isStale, now: now))  ")
        if CommandemMonitor.sourceRoute(for: signal) != .unavailable {
            var open = AttributedString("Open canonical source")
            open.link = URL(string: "commandem-signal://open/\(index)")
            out += open
        }
        out += AttributedString("\n\n")
        return out
    }

    /// The trailing freshness phrase for a row. A condition not rechecked reads
    /// "last known down, checked 6h ago" (never calm); an aged-out event reads
    /// "stale"; an undated signal says its age is unknown.
    static func freshnessNote(_ signal: CommandemMonitor.Signal, isStale: Bool, now: Date) -> String {
        if isStale { return " · stale, observed \(monitorAgo(signal.observedAt, now: now))" }
        if signal.ageUnknown == true { return " · age unknown" }
        if signal.unconfirmed == true {
            return " · last known \(clip(signal.state)), checked \(monitorAgo(signal.observedAt, now: now))"
        }
        return ""
    }

    static func build(_ signals: [CommandemMonitor.Signal], selectedID: String? = nil,
                      start: Int = 0, now: Date = Date()) -> Document {
        var doc = Document()
        // The caller pages the memoized results; each page gets exactly one
        // bounded traversal. No map/filter over the full source in this builder.
        for index in max(0, start)..<max(max(0, start), signals.count) {
            guard doc.shown < maxRows else { break }
            doc.visited += 1
            let signal = signals[index]
            let text = line(signal, index: index, now: now)
            let bytes = String(text.characters).utf8.count
            guard doc.bytes + bytes <= maxBytes else { break }
            doc.bytes += bytes
            doc.shown += 1
            if signal.id == selectedID {
                doc.selected = signal
            } else if doc.selected == nil {
                doc.before += text
            } else {
                doc.after += text
            }
        }
        doc.hidden = signals.count - doc.shown
        return doc
    }
}

struct SelectedSignalRow: View, Equatable {
    let signal: CommandemMonitor.Signal
    let onOpen: () -> Void
    static var bodyEvalProbe: ((String) -> Void)?
    static func == (lhs: Self, rhs: Self) -> Bool { lhs.signal == rhs.signal }
    var body: some View {
        let _ = Self.bodyEvalProbe?(signal.id)
        VStack(alignment: .leading, spacing: 4) {
            Text("\(signal.isStaleNow(at: Date()) ? "stale" : SignalsDoc.clip(signal.severity)) · \(SignalsDoc.clip(signal.state))")
                .foregroundStyle(SignalsDoc.color(signal.isStaleNow(at: Date()) ? "stale" : signal.severity))
            Text(SignalsDoc.clip(signal.summary)).fontWeight(.semibold)
            Text(SignalsDoc.clip(signal.evidence)).foregroundStyle(.secondary)
            Text(SignalsDoc.clip(signal.project ?? signal.node ?? signal.provider ?? "fleet"))
            if CommandemMonitor.sourceRoute(for: signal) != .unavailable {
                Button("Open canonical source", action: onOpen).buttonStyle(.link)
            }
        }
        .font(.caption).frame(maxWidth: .infinity, alignment: .leading)
        .padding(8).background(Color.accentColor.opacity(0.13))
    }
}

// Stored projection is invalidated by snapshot replacement / scope / committed
// (debounced) query, never by a body read or a raw composer keystroke.
struct SignalsProjection {
    var visible: [CommandemMonitor.Signal] = []
    var counts = CommandemMonitor.operationalCounts([])
    var scopes: [CommandemMonitor.Scope: Int] = [:]
    mutating func update(_ signals: [CommandemMonitor.Signal], scope: CommandemMonitor.Scope,
                         quickFilter: CommandemMonitor.QuickFilter?, query: String) {
        visible = CommandemMonitor.scoped(signals, scope: scope, quickFilter: quickFilter, query: query)
        counts = CommandemMonitor.operationalCounts(signals)
        scopes = Dictionary(uniqueKeysWithValues: CommandemMonitor.Scope.allCases.map {
            ($0, CommandemMonitor.scoped(signals, scope: $0).count)
        })
    }
}
