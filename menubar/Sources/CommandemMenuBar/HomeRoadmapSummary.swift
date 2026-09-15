import SwiftUI

// HomeRoadmapSummary is the command center's roadmap: a LIGHTWEIGHT kanban of
// the full cross-project roadmap. Now / Next / Later render as columns; Done is
// a condensed one-line strip (count + the most recent finishes) because a
// finished phase earns a glance, not a card. Read-only and loaded ONCE (no
// poll, no drag, no per-project task fan-out) -- the perf lesson from the full
// RoadmapBoardView embed that used to live here; the live drag surface is one
// tap away via onBoard.
struct HomeRoadmapSummary: View {
    let model: CommandemModel
    let onBoard: () -> Void

    @State private var cards: [CommandemRoadmapBoard.Card] = []
    @State private var loaded = false

    private func lane(_ status: String) -> [CommandemRoadmapBoard.Card] {
        cards.filter { $0.status == status }.sorted { $0.project < $1.project }
    }
    private let laneCap = 5

    var body: some View {
        if loaded && cards.isEmpty {
            EmptyView()
        } else {
            VStack(alignment: .leading, spacing: Space.sm) {
                HStack {
                    SectionHeader("Roadmap")
                    Spacer()
                    Button("Open board") { onBoard() }.font(.caption)
                }
                // The active lanes as kanban columns, reflowing with width.
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 240), spacing: 10)],
                          alignment: .leading, spacing: 10) {
                    laneColumn("now", "Now", StatusPalette.warn)
                    laneColumn("next", "Next", StatusPalette.info)
                    laneColumn("later", "Later", Color.secondary)
                }
                recentNotes
                doneStrip
            }
            .task {
                // Refresh on every home visit (each .task fire = a view
                // appearance), but never poll -- the board super-pane is the
                // live surface. Change-detected assign so an unchanged roadmap
                // doesn't re-render home. (Load-ONCE was too stale: a phase
                // added mid-session never showed until the view tore down.)
                let fresh = await CommandemRoadmapBoard.load(commandemPath: model.commandemPath)
                if fresh != cards { cards = fresh }
                if !loaded { loaded = true }
            }
        }
    }

    @ViewBuilder private func laneColumn(_ status: String, _ label: String, _ color: Color) -> some View {
        let cs = lane(status)
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: 6) {
                Circle().fill(color).frame(width: 7, height: 7).accessibilityHidden(true)
                Text(label).font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                Text("\(cs.count)").font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            if cs.isEmpty {
                Text("—").font(.caption2).foregroundStyle(.tertiary)
            } else {
                ForEach(cs.prefix(laneCap), id: \.id) { card in
                    HomeRoadmapSummaryRow(title: card.title, project: card.project,
                                          index: card.index, issue: card.issue ?? 0,
                                          workingDir: card.workingDir,
                                          accent: color, onBoard: onBoard)
                        .equatable()
                }
                if cs.count > laneCap {
                    Button("+\(cs.count - laneCap) more…") { onBoard() }
                        .font(.caption2).buttonStyle(.plain).foregroundStyle(.secondary)
                }
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }

    /// Recent phase comments across the fleet (phase 289: they lived only in
    /// the roadmap detail). Five flat rows, newest first -- the short-shallow
    /// list the scrolled-region doctrine explicitly exempts. Tapping a row
    /// opens the board, where the full thread lives.
    @ViewBuilder private var recentNotes: some View {
        let noted = cards.filter { !($0.lastComment ?? "").isEmpty }
            .sorted { ($0.lastCommentAt ?? "") > ($1.lastCommentAt ?? "") }
            .prefix(5)
        if !noted.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                Text("Recent notes").font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                ForEach(Array(noted), id: \.id) { c in
                    Button { onBoard() } label: {
                        HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
                            Text("\(c.project) #\(c.index)")
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(.secondary)
                                .layoutPriority(1)
                            Text(String((c.lastComment ?? "").prefix(160)))
                                .font(.caption2).foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    .buttonStyle(.plain)
                    .help(String((c.lastComment ?? "").prefix(600)))
                }
            }
        }
    }

    // doneStrip condenses the Done lane to one line: the count plus the most
    // recent finishes as inline chips -- momentum at a glance, no column of
    // dead cards eating the dashboard.
    @ViewBuilder private var doneStrip: some View {
        let done = lane("done")
        if !done.isEmpty {
            HStack(spacing: Space.xs) {
                Circle().fill(StatusPalette.good).frame(width: 7, height: 7)
                    .accessibilityHidden(true)
                Text("Done \(done.count)").font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary)
                // suffix(3): the board JSON is manifest order, so the LAST done
                // phases are the newest finishes.
                ForEach(done.suffix(3), id: \.id) { card in
                    Text(card.title)
                        .font(.caption2).lineLimit(1).truncationMode(.tail)
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(StatusPalette.good.opacity(0.10), in: Capsule())
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: 220, alignment: .leading)
                }
                if done.count > 3 {
                    Button("+\(done.count - 3)") { onBoard() }
                        .font(.caption2).buttonStyle(.plain).foregroundStyle(.tertiary)
                }
                Spacer()
            }
            .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.04),
                           in: RoundedRectangle(cornerRadius: Radius.sm))
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(done.count) phases done")
        }
    }
}

// Equatable leaf row so a home re-eval never re-renders unchanged roadmap rows.
struct HomeRoadmapSummaryRow: View, Equatable {
    let title: String
    let project: String
    // The phase's STORED 1-based index -- the stable address `roadmap --set N`
    // edits and conversation references ("phase 38") use. Shown as a subtle
    // #N so the app views correlate with the CLI; it reads out-of-sequence in
    // workflow-sorted lanes by design (an address, not a rank).
    let index: Int
    /// Linked GitHub issue number (0 = not promoted) -- powers the
    /// right-click "Open issue on GitHub" (272's secondary-action leg).
    var issue: Int = 0
    var workingDir: String = ""
    let accent: Color
    let onBoard: () -> Void

    static func == (a: HomeRoadmapSummaryRow, b: HomeRoadmapSummaryRow) -> Bool {
        a.title == b.title && a.project == b.project
            && a.index == b.index && a.accent == b.accent && a.issue == b.issue
    }

    var body: some View {
        // A card tap navigates PRECISELY (272 leg 3): the commandem://roadmap
        // deep link lands on THIS phase (project -> Roadmap tab -> phase),
        // not the generic board.
        Button {
            if let url = URL(string: "commandem://roadmap/\(project)/\(index)") {
                NSWorkspace.shared.open(url)
            } else {
                onBoard()
            }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
                RoundedRectangle(cornerRadius: 1).fill(accent).frame(width: 2.5, height: 11)
                VStack(alignment: .leading, spacing: 0) {
                    Text(title).font(.caption).lineLimit(1)
                    HStack(spacing: 4) {
                        Text(project).font(.caption2).foregroundStyle(.secondary)
                        Text("#\(index)").font(.caption2.monospacedDigit())
                            .foregroundStyle(.tertiary)
                    }
                }
                Spacer(minLength: 2)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button("Open on the board") { onBoard() }
            if issue > 0 {
                // A promoted phase's canonical shared copy (gh-backed; the
                // browser is the confirm surface, nothing mutates).
                Button("Open issue #\(issue) on GitHub") {
                    let p = Process()
                    p.executableURL = URL(fileURLWithPath: "/bin/zsh")
                    p.arguments = ["-lc", "gh issue view \(issue) --web"]
                    if !workingDir.isEmpty {
                        p.currentDirectoryURL = URL(fileURLWithPath: workingDir)
                    }
                    try? p.run()
                }
            }
        }
        .accessibilityLabel("\(title), \(project), phase \(index)")
    }
}
