import AppKit
import SwiftUI

/// The Plan "Missions" list: one calm DOCUMENT, never a stack of composed rows
/// (docs/render-performance.md render-performance doctrine; the roadmap froze as rows and was
/// fixed as a document). One line per Mission: project, tasks done, gate state,
/// title. Everything else about a Mission (progress, note, actions) lives in the
/// details panel for the selected Mission, so a 1,000-Mission roadmap costs one
/// text layout and the selection costs one attribute.
///
/// Affordance ledger: docs/design-plan-missions-list.md.
enum PlanMissionsDoc {
    /// Workflow order. Done is appended only when asked for (Show Done) or when
    /// the scope itself is Done.
    static let order = ["now", "next", "later", "done"]
    static let missionIDAttr = NSAttributedString.Key("commandemPlanMissionID")
    /// Content cap: a read cap is not a render cap (docs/render-performance.md). The line is one
    /// physical line that truncates anyway; the cap keeps one outlier title
    /// from becoming a giant string in the document.
    static let titleCap = 160
    static let projectCap = 14

    static func gateLabel(_ readiness: String?) -> String {
        switch readiness ?? "missing" {
        case "preflighted": return "Preflighted"
        case "needs_review": return "Needs review"
        case "draft": return "Draft check"
        case "stale": return "Stale check"
        case "failed": return "Failed check"
        default: return "No check"
        }
    }

    // MARK: state words (design-review 13 section 4)

    /// The one word on a Mission's line. One slot, first match wins:
    /// an agent's live state, then Blocked by N, then the check's state, then
    /// Ready, then "No check" (quiet). A finished Mission has none.
    struct StateWord: Equatable {
        enum Tone: Equatable { case bad, warn, good, quiet }
        let text: String
        let tone: Tone
    }

    static func stateWord(status: String, readiness: String?, blockedBy: Int,
                          agent: String?) -> StateWord? {
        if status == "done" { return nil }
        if let agent { return StateWord(text: agent, tone: .warn) }
        if blockedBy > 0 { return StateWord(text: "Blocked by \(blockedBy)", tone: .warn) }
        switch readiness ?? "missing" {
        case "failed": return StateWord(text: "Check failed", tone: .bad)
        case "stale": return StateWord(text: "Check out of date", tone: .warn)
        case "draft", "needs_review": return StateWord(text: "Check not reviewed", tone: .warn)
        case "preflighted": return StateWord(text: "Ready", tone: .good)
        default: return StateWord(text: "No check", tone: .quiet)
        }
    }

    private static func color(_ tone: StateWord.Tone) -> NSColor {
        switch tone {
        case .bad: return .systemRed
        case .warn: return .systemOrange
        case .good: return .systemGreen
        case .quiet: return .tertiaryLabelColor
        }
    }

    /// How many things stand in front of each shown Mission: unfinished
    /// prerequisites, references that do not resolve, and other dependency
    /// problems. Resolved against EVERY loaded Mission (never just the scope),
    /// or a project tab would call a cross-project prerequisite missing.
    static func blockedCounts(rows: [CommandemRoadmapBoard.Mission],
                              all: [CommandemRoadmapBoard.Mission]) -> [String: Int] {
        guard all.contains(where: { !$0.dependsOn.isEmpty || !$0.dependencyIssues.isEmpty }) else { return [:] }
        let shown = Set(rows.map(\.id))
        var out: [String: Int] = [:]
        for node in CommandemRoadmapBoard.dependencyNodes(all) where shown.contains(node.id) {
            let otherIssues = node.issues.filter { issue in !node.unresolved.contains { issue.contains($0) } }
            let n = node.blockedBy.count + node.unresolved.count + otherIssues.count
            if n > 0 { out[node.id] = n }
        }
        return out
    }

    /// The agent word for a Mission with a linked run, by `ref`. Only a run
    /// that really names the Mission counts; an unlinked run says nothing here.
    static func agentWords(rows: [CommandemRoadmapBoard.Mission],
                           statesByRef: [String: [String]]) -> [String: String] {
        let rank = ["awaiting_approval": "Needs your approval", "running": "Agent running",
                    "failed_check": "Agent check failed", "queued": "Agent queued"]
        var out: [String: String] = [:]
        for c in rows {
            guard let states = statesByRef[c.ref] else { continue }
            for key in ["awaiting_approval", "running", "failed_check", "queued"] where states.contains(key) {
                out[c.id] = rank[key]; break
            }
        }
        return out
    }

    /// What the document's lines depend on beyond the Missions themselves.
    struct Style: Equatable {
        /// The project column repeats one word 60 times in project scope.
        var showProject = true
        /// Narrow project panes reserve space only for fields present in shown rows.
        var compactEmptyColumns = false
        var blocked: [String: Int] = [:]
        var agent: [String: String] = [:]
    }

    static func boardWord(_ status: String) -> String { status.prefix(1).uppercased() + status.dropFirst() }

    static func sectionTitle(_ status: String) -> String { status.uppercased() }

    /// The per-project Missions tab's scope: one project's Missions (now, next,
    /// later; Done only when asked for or when a search is typed, as the old tab
    /// did), filtered by a case-insensitive title/note query. Order is the
    /// caller's (the sort menu runs before this). Pure so the scope is a test.
    static func projectScoped(_ cards: [CommandemRoadmapBoard.Mission], project: String,
                              showDone: Bool, query: String) -> [CommandemRoadmapBoard.Mission] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        return cards.filter { c in
            guard c.project == project else { return false }
            if q.isEmpty { return showDone || c.status != "done" }
            return c.title.localizedCaseInsensitiveContains(q)
                || (c.note?.localizedCaseInsensitiveContains(q) ?? false)
        }
    }

    /// Note content caps for the details panel (a read cap is not a render cap,
    /// docs/render-performance.md): folded to `noteCap` characters with Show more; even the
    /// expanded text is bounded by `noteHardCap`.
    static let noteCap = 600
    static let noteHardCap = 6_000
    static func noteDisplay(_ note: String, expanded: Bool) -> (text: String, folded: Bool) {
        if expanded {
            return note.count > noteHardCap ? (String(note.prefix(noteHardCap)) + "\u{2026}", false) : (note, false)
        }
        return note.count > noteCap ? (String(note.prefix(noteCap)) + "\u{2026}", true) : (note, false)
    }

    /// Per-status counts over the scope (Done included even while hidden, so the
    /// count strip stays honest about what "Show Done" would reveal).
    static func counts(_ cards: [CommandemRoadmapBoard.Mission]) -> [String: Int] {
        var out: [String: Int] = [:]
        for c in cards { out[c.status, default: 0] += 1 }
        return out
    }

    /// The visible Missions in DISPLAY order: grouped by workflow status, keeping
    /// the caller's own order inside each group (the Plan sort menu's result).
    /// This single function feeds both the document and keyboard navigation so
    /// "next row" is always the row painted below.
    static func visible(_ cards: [CommandemRoadmapBoard.Mission],
                        showDone: Bool) -> [CommandemRoadmapBoard.Mission] {
        var groups: [String: [CommandemRoadmapBoard.Mission]] = [:]
        for c in cards { groups[c.status, default: []].append(c) }
        var out: [CommandemRoadmapBoard.Mission] = []
        for status in order where status != "done" || showDone {
            out += groups[status] ?? []
        }
        // A status outside the four (an older or newer CLI) is never silently
        // dropped: it follows Later.
        let known = Set(order)
        for (status, rows) in groups.sorted(by: { $0.key < $1.key }) where !known.contains(status) {
            out += rows
        }
        return out
    }

    /// Everything the document's pixels depend on, and nothing else. DocMemo
    /// keys on this so an unrelated body evaluation reuses the same instance.
    static func key(_ rows: [CommandemRoadmapBoard.Mission], selectedID: String?,
                    showDone: Bool, counts: [String: Int], style: Style = Style()) -> Int {
        var h = Hasher()
        h.combine(selectedID); h.combine(showDone); h.combine(style.showProject)
        h.combine(style.compactEmptyColumns)
        for s in order { h.combine(counts[s] ?? 0) }
        for c in rows {
            h.combine(c.id); h.combine(c.status); h.combine(c.title)
            h.combine(c.project); h.combine(c.tasksDone); h.combine(c.tasksTotal)
            h.combine(c.gateReadiness); h.combine(c.pinned)
            h.combine(style.blocked[c.id]); h.combine(style.agent[c.id])
        }
        return h.finalize()
    }

    struct Built {
        let text: NSAttributedString
        /// Mission ids in painted order (matches `visible`).
        let ids: [String]
        let ranges: [String: NSRange]
        /// VoiceOver label per Mission id (title and state words). Absent = the
        /// painted line, tabs read as commas.
        var labels: [String: String] = [:]
    }

    // A single shown-row occupancy mask feeds both cells and tab stops. Natural
    // state advances are measured only on a document memo miss, never on scroll.
    private static func tabs(showProject: Bool, marker: Bool, tasks: Bool,
                             state: Bool, stateWidth: CGFloat) -> [CGFloat] {
        var widths: [CGFloat] = []
        if marker { widths.append(18) }
        if showProject { widths.append(102) }
        if tasks { widths.append(42) }
        if state { widths.append(stateWidth) }
        var x = DocDecor.cardContentIndent
        return widths.map { x += $0; return x }
    }

    private static func lineStyle(tabs: [CGFloat]) -> NSParagraphStyle {
        let ps = NSMutableParagraphStyle()
        ps.tabStops = tabs.map {
            NSTextTab(textAlignment: .left, location: $0, options: [:])
        }
        ps.defaultTabInterval = 0
        ps.lineBreakMode = .byTruncatingTail
        ps.paragraphSpacing = 3
        ps.firstLineHeadIndent = DocDecor.cardContentIndent
        ps.headIndent = DocDecor.cardContentIndent
        ps.tailIndent = -DocDecor.cardContentIndent
        return ps
    }

    private static func headerStyle(first: Bool) -> NSParagraphStyle {
        let ps = NSMutableParagraphStyle()
        ps.paragraphSpacingBefore = first ? 2 : 16
        ps.paragraphSpacing = 4
        ps.firstLineHeadIndent = DocDecor.cardContentIndent
        ps.headIndent = DocDecor.cardContentIndent
        return ps
    }

    static func build(_ rows: [CommandemRoadmapBoard.Mission], selectedID: String?,
                      counts: [String: Int], style: Style = Style()) -> Built {
        let out = NSMutableAttributedString()
        var ranges: [String: NSRange] = [:]
        var ids: [String] = []
        var labels: [String: String] = [:]
        let title = NSFont.systemFont(ofSize: 13, weight: .medium)
        let small = NSFont.systemFont(ofSize: 11)
        let mono = NSFont.monospacedDigitSystemFont(ofSize: 11, weight: .regular)
        var words: [String: StateWord] = [:]
        for row in rows {
            words[row.id] = stateWord(status: row.status, readiness: row.gateReadiness,
                blockedBy: style.blocked[row.id] ?? 0, agent: style.agent[row.id])
        }
        let compact = style.compactEmptyColumns
        let marker = !compact || rows.contains { $0.id == selectedID || ($0.pinned ?? false) }
        let tasks = !compact || rows.contains { ($0.tasksTotal ?? 0) > 0 }
        let state = !compact || !words.isEmpty
        let stateWidth: CGFloat = compact
            ? ceil(words.values.map { ($0.text as NSString).size(withAttributes: [.font: small]).width }.max() ?? 0) + Space.sm
            : 124
        let line = lineStyle(tabs: tabs(showProject: style.showProject, marker: marker,
            tasks: tasks, state: state, stateWidth: stateWidth))
        var currentStatus: String?
        var firstHeader = true
        for c in rows {
            if c.status != currentStatus {
                currentStatus = c.status
                let n = counts[c.status] ?? 0
                let header = NSMutableAttributedString(
                    string: sectionTitle(c.status) + "   ",
                    attributes: [.font: NSFont.systemFont(ofSize: 11, weight: .bold),
                                 .foregroundColor: NSColor.secondaryLabelColor,
                                 .paragraphStyle: headerStyle(first: firstHeader)])
                header.append(NSAttributedString(
                    string: "\(n)\n",
                    attributes: [.font: mono, .foregroundColor: NSColor.tertiaryLabelColor,
                                 .paragraphStyle: headerStyle(first: firstHeader)]))
                out.append(header)
                firstHeader = false
            }
            let start = out.length
            let selected = c.id == selectedID
            let pinned = c.pinned ?? false
            func run(_ s: String, _ font: NSFont, _ color: NSColor) {
                out.append(NSAttributedString(string: s, attributes: [
                    .font: font, .foregroundColor: color, .paragraphStyle: line]))
            }
            var hasCell = false
            func cell(_ text: String, _ font: NSFont, _ color: NSColor) {
                run((hasCell ? "\t" : "") + text, font, color)
                hasCell = true
            }
            if marker {
                cell(selected ? "\u{25B8}" : (pinned ? "\u{25C6}" : ""), small,
                     selected || pinned ? .controlAccentColor : .tertiaryLabelColor)
            }
            if style.showProject {
                let project = c.project.count > projectCap
                    ? String(c.project.prefix(projectCap - 1)) + "\u{2026}" : c.project
                cell(project, small, .secondaryLabelColor)
            }
            // A missing value stays blank within a retained column.
            if tasks {
                let value = (c.tasksTotal ?? 0) > 0 ? "\(c.tasksDone ?? 0)/\(c.tasksTotal ?? 0)" : ""
                cell(value, mono, value.isEmpty ? .tertiaryLabelColor : .secondaryLabelColor)
            }
            let word = words[c.id]
            if state { cell(word?.text ?? "", small, word.map { color($0.tone) } ?? .tertiaryLabelColor) }
            let t = c.title.count > titleCap ? String(c.title.prefix(titleCap)) + "\u{2026}" : c.title
            cell(t, title, c.status == "done" ? .secondaryLabelColor : .labelColor)
            run("\n", small, .clear)
            let range = NSRange(location: start, length: out.length - start)
            out.addAttribute(missionIDAttr, value: c.id, range: range)
            if selected {
                out.addAttribute(DocDecor.cardAttr, value: CardDecoration(
                    fill: NSColor.controlAccentColor.withAlphaComponent(0.14),
                    stroke: NSColor.controlAccentColor.withAlphaComponent(0.35),
                    edge: .controlAccentColor), range: range)
            }
            ranges[c.id] = range
            ids.append(c.id)
            labels[c.id] = [c.title, boardWord(c.status), word?.text].compactMap { $0 }.joined(separator: ", ")
        }
        return Built(text: out, ids: ids, ranges: ranges, labels: labels)
    }
}

/// One-entry memo for the built document, keyed by everything the pixels depend on
/// (the DocMemo rule: the same instance while content is unchanged, so the
/// representable's identity check stays O(1)).
@MainActor enum PlanMissionsMemo {
    private static var entry: (key: Int, built: PlanMissionsDoc.Built)?
    static func built(key: Int, _ build: () -> PlanMissionsDoc.Built) -> PlanMissionsDoc.Built {
        if let e = entry, e.key == key { return e.built }
        let b = build()
        entry = (key, b)
        return b
    }
}

/// The Plan pane's views. The raw values are the persisted contract
/// (`commandem.plan.view`); "Board" is shown as "Kanban". Missions is the default
/// (owner decision 2026-11-11); an owner who explicitly picked another view keeps it.
enum PlanViewMode: String, CaseIterable {
    case missions = "Missions"
    case table = "Table"
    case board = "Board"
    case timeline = "Timeline"
    case dependencies = "Dependencies"

    static let storageKey = "commandem.plan.view"
    var label: String { self == .board ? "Kanban" : rawValue }
    /// An absent or unknown saved value never blanks the pane: it is the default.
    static func resolve(_ raw: String?) -> PlanViewMode {
        raw.flatMap(PlanViewMode.init(rawValue:)) ?? .missions
    }
}

/// Selection movement over the painted order (pure; the view only applies it).
enum PlanMissionNavigation {
    static func moved(from current: String?, by delta: Int, in ids: [String]) -> String? {
        guard !ids.isEmpty else { return nil }
        guard let current, let i = ids.firstIndex(of: current) else { return ids[0] }
        let (sum, overflow) = i.addingReportingOverflow(delta)
        let next = overflow ? (delta < 0 ? 0 : ids.count - 1) : sum
        return ids[min(max(next, 0), ids.count - 1)]
    }

    /// Keeps a still-visible selection; otherwise the first line (nil when empty).
    static func reconciled(_ current: String?, in ids: [String]) -> String? {
        guard let first = ids.first else { return nil }
        if let current, ids.contains(current) { return current }
        return first
    }
}

/// What the details panel offers for a Mission: the affordances that used to sit
/// on every row. Pure, so "nothing was lost" is a test, and a disabled action
/// always says why.
enum PlanMissionActions {
    enum Kind: Hashable {
        case workInChat, launch
        case comments, rename, move, tracker, delete, pin, week, open, operation
        /// Project scope only: reorder within the roadmap file.
        case moveEarlier, moveLater
    }
    /// The per-project Missions tab (Project > Missions) shows this panel too.
    /// `position` is the Mission's 1-based file position, `count` the roadmap's size.
    struct ProjectScope: Equatable { let position: Int; let count: Int }
    struct Action: Equatable {
        let kind: Kind
        let title: String
        let systemImage: String
        let enabled: Bool
        let disabledReason: String?
        /// Destructive or outward-facing: the panel asks before doing it.
        let confirms: Bool
    }
    struct Offered: Equatable {
        let primary: [Action]
        let secondary: [Action]
    }

    static func offered(for card: CommandemRoadmapBoard.Mission, isWorking: Bool,
                        projectScope: ProjectScope? = nil) -> Offered {
        let durable = card.missionID != nil
        func a(_ kind: Kind, _ title: String, _ icon: String, enabled: Bool = true,
               why: String? = nil, confirms: Bool = false) -> Action {
            Action(kind: kind, title: title, systemImage: icon, enabled: enabled,
                   disabledReason: enabled ? nil : why, confirms: confirms)
        }
        let busy = "Another change is in flight."
        let noID = "This Mission has no durable id yet."
        let pinned = card.pinned ?? false
        let primary = [
            a(.workInChat, "Work in Chat", "bubble.left.and.text.bubble.right"),
            a(.launch, "Launch", "paperplane", enabled: durable, why: noID + " It cannot be launched."),
        ]
        var secondary = [
            a(.comments, "Comments", "text.bubble"),
            a(.rename, "Rename", "pencil", enabled: !isWorking, why: busy),
            a(.move, "Move", "arrow.left.arrow.right", enabled: !isWorking, why: busy),
            a(.tracker, "Tracker", "arrow.up.right.square", enabled: !isWorking, why: busy, confirms: true),
            a(.pin, pinned ? "Unpin" : "Pin", pinned ? "pin.fill" : "pin", enabled: !isWorking, why: busy),
            a(.week, "Week", "calendar.badge.plus", enabled: !isWorking, why: busy),
            a(.open, "Open Mission", "arrow.up.forward.app"),
            a(.operation, "Operation preview", "checklist",
              enabled: OperationPlanSelection.item(for: card) != nil,
              why: noID + " It cannot join an Operation preview."),
            a(.delete, "Delete", "trash", enabled: !isWorking && durable,
              why: isWorking ? busy : noID + " It cannot be deleted from here.", confirms: true),
        ]
        if let scope = projectScope {
            // The panel is the Mission here, so there is nothing to "open", and the
            // Operation preview footer is a fleet Plan surface; the per-row up/down
            // arrows move into the panel.
            secondary.removeAll { $0.kind == .open || $0.kind == .operation }
            let edge = "It is already at the "
            secondary.append(a(.moveEarlier, "Earlier", "chevron.up",
                               enabled: !isWorking && scope.position > 1,
                               why: isWorking ? busy : edge + "start of the roadmap."))
            secondary.append(a(.moveLater, "Later", "chevron.down",
                               enabled: !isWorking && scope.position < scope.count,
                               why: isWorking ? busy : edge + "end of the roadmap."))
        }
        return Offered(primary: primary, secondary: secondary)
    }

    /// Measured task completion only; nil (no bar) when no tasks are recorded.
    static func progress(_ card: CommandemRoadmapBoard.Mission) -> Double? {
        guard let total = card.tasksTotal, total > 0 else { return nil }
        return min(1, max(0, Double(card.tasksDone ?? 0) / Double(total)))
    }
}

/// NSTextView that behaves as a selectable LIST: click selects (no text
/// selection), arrows move, double-click or Return opens, right-click offers the
/// per-Mission menu. Owns no business logic; every action is a closure.
@MainActor final class PlanMissionsTextView: NSTextView {
    var onSelect: (String) -> Void = { _ in }
    var onOpen: (String) -> Void = { _ in }
    var onMove: (Int) -> Void = { _ in }
    var menuItems: (String) -> [(title: String, action: () -> Void)] = { _ in [] }
    /// Space on the selected line (the Table's Operation tick). nil = Space does nothing.
    var onToggle: ((String) -> Void)?
    var selectedID: String?
    var labels: [String: String] = [:]
    private var handlers: [DeferredMenu.MenuHandler] = []

    override var acceptsFirstResponder: Bool { true }

    /// VoiceOver: one row element per Mission line, labelled with the title and
    /// state words, carrying the same actions as the right-click menu.
    override func accessibilityChildren() -> [Any]? {
        guard let storage = textStorage, let lm = layoutManager, let tc = textContainer,
              storage.length > 0 else { return [] }
        var rows: [(String, NSRange)] = []
        storage.enumerateAttribute(PlanMissionsDoc.missionIDAttr,
                                   in: NSRange(location: 0, length: storage.length)) { v, range, _ in
            if let id = v as? String { rows.append((id, range)) }
        }
        return rows.map { id, range in
            let text = (storage.string as NSString).substring(with: range)
            let fallback = text.split(separator: "\t").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                .filter { !$0.isEmpty }.joined(separator: ", ")
            let rect = lm.boundingRect(forGlyphRange: lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil),
                                       in: tc).offsetBy(dx: textContainerOrigin.x, dy: textContainerOrigin.y)
            var screen = convert(rect, to: nil)
            if let window { screen = window.convertToScreen(screen) }
            let el = NSAccessibilityElement.element(withRole: .row, frame: screen,
                                                    label: labels[id] ?? fallback, parent: self)
            if let el = el as? NSAccessibilityElement {
                el.setAccessibilitySelected(id == selectedID)
                el.setAccessibilityCustomActions(menuItems(id).map { entry in
                    NSAccessibilityCustomAction(name: entry.title) { entry.action(); return true }
                })
            }
            return el
        }
    }

    private func missionID(at event: NSEvent) -> String? {
        let p = convert(event.locationInWindow, from: nil)
        guard let lm = layoutManager, let tc = textContainer, let storage = textStorage,
              storage.length > 0 else { return nil }
        let inset = textContainerOrigin
        let point = NSPoint(x: p.x - inset.x, y: p.y - inset.y)
        let rect = lm.usedRect(for: tc)
        guard point.y >= 0, point.y <= rect.maxY else { return nil }
        let glyph = lm.glyphIndex(for: point, in: tc, fractionOfDistanceThroughGlyph: nil)
        let char = lm.characterIndexForGlyph(at: glyph)
        guard char < storage.length else { return nil }
        return storage.attribute(PlanMissionsDoc.missionIDAttr, at: char, effectiveRange: nil) as? String
    }

    override func mouseDown(with event: NSEvent) {
        window?.makeFirstResponder(self)
        guard let id = missionID(at: event) else { return }
        onSelect(id)
        if event.clickCount == 2 { onOpen(id) }
    }

    override func keyDown(with event: NSEvent) {
        switch event.keyCode {
        case 49:                  // space: the Table's Operation tick
            if let onToggle, let id = selectedID { onToggle(id) } else { super.keyDown(with: event) }
        case 125: onMove(1)       // down
        case 126: onMove(-1)      // up
        case 116: onMove(-10)     // page up
        case 121: onMove(10)      // page down
        case 115: onMove(Int.min / 2) // home
        case 119: onMove(Int.max / 2) // end
        default: super.keyDown(with: event)
        }
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        guard let id = missionID(at: event) else { return nil }
        onSelect(id)
        let entries = menuItems(id)
        guard !entries.isEmpty else { return nil }
        let menu = NSMenu()
        handlers.removeAll()
        for entry in entries {
            let h = DeferredMenu.MenuHandler { entry.action() }
            handlers.append(h)
            let item = NSMenuItem(title: entry.title, action: #selector(DeferredMenu.MenuHandler.fire),
                                  keyEquivalent: "")
            item.target = h; item.representedObject = h
            menu.addItem(item)
        }
        return menu
    }
}

struct PlanMissionsDocView: NSViewRepresentable {
    let built: PlanMissionsDoc.Built
    let selectedID: String?
    var onSelect: (String) -> Void
    var onOpen: (String) -> Void
    var onMove: (Int) -> Void
    var menuItems: (String) -> [(title: String, action: () -> Void)]
    var onToggle: ((String) -> Void)? = nil

    final class Coordinator {
        var key = 0
        /// Set by a keyboard move: only then does the list scroll to the
        /// selection (a click is already on screen, and a load must not scroll).
        var reveal = false
        var focused = false
    }
    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeNSView(context: Context) -> NSScrollView {
        HarnessPhase.time("PlanMissionsDocView.makeNSView") { makeNSViewUntimed() }
    }
    private func makeNSViewUntimed() -> NSScrollView {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = PlanMissionsTextView(frame: .zero, textContainer: container)
        tv.isEditable = false
        tv.isSelectable = false
        tv.drawsBackground = false
        tv.textContainerInset = NSSize(width: 0, height: 6)
        tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        tv.minSize = .zero
        tv.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        tv.autoresizingMask = .width
        tv.setAccessibilityLabel("Missions")
        tv.setAccessibilityRole(.list)
        let scroll = NSScrollView()
        scroll.documentView = tv
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = false
        scroll.autohidesScrollers = true
        // No inherited safe-area inset: the list's first line sits flush under the strip.
        scroll.automaticallyAdjustsContentInsets = false
        scroll.contentInsets = NSEdgeInsetsZero
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let tv = scroll.documentView as? PlanMissionsTextView else { return }
        HarnessPhase.count("PlanMissionsDocView.updateNSView")
        let coordinator = context.coordinator
        tv.onSelect = onSelect; tv.onOpen = onOpen; tv.menuItems = menuItems
        tv.onToggle = onToggle; tv.selectedID = selectedID; tv.labels = built.labels
        tv.onMove = { [weak coordinator] delta in coordinator?.reveal = true; onMove(delta) }
        // Identity, not a content hash (DecoratedDocView's own rule): the caller
        // memoizes `built`, so the same instance means the same pixels.
        let key = ObjectIdentifier(built.text).hashValue ^ built.text.length
        if context.coordinator.key != key {
            context.coordinator.key = key
            HarnessPhase.time("PlanMissionsDocView.setAttributedString") { tv.textStorage?.setAttributedString(built.text) }
            // A caret at the END (where setAttributedString leaves it) makes
            // becoming first responder scroll the list to its last line.
            tv.setSelectedRange(NSRange(location: 0, length: 0))
        }
        // Arrow keys work without a first click: take focus once on mount, unless
        // the owner is already typing somewhere (the search field).
        if !coordinator.focused {
            coordinator.focused = true
            // A fresh list starts at its first line.
            scroll.contentView.scroll(to: .zero)
            scroll.reflectScrolledClipView(scroll.contentView)
            DispatchQueue.main.async { [weak tv, weak coordinator] in
                guard let tv, let window = tv.window, !(window.firstResponder is NSText) else { return }
                window.makeFirstResponder(tv)
                if let scroll = tv.enclosingScrollView, coordinator?.reveal == false {
                    scroll.contentView.scroll(to: .zero)
                    scroll.reflectScrolledClipView(scroll.contentView)
                }
            }
        }
        if context.coordinator.reveal, let id = selectedID, let r = built.ranges[id] {
            context.coordinator.reveal = false
            tv.scrollRangeToVisible(r)
        }
    }
}
