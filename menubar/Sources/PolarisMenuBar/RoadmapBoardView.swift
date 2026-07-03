import SwiftUI

// RoadmapBoardView is the cross-project roadmap board: a kanban of every
// project's phases with drag-to-restatus, plus a List view of the same data
// (the Board | List toggle). Both are live views of the roadmap phases in each
// project's polaris.toml; a drag writes the new status back through the
// comment-preserving `roadmap --set` writer. Single-user PM authoring over the
// roadmap -- see the scope-evolution note in CLAUDE.md.
struct RoadmapBoardView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    // Injected fixture cards for the snapshot harness (skips the async load).
    var previewCards: [PolarisRoadmapBoard.Card]? = nil

    @State private var cards: [PolarisRoadmapBoard.Card] = []
    @State private var loading = true
    @State private var working = false
    @State private var mode: Mode = .board
    private enum Mode: String, CaseIterable { case board = "Board", list = "List" }

    private func column(_ status: String) -> [PolarisRoadmapBoard.Card] {
        cards.filter { $0.status == status }.sorted { $0.project < $1.project }
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapBoard")
        VStack(alignment: .leading, spacing: 12) {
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
                    description: "Add phases with `polaris roadmap <project> --add \"…\"`, or the per-project Roadmap tab.")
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
            if let previewCards { cards = previewCards; loading = false; return }
            await refresh()
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 15_000_000_000)
                if Task.isCancelled { break }
                if !working { await refresh() }
            }
        }
    }

    private var boardView: some View {
        HStack(alignment: .top, spacing: 12) {
            ForEach(PolarisRoadmapBoard.columns, id: \.self) { status in
                BoardColumn(status: status, cards: column(status), working: working,
                            onDrop: { id in Task { await move(id, to: status) } },
                            onPromote: { card in Task { await promote(card) } })
            }
        }
    }

    private var listView: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(PolarisRoadmapBoard.columns, id: \.self) { status in
                    let col = column(status)
                    if !col.isEmpty {
                        SectionHeader(boardLabel(status))
                        ForEach(col) { c in
                            HStack(spacing: 8) {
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
            .padding(.horizontal, 4)
        }
    }

    private func refresh() async {
        cards = await PolarisRoadmapBoard.load(polarisPath: model.polarisPath)
        loading = false
    }

    private func move(_ cardID: String, to status: String) async {
        guard let card = cards.first(where: { $0.id == cardID }), card.status != status else { return }
        working = true
        let ok = await PolarisRoadmapBoard.move(polarisPath: model.polarisPath, card: card, to: status)
        if ok { await refresh() }
        working = false
    }

    private func promote(_ card: PolarisRoadmapBoard.Card) async {
        working = true
        let ok = await PolarisRoadmapBoard.promote(polarisPath: model.polarisPath, card: card)
        model.flash(ok ? "Created a GitHub issue from \(card.title)" : "Couldn't create the issue (is gh authed?)")
        if ok { await refresh() }
        working = false
    }
}

// BoardColumn is one status lane: a header + its draggable cards + a drop zone.
private struct BoardColumn: View {
    let status: String
    let cards: [PolarisRoadmapBoard.Card]
    let working: Bool
    let onDrop: (String) -> Void
    let onPromote: (PolarisRoadmapBoard.Card) -> Void
    @State private var targeted = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Circle().fill(statusColor(status)).frame(width: 8, height: 8)
                Text(boardLabel(status)).font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                Text("\(cards.count)").font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(cards) { card in
                        BoardCard(card: card)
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
        .padding(8)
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
    let card: PolarisRoadmapBoard.Card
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
        }
        .padding(8)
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
