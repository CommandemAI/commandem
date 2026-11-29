import AppKit
import SwiftUI

/// The Plan Table as ONE document (design-review 18 slice P4). It replaces a
/// LazyVStack of `PlanTableLine` rows: a scrolled region renders as a document,
/// never as a stack of composed rows (CLAUDE.md).
///
/// AFFORDANCE LEDGER (written before the code; read from `tableView`,
/// `PlanTableLine` and `PlanTableRow` as they stood at af7e127fb):
/// - STAYS: click selects (same `selectedCardID`), arrows move the selection (now
///   through the text view's key handler instead of `onMoveCommand`), double-click
///   opens the Mission, Pin/Unpin by right-click, theater grouping with a group
///   header line, the Operation tick (now a ballot glyph at the start of the line,
///   toggled by the right-click item "Add to Operation preview" / "Remove from
///   Operation preview"; the Mission details panel keeps its own tick).
/// - MOVES: the comment-count badge button becomes a count in a "Comments" column
///   plus the right-click item "Comments"; the column header row is the first line
///   of the document (it scrolls with it) so it can never drift from the tab stops.
/// - LOST, stated: per-row hover highlight, the separate click target for the
///   comment badge, the status dot (the word in the Status column carries it) and
///   in-cell editing (there never was any in this table).
/// - COLUMNS: a column is drawn only when at least one shown row has its field
///   (priority, size, check, step, tasks, due, comments). Project is drawn only in
///   fleet scope. A missing value inside a drawn column is BLANK, never a dash.
/// - CAPS PORTED: title 160 characters (the list's cap), project 14, and the row
///   count is capped at `rowCap` with a "Show more" step, because a read cap is not
///   a render cap.
enum PlanTableDoc {
    static let rowCap = 200
    /// Faint tint of the label color over every other row (3 to 5 percent).
    static let zebraAlpha: CGFloat = 0.04
    /// Resolved per drawing appearance: white over a dark background, black over a light one.
    static let zebraFill = NSColor(name: nil) { appearance in
        let dark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        return (dark ? NSColor.white : NSColor.black).withAlphaComponent(zebraAlpha)
    }
    static let titleCap = PlanMissionsDoc.titleCap
    static let projectCap = PlanMissionsDoc.projectCap

    struct Group: Equatable {
        let label: String?
        let cards: [CommandemRoadmapBoard.Mission]
    }

    struct Columns: Equatable {
        var project = false
        var priority = false
        var size = false
        var check = false
        var step = false
        var tasks = false
        var due = false
        var comments = false
    }

    struct Inputs {
        var groups: [Group]
        var selectedID: String?
        var operationSelected: Set<String> = []
        var commentCounts: [String: Int] = [:]
        var showProject = true
        var showSteps = true
        var limit = PlanTableDoc.rowCap
        /// Width of the document. nil = unconstrained (every column drawn).
        var width: CGFloat?
    }

    /// The title always keeps at least this much room.
    static let minTitleWidth: CGFloat = 180

    static func checkWord(_ readiness: String?) -> String {
        switch readiness ?? "missing" {
        case "preflighted": return "Ready"
        case "needs_review": return "Review"
        case "draft": return "Draft"
        case "stale": return "Stale"
        case "failed": return "Failed"
        default: return ""
        }
    }

    static func statusWord(_ status: String) -> String {
        switch status {
        case "now": return "Now"
        case "next": return "Next"
        case "later": return "Later"
        case "done": return "Done"
        default: return status.capitalized
        }
    }

    /// Which columns the SHOWN rows actually have a field for.
    static func columns(_ rows: [CommandemRoadmapBoard.Mission], inputs: Inputs) -> Columns {
        var c = Columns()
        c.project = inputs.showProject
        for r in rows {
            if r.priority != nil { c.priority = true }
            if !(r.estimate ?? "").isEmpty { c.size = true }
            if !checkWord(r.gateReadiness).isEmpty { c.check = true }
            if inputs.showSteps, r.step != nil { c.step = true }
            if (r.tasksTotal ?? 0) > 0 { c.tasks = true }
            if !(r.due ?? "").isEmpty { c.due = true }
            if (inputs.commentCounts[r.id] ?? 0) > 0 { c.comments = true }
        }
        if let w = inputs.width { c = fit(c, width: w) }
        return c
    }

    /// Room left for the title (the last cell) at `width`.
    static func titleRoom(_ c: Columns, width: CGFloat) -> CGFloat {
        width - (tabStops(c).last ?? 0) - DocDecor.cardContentIndent
    }

    /// Drops the lowest-priority columns until the title has `minTitleWidth`.
    /// Marker, status and # are never dropped.
    static func fit(_ columns: Columns, width: CGFloat) -> Columns {
        var c = columns
        let order: [WritableKeyPath<Columns, Bool>] = [
            \.comments, \.due, \.step, \.tasks, \.size, \.check, \.priority, \.project]
        for key in order where titleRoom(c, width: width) < minTitleWidth {
            if c[keyPath: key] { c[keyPath: key] = false }
        }
        return c
    }

    /// Rows in painted order after the cap (group headers do not count).
    static func shown(_ inputs: Inputs) -> (rows: [CommandemRoadmapBoard.Mission], total: Int) {
        let all = inputs.groups.flatMap(\.cards)
        return (Array(all.prefix(inputs.limit)), all.count)
    }

    static func key(_ inputs: Inputs) -> Int {
        var h = Hasher()
        h.combine(inputs.selectedID); h.combine(inputs.showProject); h.combine(inputs.showSteps)
        h.combine(inputs.limit); h.combine(inputs.width); h.combine(inputs.operationSelected.sorted())
        for g in inputs.groups {
            h.combine(g.label)
            for c in g.cards.prefix(inputs.limit) {
                h.combine(c.id); h.combine(c.status); h.combine(c.title); h.combine(c.project)
                h.combine(c.priority); h.combine(c.estimate); h.combine(c.gateReadiness)
                h.combine(c.tasksDone); h.combine(c.tasksTotal); h.combine(c.due); h.combine(c.pinned)
                h.combine(c.step?.step_index); h.combine(inputs.commentCounts[c.id])
            }
        }
        return h.finalize()
    }

    private static func cap(_ s: String, _ n: Int) -> String {
        s.count > n ? String(s.prefix(n - 1)) + "\u{2026}" : s
    }

    /// Tab stops from the drawn columns only; the title is the last column and
    /// takes the rest of the width.
    static func tabStops(_ c: Columns) -> [CGFloat] {
        var x: CGFloat = DocDecor.cardContentIndent
        var stops: [CGFloat] = []
        func add(_ w: CGFloat) { x += w; stops.append(x) }
        add(44)                                   // marker glyphs
        add(48)                                   // status
        if c.project { add(104) }
        add(40)                                   // #
        if c.priority { add(34) }
        if c.size { add(38) }
        if c.check { add(58) }
        if c.step { add(PlanBoardSteps.columnWidth + 8) }
        if c.tasks { add(46) }
        if c.due { add(58) }
        if c.comments { add(40) }
        return stops
    }

    /// The painted text lines, for tests and for `build`.
    static func line(for m: CommandemRoadmapBoard.Mission, columns c: Columns,
                     selected: Bool, operationSelected: Bool, commentCount: Int?) -> String {
        var cells: [String] = []
        var marker = selected ? "\u{25B8}" : ""
        if m.pinned ?? false { marker += "\u{25C6}" }
        if operationSelected { marker += "\u{2611}" }
        cells.append(marker)
        cells.append(statusWord(m.status))
        if c.project { cells.append(cap(m.project, projectCap)) }
        cells.append("#\(m.index)")
        if c.priority { cells.append(m.priority.map { "P\($0)" } ?? "") }
        if c.size { cells.append(m.estimate ?? "") }
        if c.check { cells.append(checkWord(m.gateReadiness)) }
        if c.step { cells.append(m.step == nil ? "" : PlanBoardSteps.label(m.step)) }
        if c.tasks { cells.append((m.tasksTotal ?? 0) > 0 ? "\(m.tasksDone ?? 0)/\(m.tasksTotal ?? 0)" : "") }
        if c.due { cells.append((m.due ?? "").isEmpty ? "" : shortDue(m.due ?? "")) }
        if c.comments { cells.append((commentCount ?? 0) > 0 ? "\(commentCount ?? 0)" : "") }
        cells.append(cap(m.title, titleCap))
        return cells.joined(separator: "\t")
    }

    static func headerLine(_ c: Columns) -> String {
        var cells = ["", "Status"]
        if c.project { cells.append("Project") }
        cells.append("#")
        if c.priority { cells.append("Pri") }
        if c.size { cells.append("Size") }
        if c.check { cells.append("Check") }
        if c.step { cells.append("Step") }
        if c.tasks { cells.append("Tasks") }
        if c.due { cells.append("Due") }
        if c.comments { cells.append("Notes") }
        cells.append("Mission")
        return cells.joined(separator: "\t")
    }

    static func build(_ inputs: Inputs) -> PlanMissionsDoc.Built {
        let (rows, _) = shown(inputs)
        let cols = columns(rows, inputs: inputs)
        let ps = NSMutableParagraphStyle()
        ps.tabStops = tabStops(cols).map { NSTextTab(textAlignment: .left, location: $0, options: [:]) }
        ps.defaultTabInterval = 0
        ps.lineBreakMode = .byTruncatingTail
        ps.paragraphSpacing = 3
        ps.firstLineHeadIndent = DocDecor.cardContentIndent
        ps.headIndent = DocDecor.cardContentIndent
        ps.tailIndent = -DocDecor.cardContentIndent
        let groupStyle = NSMutableParagraphStyle()
        groupStyle.paragraphSpacingBefore = 12
        groupStyle.paragraphSpacing = 3
        groupStyle.firstLineHeadIndent = DocDecor.cardContentIndent
        groupStyle.headIndent = DocDecor.cardContentIndent
        let body = NSFont.systemFont(ofSize: 12)
        let small = NSFont.systemFont(ofSize: 11)
        let out = NSMutableAttributedString()
        out.append(NSAttributedString(string: headerLine(cols) + "\n", attributes: [
            .font: NSFont.systemFont(ofSize: 10, weight: .semibold),
            .foregroundColor: NSColor.secondaryLabelColor, .paragraphStyle: ps]))
        var ranges: [String: NSRange] = [:]
        var ids: [String] = []
        var labels: [String: String] = [:]
        var remaining = rows.count
        var rowIndex = 0
        for g in inputs.groups where remaining > 0 {
            if let label = g.label {
                out.append(NSAttributedString(string: "\(label)   \(g.cards.count)\n", attributes: [
                    .font: NSFont.systemFont(ofSize: 11, weight: .bold),
                    .foregroundColor: NSColor.secondaryLabelColor, .paragraphStyle: groupStyle]))
            }
            for m in g.cards.prefix(remaining) {
                let selected = m.id == inputs.selectedID
                let text = line(for: m, columns: cols, selected: selected,
                                operationSelected: inputs.operationSelected.contains(m.id),
                                commentCount: inputs.commentCounts[m.id]) + "\n"
                let start = out.length
                out.append(NSAttributedString(string: text, attributes: [
                    .font: body,
                    .foregroundColor: m.status == "done" ? NSColor.secondaryLabelColor : NSColor.labelColor,
                    .paragraphStyle: ps]))
                // The columns before the title read quieter than the title.
                if let firstTab = text.range(of: "\t", options: .backwards) {
                    let n = text.distance(from: text.startIndex, to: firstTab.lowerBound)
                    out.addAttributes([.font: small, .foregroundColor: NSColor.secondaryLabelColor],
                                      range: NSRange(location: start, length: n))
                }
                let range = NSRange(location: start, length: out.length - start)
                out.addAttribute(PlanMissionsDoc.missionIDAttr, value: m.id, range: range)
                if rowIndex % 2 == 1 {
                    // Zebra: a faint ink tint on every other row; a selected row replaces it below.
                    out.addAttribute(DocDecor.cardAttr, value: CardDecoration(
                        fill: zebraFill), range: range)
                }
                rowIndex += 1
                if selected {
                    out.addAttribute(DocDecor.cardAttr, value: CardDecoration(
                        fill: NSColor.controlAccentColor.withAlphaComponent(0.14),
                        stroke: NSColor.controlAccentColor.withAlphaComponent(0.35),
                        edge: .controlAccentColor), range: range)
                }
                ranges[m.id] = range
                ids.append(m.id)
                let state = PlanMissionsDoc.stateWord(status: m.status, readiness: m.gateReadiness,
                                                      blockedBy: 0, agent: nil)?.text
                labels[m.id] = [m.title, statusWord(m.status), state,
                                inputs.operationSelected.contains(m.id) ? "in Operation preview" : nil]
                    .compactMap { $0 }.joined(separator: ", ")
            }
            remaining -= min(remaining, g.cards.count)
        }
        return PlanMissionsDoc.Built(text: out, ids: ids, ranges: ranges, labels: labels)
    }
}

@MainActor enum PlanTableMemo {
    private static var entry: (key: Int, built: PlanMissionsDoc.Built)?
    static func built(key: Int, _ build: () -> PlanMissionsDoc.Built) -> PlanMissionsDoc.Built {
        if let e = entry, e.key == key { HarnessPhase.count("PlanTableMemo.hit"); return e.built }
        HarnessPhase.count("PlanTableMemo.miss")
        let b = build()
        entry = (key, b)
        return b
    }
}
