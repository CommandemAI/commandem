import SwiftUI

// BridgeDoc: the Bridge screen's scrolled region as ONE attributed document
// (design-review 10 section 5, build order 18 slice B2). NO entry point yet.
//
// Affordance ledger (written before this code, see the Mission comment): rows
// are attributed runs, every action is a link run
// `commandem-bridge://<verb>/<id>` handled by a text-view delegate in the host,
// never SwiftUI Buttons. Stays: Open, Stop, Approve, Task only, Transfer
// reviewed, Cancel, Allow, Deny, Debrief, Retry, Retry on another account,
// Run check again, Check now, Fix with an agent, Nudge. Moves out of the
// document: Stop all runs, Allow runs again, Runner (fixed header). Lost:
// per-row hover chrome and per-row Equatable SwiftUI buttons.
//
// CAPS LIVE HERE. A read cap is not a render cap: task text 120 characters,
// evidence/detail 200, 8 rows per open section ("N more" expands in place,
// state held by the view), 80 rows per expanded section, a whole-document byte
// budget. One unbounded string in a document re-creates the wedge inside the fix.
enum BridgeDoc {
    static let taskCap = 120
    static let detailCap = 200
    static let expandedRowCap = 80
    static let maxBytes = 96 * 1024

    struct Document: Equatable {
        var text = AttributedString()
        var rowsShown = 0
        var bytes = 0
        /// True when the byte budget stopped the build early.
        var truncated = false
    }

    // MARK: text helpers

    /// One line, at most `limit` characters; an ellipsis marks a cut.
    static func clip(_ value: String, _ limit: Int) -> String {
        let flat = value.replacingOccurrences(of: "\n", with: " ").replacingOccurrences(of: "\r", with: " ")
        guard flat.count > limit else { return flat }
        return String(flat.prefix(limit)) + "…"
    }

    // MARK: links

    static let scheme = "commandem-bridge"

    static func url(for action: BridgeAction) -> URL? {
        var c = URLComponents()
        c.scheme = scheme
        c.host = action.verb.rawValue
        c.path = "/" + action.targetID
        return c.url
    }

    static func action(from url: URL) -> (verb: BridgeAction.Verb, id: String)? {
        guard url.scheme == scheme, let host = url.host?.lowercased(),
              let verb = BridgeAction.Verb.allCases.first(where: { $0.rawValue.lowercased() == host }) else { return nil }
        let id = String(url.path.dropFirst())
        guard !id.isEmpty else { return nil }
        return (verb, id)
    }

    /// Expand or collapse one squadron: `commandem-bridge://squadron/<id>`.
    static func squadronURL(_ id: String) -> URL? {
        var c = URLComponents()
        c.scheme = scheme
        c.host = "squadron"
        c.path = "/" + id
        return c.url
    }

    static func squadronToggle(from url: URL) -> String? {
        guard url.scheme == scheme, url.host?.lowercased() == "squadron" else { return nil }
        let id = String(url.path.dropFirst())
        return id.isEmpty ? nil : id
    }

    static func moreURL(_ id: BridgeSectionID) -> URL? { URL(string: "\(scheme)://more/\(id.rawValue)") }

    static func moreSection(from url: URL) -> BridgeSectionID? {
        guard url.scheme == scheme, url.host?.lowercased() == "more" else { return nil }
        let name = String(url.path.dropFirst()).lowercased()
        return BridgeSectionID.allCases.first { $0.rawValue.lowercased() == name }
    }

    // MARK: build

    private static func tone(_ id: BridgeSectionID) -> Color {
        switch id {
        case .trouble: return StatusPalette.bad
        case .waiting: return StatusPalette.warn
        default: return .secondary
        }
    }

    private static func ageText(_ row: BridgeRow, now: Date) -> String {
        if let label = row.ageLabel, !label.isEmpty { return label }
        guard let stamp = row.stamp, !stamp.isEmpty else { return "age unknown" }
        let age = monitorAgo(stamp, now: now)
        return age == "?" ? "age unknown" : age
    }

    private static func fixNote(_ state: String?) -> String? {
        switch state {
        case "staged"?: return "fix staged, waiting on you"
        case "running"?: return "being fixed by an agent run"
        case "failed"?: return "fix attempt failed"
        case "unconfirmed"?: return "fix not confirmed yet"
        default: return nil
        }
    }

    static func rowText(_ row: BridgeRow, now: Date, columns: Int) -> AttributedString {
        let taskLimit = min(taskCap, max(40, columns * 2))
        var out = AttributedString()
        var head = AttributedString((row.project.isEmpty ? "" : row.project + "  ") + clip(row.headline, taskLimit) + "\n")
        head.font = .subheadline
        out += head
        var facts: [String] = []
        if let phase = row.phase, !phase.isEmpty { facts.append(phase) }
        if row.kind != .squadron { facts.append(ageText(row, now: now)) }
        if let node = row.node, !node.isEmpty { facts.append("on \(clip(node, 40))") }
        if let note = fixNote(row.fixState) { facts.append(note) }
        if let title = row.squadronTitle, !title.isEmpty { facts.append("Squadron: " + clip(title, 60)) }
        if let id = row.forSignal, !id.isEmpty {
            facts.append("for: " + clip(row.forSummary ?? "signal \(id)", 80))
        }
        var meta = AttributedString("  " + facts.joined(separator: " · ") + "\n")
        meta.font = .caption
        meta.foregroundColor = .secondary
        out += meta
        if !row.detail.isEmpty {
            var detail = AttributedString("  " + clip(row.detail, min(detailCap, max(60, columns * 2))) + "\n")
            detail.font = .system(.caption, design: .monospaced)
            detail.foregroundColor = .secondary
            out += detail
        }
        if !row.actions.isEmpty {
            var line = AttributedString("  ")
            for (i, action) in row.actions.enumerated() {
                if i > 0 { line += AttributedString("  ") }
                var run = AttributedString(action.label)
                run.link = url(for: action)
                run.font = .caption
                run.foregroundColor = action.verb == .stop || action.verb == .deny ? StatusPalette.bad : .accentColor
                line += run
            }
            line += AttributedString("\n")
            out += line
        }
        out += AttributedString("\n")
        return out
    }

    static func build(plan: BridgePlan, now: Date, width: CGFloat = 640,
                      expanded: Set<BridgeSectionID> = [], expandedSquadrons: Set<String> = []) -> Document {
        let columns = max(30, Int(width / 7))
        var doc = Document()

        func append(_ piece: AttributedString) -> Bool {
            let bytes = String(piece.characters).utf8.count
            guard doc.bytes + bytes <= maxBytes else { doc.truncated = true; return false }
            doc.bytes += bytes
            doc.text += piece
            return true
        }

        if let note = plan.healthNote {
            var p = AttributedString(note + "\n\n")
            p.font = .caption
            p.foregroundColor = .secondary
            _ = append(p)
        }
        if let idle = plan.idleLine {
            var p = AttributedString(idle + "\n\n")
            p.font = .callout
            _ = append(p)
        }
        for section in plan.sections {
            if section.section == .squadrons, !section.squadrons.isEmpty {
                var head = AttributedString("Squadrons under way (\(section.total))\n")
                head.font = Font.subheadline.weight(.semibold)
                head.foregroundColor = tone(section.section)
                guard append(head) else { break }
                let cap = expanded.contains(.squadrons) ? expandedRowCap : BridgePlan.rowCap
                for sq in section.squadrons.prefix(cap) {
                    guard append(squadronText(sq, now: now, columns: columns, expanded: expandedSquadrons.contains(sq.id))) else { break }
                    doc.rowsShown += 1
                }
                if let stale = section.line {
                    var p = AttributedString(stale + "\n")
                    p.font = .caption
                    p.foregroundColor = StatusPalette.bad
                    _ = append(p)
                }
                let hidden = section.total - min(cap, section.squadrons.count)
                if hidden > 0, !doc.truncated {
                    var more = AttributedString("\(hidden) more\n\n")
                    more.font = .caption
                    more.link = moreURL(.squadrons)
                    more.foregroundColor = .accentColor
                    _ = append(more)
                }
                if doc.truncated { break }
            } else if section.unread, let line = section.line {
                var p = AttributedString(line + "\n\n")
                p.font = .caption
                p.foregroundColor = StatusPalette.bad
                guard append(p) else { break }
            } else if section.section.isList {
                var head = AttributedString("\(section.section.title) (\(section.total))\n")
                head.font = Font.subheadline.weight(.semibold)
                head.foregroundColor = tone(section.section)
                guard append(head) else { break }
                if section.section == .waiting, let note = plan.windowNote {
                    var n = AttributedString(note + "\n")
                    n.font = .caption2
                    n.foregroundColor = .secondary
                    _ = append(n)
                }
                let cap = expanded.contains(section.section) ? expandedRowCap : BridgePlan.rowCap
                let shown = section.rows.prefix(cap)
                for row in shown {
                    guard append(rowText(row, now: now, columns: columns)) else { break }
                    doc.rowsShown += 1
                }
                let hidden = section.total - shown.count
                if hidden > 0, !doc.truncated {
                    var more = AttributedString(expanded.contains(section.section)
                        ? "\(hidden) more not shown here.\n\n" : "\(hidden) more\n\n")
                    more.font = .caption
                    if !expanded.contains(section.section) {
                        more.link = moreURL(section.section)
                        more.foregroundColor = .accentColor
                    } else {
                        more.foregroundColor = .secondary
                    }
                    _ = append(more)
                }
                if let line = section.line {
                    var p = AttributedString("  " + line + "\n\n")
                    p.font = .caption
                    p.foregroundColor = .secondary
                    _ = append(p)
                }
                if doc.truncated { break }
            } else if let line = section.line {
                var p = AttributedString(line + "\n")
                p.font = .caption
                p.foregroundColor = .secondary
                guard append(p) else { break }
            }
        }
        if doc.truncated {
            var p = AttributedString("\nOutput capped. Narrow the project or open All signals.\n")
            p.font = .caption
            p.foregroundColor = .secondary
            doc.text += p
        }
        return doc
    }
}
