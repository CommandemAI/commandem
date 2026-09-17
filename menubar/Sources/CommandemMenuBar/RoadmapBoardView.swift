import AppKit
import SwiftUI

// RoadmapBoardView is the cross-project roadmap board: a kanban of every
// project's phases with drag-to-restatus, plus a List view of the same data
// (the Board | List toggle). Both are live views of the roadmap phases in each
// project's polaris.toml; a drag writes the new status back through the
// comment-preserving `roadmap --set` writer. Single-user PM authoring over the
// roadmap -- see the scope-evolution note in CLAUDE.md.
struct RoadmapBoardView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss
    // embedded = rendered inside the command center (no Done/dismiss, no fixed
    // min-width, bounded height so it lives in the home scroll). Standalone (the
    // super-pane) keeps the full-window frame + Done button.
    var embedded = false
    // In embedded mode, "Expand" pops the full-window super-pane.
    var onExpand: (() -> Void)? = nil
    // Injected fixture cards for the snapshot harness (skips the async load).
    var previewCards: [CommandemRoadmapBoard.Card]? = nil
    var previewMilestones: [CommandemRoadmapBoard.Milestone]? = nil
    var previewSearchText: String? = nil
    // Fixture checklists keyed by Card.id, for the same harness.
    var previewTasks: [String: [RoadmapTask]]? = nil

    @State private var cards: [CommandemRoadmapBoard.Card] = []
    @State private var milestones: [CommandemRoadmapBoard.Milestone] = []
    // Per-card checklists keyed by Card.id. The board JSON carries only
    // done/total counts, so refresh() enriches from the single-project JSON.
    @State private var tasks: [String: [RoadmapTask]] = [:]
    @State private var loading = true
    @State private var working = false
    @State private var mode: Mode = .board
    @State private var searchText = ""
    @State private var searchSelection = 0
    private enum Mode: String, CaseIterable { case board = "Board", list = "List" }
    // Pending bulk-queue selection: non-nil drives the confirm dialog. Each card
    // becomes a plan-only `commandem enqueue <project> "<phase title>"`.
    @State private var pendingQueue: QueueScope?
    private struct QueueScope: Identifiable {
        let id = UUID(); let label: String; let cards: [CommandemRoadmapBoard.Card]
    }

    // Columns are CACHED, recomputed only when cards change (refresh already
    // change-detects the cards assign): as a per-call function this ran a
    // filter + sort once per column per body eval (perf-audit finding).
    @State private var columnCache: [String: [CommandemRoadmapBoard.Card]] = [:]
    private func column(_ status: String) -> [CommandemRoadmapBoard.Card] {
        columnCache[status] ?? []
    }
    private func recomputeColumns() {
        var next: [String: [CommandemRoadmapBoard.Card]] = [:]
        for status in CommandemRoadmapBoard.columns {
            next[status] = CommandemRoadmapBoard.cards(cards, in: status, matching: searchText)
        }
        columnCache = next
    }
    private var searchHits: [CommandemRoadmapBoard.SearchHit] {
        CommandemRoadmapBoard.search(cards: cards, milestones: milestones, query: searchText)
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapBoardView")
        let _ = RenderWatch.tick("RoadmapBoard")
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Image(systemName: "square.grid.3x1.below.line.grid.1x2")
                Text("Roadmap").font(embedded ? .headline : .title2).bold()
                if working { ProgressView().controlSize(.small) }
                Spacer()
                HStack(spacing: Space.xs) {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                    TextField("Find phase or milestone", text: $searchText)
                        .textFieldStyle(.plain)
                        .onSubmit {
                            let visible = Array(searchHits.prefix(8))
                            if visible.indices.contains(searchSelection) {
                                open(visible[searchSelection])
                            }
                        }
                    if !searchText.isEmpty {
                        Button { searchText = "" } label: {
                            Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                        }
                        .buttonStyle(.plain)
                        .help("Clear roadmap search")
                    }
                }
                .padding(.horizontal, Space.sm)
                .frame(width: embedded ? 180 : 220, height: 26)
                .background(RoundedRectangle(cornerRadius: Radius.sm)
                    .fill(Color.secondary.opacity(0.10)))
                queueMenu
                Picker("", selection: $mode) {
                    ForEach(Mode.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().fixedSize()
                Button { Task { await refresh() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                if embedded {
                    if let onExpand {
                        Button { onExpand() } label: { Image(systemName: "arrow.up.left.and.arrow.down.right") }
                            .help("Open the full roadmap board")
                    }
                } else {
                    Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
                }
            }

            if !searchText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                searchResults
            }

            if loading {
                Spacer(); ProgressView("Loading roadmap…").frame(maxWidth: .infinity); Spacer()
            } else if cards.isEmpty && milestones.isEmpty {
                ContentUnavailableCompat(
                    title: "No roadmap items yet",
                    systemImage: "map",
                    description: "Add phases or milestones from a project's Roadmap tab.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if mode == .board {
                boardView
            } else {
                listView
            }
        }
        .padding(embedded ? 0 : 18)
        .frame(minWidth: embedded ? nil : 900, idealWidth: embedded ? nil : 980,
               minHeight: embedded ? 340 : 560, idealHeight: embedded ? 440 : 620,
               maxHeight: embedded ? 520 : nil)
        .confirmationDialog(pendingQueue.map { "Queue \($0.cards.count) phase\($0.cards.count == 1 ? "" : "s") as agent tasks?" } ?? "",
                            isPresented: Binding(get: { pendingQueue != nil },
                                                 set: { if !$0 { pendingQueue = nil } }),
                            titleVisibility: .visible) {
            if let scope = pendingQueue {
                Button("Queue \(scope.label)") {
                    let cs = scope.cards
                    pendingQueue = nil
                    Task { await queue(cs) }
                }
                Button("Cancel", role: .cancel) { pendingQueue = nil }
            }
        } message: {
            Text("Each phase becomes a plan-only queued run (kind=enqueue, --mode plan). Nothing executes until you start the runner.")
        }
        .onChange(of: searchText) { _ in
            searchSelection = 0
            recomputeColumns()
        }
        .background(RoadmapSearchKeyHandler(
            onUp: {
                searchSelection = RoadmapSearchSelection.moving(
                    searchSelection, by: -1, count: min(8, searchHits.count))
            },
            onDown: {
                searchSelection = RoadmapSearchSelection.moving(
                    searchSelection, by: 1, count: min(8, searchHits.count))
            },
            onEscape: {
                if !searchText.isEmpty { searchText = "" }
            }))
        .task {
            if let previewCards {
                cards = previewCards
                milestones = previewMilestones ?? []
                searchText = previewSearchText ?? ""
                recomputeColumns()
                tasks = previewTasks ?? [:]
                loading = false
                return
            }
            await refresh()
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 15_000_000_000)
                if Task.isCancelled { break }
                if !working { await refresh() }
            }
        }
    }

    @ViewBuilder private var searchResults: some View {
        let visible = Array(searchHits.prefix(8))
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Text("Jump to").font(.caption).fontWeight(.semibold)
                Spacer()
                if !searchHits.isEmpty {
                    Text(searchHits.count > 8
                         ? "Showing 8 of \(searchHits.count)"
                         : "\(searchHits.count) result\(searchHits.count == 1 ? "" : "s")")
                        .font(.caption2).foregroundStyle(.secondary)
                    Text("↑↓ select · ↩ open · esc clear")
                        .font(.caption2).foregroundStyle(.tertiary)
                }
            }
            if visible.isEmpty {
                Text("No phase or milestone matches “\(searchText)”.")
                    .font(.caption).foregroundStyle(.secondary)
                    .padding(.vertical, Space.xs)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        // bounded-scroller: at most eight compact search results
                        VStack(alignment: .leading, spacing: 1) {
                            ForEach(Array(visible.enumerated()), id: \.element.id) { idx, hit in
                            Button { open(hit) } label: {
                                HStack(spacing: Space.sm) {
                                    Image(systemName: hit.kind == .phase ? "checklist" : "flag.checkered")
                                        .foregroundStyle(statusColor(hit.status))
                                        .frame(width: 15)
                                    Text(hit.project).font(.caption).foregroundStyle(.secondary)
                                        .frame(width: 130, alignment: .leading)
                                        .lineLimit(1)
                                    Text(hit.address).font(.caption.monospacedDigit())
                                        .foregroundStyle(.tertiary).frame(width: 36, alignment: .leading)
                                    Text(hit.title).font(.callout).lineLimit(1)
                                    Spacer()
                                    Image(systemName: "arrow.right").font(.caption2)
                                        .foregroundStyle(.tertiary)
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, Space.sm)
                                .padding(.vertical, 5)
                                .background(idx == searchSelection
                                    ? Color.accentColor.opacity(0.14) : Color.clear)
                                .cornerRadius(Radius.sm)
                            }
                            .buttonStyle(.plain)
                            .onHover { inside in if inside { searchSelection = idx } }
                            .accessibilityLabel("Open \(hit.project) \(hit.address), \(hit.title)")
                            .id(hit.id)
                            }
                        }
                    }
                    .onChange(of: searchSelection) { idx in
                        if visible.indices.contains(idx) {
                            withAnimation(Motion.animation(.default)) {
                                proxy.scrollTo(visible[idx].id)
                            }
                        }
                    }
                }
                .frame(maxHeight: 156)
            }
        }
        .padding(Space.sm)
        .background(RoundedRectangle(cornerRadius: Radius.md)
            .fill(Surface.elevated.color ?? Color.secondary.opacity(0.08)))
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(Color.secondary.opacity(0.16)))
    }

    private func open(_ hit: CommandemRoadmapBoard.SearchHit) {
        let state = ChatRegistry.shared.viewState(for: hit.project)
        state.tab = .roadmap
        state.roadmapFocus = hit.roadmapRef
        model.navigate(to: hit.project,
                       reason: "opened \(hit.kind.rawValue) \(hit.address) from roadmap search")
        searchText = ""
        if !embedded { dismiss() }
    }

    private var boardView: some View {
        HStack(alignment: .top, spacing: Space.md) {
            ForEach(CommandemRoadmapBoard.columns, id: \.self) { status in
                BoardColumn(status: status, cards: column(status), tasks: tasks, working: working,
                            onDrop: { id in Task { await move(id, to: status) } },
                            onPromote: { card in Task { await promote(card) } },
                            onToggleTask: { card, t in Task { await toggleTask(card, t) } })
            }
        }
    }

    private var listView: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.xs) {
                ForEach(CommandemRoadmapBoard.columns, id: \.self) { status in
                    let col = column(status)
                    if !col.isEmpty {
                        SectionHeader(boardLabel(status))
                        ForEach(col) { c in
                            HStack(spacing: Space.sm) {
                                Circle().fill(statusColor(status)).frame(width: 7, height: 7)
                                Text(c.project).font(.callout).foregroundStyle(.secondary)
                                    .frame(width: 150, alignment: .leading)
                                Text("#\(c.index)").font(.caption.monospacedDigit())
                                    .foregroundStyle(.tertiary)
                                Text(c.title).font(.callout)
                                Spacer()
                            }
                            .padding(.vertical, 2)
                        }
                    }
                }
            }
            .padding(.horizontal, Space.xs)
        }
    }

    private func refresh() async {
        let path = model.commandemPath
        let snapshot = await CommandemRoadmapBoard.loadSnapshot(commandemPath: path)
        let loaded = snapshot.cards
        // The board JSON carries only task counts; fetch the checklist detail
        // (title/done) per project -- in parallel, and only for the projects
        // whose cards actually have tasks.
        let projects = Set(loaded.filter { ($0.tasksTotal ?? 0) > 0 }.map(\.project))
        var byProject: [String: [Int: [RoadmapTask]]] = [:]
        await withTaskGroup(of: (String, [Int: [RoadmapTask]]).self) { group in
            for p in projects {
                group.addTask { (p, await CommandemRoadmapBoard.loadTasks(commandemPath: path, project: p)) }
            }
            for await (p, t) in group { byProject[p] = t }
        }
        var next: [String: [RoadmapTask]] = [:]
        for card in loaded {
            if let t = byProject[card.project]?[card.index] { next[card.id] = t }
        }
        // Change-detected assigns (the render-storm lesson): this runs on a
        // 15s poll, and an unconditional write re-rendered the whole board
        // (every column + card) even when nothing moved. @State writes do
        // not equality-short-circuit on their own.
        if loaded != cards { cards = loaded; recomputeColumns() }
        if snapshot.milestones != milestones { milestones = snapshot.milestones }
        if next != tasks { tasks = next }
        if loading { loading = false }
    }

    private func toggleTask(_ card: CommandemRoadmapBoard.Card, _ task: Int) async {
        working = true
        let ok = await CommandemRoadmapBoard.toggleTask(commandemPath: model.commandemPath, card: card, task: task)
        if ok { await refresh() }
        working = false
    }

    private func move(_ cardID: String, to status: String) async {
        guard let card = cards.first(where: { $0.id == cardID }), card.status != status else { return }
        working = true
        let ok = await CommandemRoadmapBoard.move(commandemPath: model.commandemPath, card: card, to: status)
        if ok { await refresh() }
        working = false
    }

    private func promote(_ card: CommandemRoadmapBoard.Card) async {
        working = true
        let ok = await CommandemRoadmapBoard.promote(commandemPath: model.commandemPath, card: card)
        model.flash(ok ? "Created a GitHub issue from \(card.title)" : "Couldn't create the issue (is gh authed?)")
        if ok { await refresh() }
        working = false
    }

    // MARK: bulk queue

    // Only incomplete phases are ever queued -- a "done" phase is not work.
    private var incomplete: [CommandemRoadmapBoard.Card] { cards.filter { $0.status != "done" } }
    private func scoped(_ statuses: Set<String>) -> [CommandemRoadmapBoard.Card] {
        cards.filter { statuses.contains($0.status) }
    }
    private var projectsWithWork: [String] {
        Array(Set(incomplete.map(\.project))).sorted()
    }

    // queueMenu is the "queue the whole roadmap" dispatch: enqueue a plan-only
    // agent task per phase, scoped by all-projects / focus / a single project.
    // Everything routes through the confirm dialog (pendingQueue) first.
    @ViewBuilder private var queueMenu: some View {
        Menu {
            Button("Now — today's focus (\(scoped(["now"]).count))") {
                pendingQueue = .init(label: "the Now lane", cards: scoped(["now"]))
            }
            Button("All active — now + next (\(scoped(["now", "next"]).count))") {
                pendingQueue = .init(label: "all active phases", cards: scoped(["now", "next"]))
            }
            Button("Everything incomplete (\(incomplete.count))") {
                pendingQueue = .init(label: "every incomplete phase", cards: incomplete)
            }
            if !projectsWithWork.isEmpty {
                Divider()
                Menu("By project") {
                    ForEach(projectsWithWork, id: \.self) { p in
                        let cs = incomplete.filter { $0.project == p }
                        Button("\(p) (\(cs.count))") {
                            pendingQueue = .init(label: p, cards: cs)
                        }
                    }
                }
            }
        } label: {
            Label("Queue", systemImage: "tray.and.arrow.down")
        }
        .menuStyle(.borderlessButton).fixedSize()
        .disabled(incomplete.isEmpty || working)
        .help("Queue roadmap phases as plan-only agent tasks")
    }

    private func queue(_ toQueue: [CommandemRoadmapBoard.Card]) async {
        guard !toQueue.isEmpty else { return }
        working = true
        var ok = 0
        // Bounded concurrency: enqueue is a quick state-only write, but a big
        // fleet's roadmap can be dozens of phases -- run them in parallel.
        await withTaskGroup(of: Bool.self) { group in
            for c in toQueue {
                group.addTask {
                    let r = await CommandemExec.capture(
                        commandemPath: model.commandemPath,
                        ["enqueue", c.project, c.title])
                    return r.ok
                }
            }
            for await done in group { if done { ok += 1 } }
        }
        working = false
        model.flash("Queued \(ok)/\(toQueue.count) roadmap phase\(toQueue.count == 1 ? "" : "s") (plan-only)")
    }
}

enum RoadmapSearchSelection {
    static func moving(_ current: Int, by delta: Int, count: Int) -> Int {
        guard count > 0 else { return 0 }
        return min(count - 1, max(0, current + delta))
    }
}

private struct RoadmapSearchKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void
    let onEscape: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let view = KeyView()
        view.wire(onUp, onDown, onEscape)
        return view
    }

    func updateNSView(_ view: KeyView, context: Context) {
        view.wire(onUp, onDown, onEscape)
    }

    final class KeyView: NSView {
        private var onUp: (() -> Void)?
        private var onDown: (() -> Void)?
        private var onEscape: (() -> Void)?

        func wire(_ up: @escaping () -> Void, _ down: @escaping () -> Void,
                  _ escape: @escaping () -> Void) {
            onUp = up
            onDown = down
            onEscape = escape
        }

        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            case 53: onEscape?()
            default: super.keyDown(with: event)
            }
        }
    }
}

// BoardColumn is one status lane: a header + its draggable cards + a drop zone.
private struct BoardColumn: View {
    let status: String
    let cards: [CommandemRoadmapBoard.Card]
    let tasks: [String: [RoadmapTask]]
    let working: Bool
    let onDrop: (String) -> Void
    let onPromote: (CommandemRoadmapBoard.Card) -> Void
    let onToggleTask: (CommandemRoadmapBoard.Card, Int) -> Void
    @State private var targeted = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Circle().fill(statusColor(status)).frame(width: 8, height: 8)
                Text(boardLabel(status)).font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                Text("\(cards.count)").font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            ScrollView {
                // LazyVStack: the "done" column accumulates every completed phase
                // across the whole fleet and grows without bound -- the same
                // unbounded-list-in-a-ScrollView shape that froze the RoadmapView
                // phase list (a plain VStack built + measured every card up front).
                // Materialize only the visible cards.
                LazyVStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(cards) { card in
                        BoardCard(card: card, tasks: tasks[card.id] ?? [],
                                  onToggleTask: { t in onToggleTask(card, t) })
                            .draggable(card.id)
                            .contextMenu {
                                if (card.issue ?? 0) == 0 {
                                    Button { onPromote(card) } label: {
                                        Label("Promote to GitHub issue", systemImage: "arrow.up.forward.app")
                                    }
                                } else {
                                    Label("Linked to issue #\(card.issue ?? 0)", systemImage: "link")
                                }
                            }
                    }
                    if cards.isEmpty {
                        Text("—").font(.caption2).foregroundStyle(.tertiary)
                            .frame(maxWidth: .infinity, minHeight: 40)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .background(
            RoundedRectangle(cornerRadius: Radius.md)
                .fill(targeted
                      ? Color.secondary.opacity(0.16)
                      : (Surface.elevated.color ?? Color.secondary.opacity(0.06)))
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(statusColor(status).opacity(targeted ? 0.6 : 0.0), lineWidth: 1.5)
        )
        .dropDestination(for: String.self) { items, _ in
            guard let id = items.first else { return false }
            onDrop(id)
            return true
        } isTargeted: { targeted = $0 }
        .disabled(working)
    }
}

private struct BoardCard: View {
    let card: CommandemRoadmapBoard.Card
    // The phase's checklist (empty when the phase has none) + the toggle
    // action, which shells `roadmap <p> --set N --toggle-task T` upstream.
    var tasks: [RoadmapTask] = []
    var onToggleTask: (Int) -> Void = { _ in }
    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(card.title).font(.callout).fontWeight(.medium)
                .fixedSize(horizontal: false, vertical: true)
            // A card is NARROW, so every chip declares lineLimit(1) + fixedSize
            // and the project name is the one element allowed to truncate. Left
            // to negotiate freely, SwiftUI wraps a name character-by-character
            // ("com-man-dem") and a date across three lines -- which is exactly
            // what shipped before this pass.
            HStack(spacing: 6) {
                Text(card.project).font(.caption2).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                // The stored phase index -- the address `roadmap --set N` (and
                // "phase N" in conversation) refers to. An address, not a rank.
                Text("#\(card.index)").font(.caption2.monospacedDigit())
                    .foregroundStyle(.tertiary)
                    .lineLimit(1).fixedSize()
                Spacer(minLength: 0)
            }
            // The chips ride their OWN row. Four of them plus a project name
            // exceed a ~200pt card, and one row means either a name truncated
            // to "c…" or a date wrapped across three lines -- both shipped
            // before this pass. A card has vertical room; it has no horizontal
            // room.
            HStack(spacing: 6) {
                if let total = card.tasksTotal, total > 0 {
                    Label("\(card.tasksDone ?? 0)/\(total)", systemImage: "checklist")
                        .font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(1).fixedSize()
                        .help("\(card.tasksDone ?? 0) of \(total) tasks done")
                }
                if let issue = card.issue, issue > 0 {
                    Label("#\(issue)", systemImage: "link")
                        .font(.caption2).foregroundStyle(StatusPalette.info)
                        .lineLimit(1).fixedSize()
                        .help("Linked to GitHub issue #\(issue)")
                }
                if let due = card.due, !due.isEmpty {
                    // Month-day only on the card; the tooltip carries the year,
                    // so nothing is lost by the compact form.
                    Label(shortDue(due), systemImage: "calendar")
                        .font(.caption2)
                        .foregroundStyle(dueIsOverdue(due) ? StatusPalette.bad : .secondary)
                        .lineLimit(1).fixedSize()
                        .help(dueIsOverdue(due) ? "Overdue (due \(due))" : "Due \(due)")
                }
                Spacer(minLength: 0)
            }
            if let note = card.note, !note.isEmpty {
                Text(note).font(.caption2).foregroundStyle(.tertiary).lineLimit(2)
            }
            // Task progress as a BAR, not just a fraction: a board is scanned,
            // and a bar is read at a glance where "3/7" has to be parsed.
            if let total = card.tasksTotal, total > 0 {
                let frac = Double(card.tasksDone ?? 0) / Double(total)
                // Geometry-free, same reasoning as the pulse strip's bar: a
                // GeometryReader per CARD would put N width-readers into one
                // board's layout chain. scaleEffect draws it without asking.
                ZStack(alignment: .leading) {
                    Capsule().fill(Color.secondary.opacity(0.22))
                    Capsule().fill(statusColor(card.status))
                        .scaleEffect(x: max(0.02, frac), y: 1, anchor: .leading)
                }
                .frame(height: 4)
                .padding(.top, 2)
            }
            if !tasks.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(tasks.indices, id: \.self) { t in
                        let done = tasks[t].done ?? false
                        Button { onToggleTask(t + 1) } label: {
                            HStack(spacing: Space.xs) {
                                Image(systemName: done ? "checkmark.square.fill" : "square")
                                    .font(.caption2)
                                    .foregroundStyle(done ? StatusPalette.good : .secondary)
                                Text(tasks[t].title).font(.caption2)
                                    .strikethrough(done)
                                    .foregroundStyle(done ? .secondary : .primary)
                                    .lineLimit(1)
                            }
                        }
                        .buttonStyle(.borderless)
                        .help(done ? "Mark not done" : "Mark done")
                    }
                }
                .padding(.top, 1)
            }
        }
        .padding(Space.sm)
        .padding(.leading, 4)   // clears the status stripe
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            ZStack(alignment: .leading) {
                RoundedRectangle(cornerRadius: Radius.sm)
                    .fill(Surface.elevated.color
                          ?? Color(nsColor: .textBackgroundColor).opacity(0.5))
                // A status stripe on the leading edge: the column already says
                // the status, but a board is read in diagonal sweeps and colour
                // survives that where a column header does not.
                RoundedRectangle(cornerRadius: 2)
                    .fill(statusColor(card.status))
                    .frame(width: 3)
                    .padding(.vertical, 4)
                RoundedRectangle(cornerRadius: Radius.sm)
                    .strokeBorder(Color.secondary.opacity(0.18), lineWidth: 1)
            }
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(.secondary.opacity(0.18))
        )
    }
}

// Shared column labeling + coloring (file-private helpers for the board).
private func boardLabel(_ status: String) -> String {
    switch status {
    case "now": return "Now"
    case "next": return "Next"
    case "later": return "Later"
    case "done": return "Done"
    default: return status.capitalized
    }
}

/// "2026-08-01" -> "Aug 1". A board card has ~200pt of width and the year is
/// almost always the current one; the full date stays in the tooltip.
func shortDue(_ due: String) -> String {
    let parts = due.split(separator: "-")
    guard parts.count == 3, let m = Int(parts[1]), let d = Int(parts[2]),
          (1...12).contains(m) else { return due }
    let names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun",
                 "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
    return "\(names[m - 1]) \(d)"
}

private func statusColor(_ status: String) -> Color {
    switch status {
    case "now": return StatusPalette.warn
    case "next": return StatusPalette.info
    case "done": return StatusPalette.good
    default: return .secondary
    }
}

// dueIsOverdue parses a YYYY-MM-DD phase date and reports whether it's before
// today (for the red-badge treatment).
private let dueDateFormatter: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "yyyy-MM-dd"
    f.locale = Locale(identifier: "en_US_POSIX")
    return f
}()
private func dueIsOverdue(_ due: String) -> Bool {
    guard let d = dueDateFormatter.date(from: due) else { return false }
    return d < Calendar.current.startOfDay(for: Date())
}
