import SwiftUI

// RoadmapBoardView is the cross-project roadmap board: a kanban of every
// project's phases with drag-to-restatus, plus a List view of the same data
// (the Board | List toggle). Both are live views of the roadmap phases in each
// project's polaris.toml; a drag writes the new status back through the
// comment-preserving `roadmap --set` writer. Single-user PM authoring over the
// roadmap -- see the scope-evolution note in CLAUDE.md.
struct RoadmapBoardView: View {
    @ObservedObject var model: CommandemModel
    @Environment(\.dismiss) private var dismiss
    // Injected fixture cards for the snapshot harness (skips the async load).
    var previewCards: [CommandemRoadmapBoard.Card]? = nil
    // Fixture checklists keyed by Card.id, for the same harness.
    var previewTasks: [String: [RoadmapTask]]? = nil

    @State private var cards: [CommandemRoadmapBoard.Card] = []
    // Per-card checklists keyed by Card.id. The board JSON carries only
    // done/total counts, so refresh() enriches from the single-project JSON.
    @State private var tasks: [String: [RoadmapTask]] = [:]
    @State private var loading = true
    @State private var working = false
    @State private var mode: Mode = .board
    private enum Mode: String, CaseIterable { case board = "Board", list = "List" }

    private func column(_ status: String) -> [CommandemRoadmapBoard.Card] {
        cards.filter { $0.status == status }.sorted { $0.project < $1.project }
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapBoardView")
        let _ = RenderWatch.tick("RoadmapBoard")
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Image(systemName: "square.grid.3x1.below.line.grid.1x2")
                Text("Roadmap").font(.title2).bold()
                if working { ProgressView().controlSize(.small) }
                Spacer()
                Picker("", selection: $mode) {
                    ForEach(Mode.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().fixedSize()
                Button { Task { await refresh() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }

            if loading {
                Spacer(); ProgressView("Loading roadmap…").frame(maxWidth: .infinity); Spacer()
            } else if cards.isEmpty {
                ContentUnavailableCompat(
                    title: "No roadmap phases yet",
                    systemImage: "map",
                    description: "Add phases with `commandem roadmap <project> --add \"…\"`, or the per-project Roadmap tab.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if mode == .board {
                boardView
            } else {
                listView
            }
        }
        .padding(18)
        .frame(minWidth: 900, idealWidth: 980, minHeight: 560, idealHeight: 620)
        .task {
            if let previewCards {
                cards = previewCards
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
        let loaded = await CommandemRoadmapBoard.load(commandemPath: path)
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
        if loaded != cards { cards = loaded }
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
                VStack(alignment: .leading, spacing: Space.sm) {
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
                .fill(Color.secondary.opacity(targeted ? 0.16 : 0.06))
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
            HStack(spacing: 6) {
                Text(card.project).font(.caption2).foregroundStyle(.secondary)
                if let total = card.tasksTotal, total > 0 {
                    Label("\(card.tasksDone ?? 0)/\(total)", systemImage: "checklist")
                        .font(.caption2).foregroundStyle(.secondary)
                        .help("\(card.tasksDone ?? 0) of \(total) tasks done")
                }
                if let issue = card.issue, issue > 0 {
                    Label("#\(issue)", systemImage: "link")
                        .font(.caption2).foregroundStyle(StatusPalette.info)
                        .help("Linked to GitHub issue #\(issue)")
                }
                if let due = card.due, !due.isEmpty {
                    Label(due, systemImage: "calendar")
                        .font(.caption2)
                        .foregroundStyle(dueIsOverdue(due) ? StatusPalette.bad : .secondary)
                        .help(dueIsOverdue(due) ? "Overdue" : "Due \(due)")
                }
            }
            if let note = card.note, !note.isEmpty {
                Text(note).font(.caption2).foregroundStyle(.tertiary).lineLimit(2)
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
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: Radius.sm)
                .fill(Color(nsColor: .textBackgroundColor).opacity(0.5))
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
