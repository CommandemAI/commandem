import SwiftUI

// HomeRoadmapSummary is the command center's roadmap: a LIGHTWEIGHT kanban of
// the full cross-project roadmap. Now / Next / Later render as columns; Done is
// a condensed one-line strip (count + the most recent finishes) because a
// finished mission earns a glance, not a card. Read-only and loaded once per
// appearance (no poll, no drag, no per-project task fan-out), preserving the
// performance lesson from the full board. Plan is one tap away via onBoard.
struct HomeRoadmapSummary: View {
    let model: CommandemModel
    let onBoard: () -> Void
    var previewCards: [CommandemRoadmapBoard.Mission]? = nil
    // False when a collapsible card already supplies the "Roadmap" title.
    var showsHeader = true

    @State private var cards: [CommandemRoadmapBoard.Mission] = []
    @State private var sourceErrors: [String: String] = [:]
    @State private var loaded = false
    @State private var localCommentTarget: LocalCommentTarget?
    @State private var localCommentCounts: [String: Int] = [:]

    private var visibleCards: [CommandemRoadmapBoard.Mission] { previewCards ?? cards }

    private func lane(_ status: String) -> [CommandemRoadmapBoard.Mission] {
        visibleCards.filter { $0.status == status }.sorted { $0.project < $1.project }
    }
    private let laneCap = 5

    private func commentCount(_ card: CommandemRoadmapBoard.Mission) -> Int {
        localCommentCounts[card.id] ?? card.localCommentCount ?? 0
    }

    private func openComments(_ card: CommandemRoadmapBoard.Mission) {
        localCommentTarget = .mission(card)
    }

    var body: some View {
        Group {
            if previewCards == nil && loaded && cards.isEmpty && sourceErrors.isEmpty {
                EmptyView()
            } else {
                VStack(alignment: .leading, spacing: Space.sm) {
                    HStack {
                        if showsHeader { SectionHeader("Roadmap") }
                        Spacer()
                        Button("Open Plan") { onBoard() }.font(.caption)
                    }
                    if let note = FleetRoadmapRead.partialMessage(sourceErrors) {
                        Text(note).font(.caption).foregroundStyle(StatusPalette.warn)
                            .textSelection(.enabled)
                    }
                    // The active lanes as kanban columns, reflowing with width.
                    // Routes through the ONE shared MissionStatusPalette
                    // (AppTheme.swift, Mission m-fed79cd3) -- this view used
                    // to pair now=warn/next=info, one of five mutually
                    // inconsistent per-view mappings the design doc's audit
                    // found (RoadmapLanes used the opposite pairing, which
                    // this now converges onto).
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 240), spacing: 10)],
                              alignment: .leading, spacing: 10) {
                        laneColumn("now", "Now", MissionStatusPalette.color("now"))
                        laneColumn("next", "Next", MissionStatusPalette.color("next"))
                        laneColumn("later", "Later", MissionStatusPalette.color("later"))
                    }
                    recentHistory
                    doneStrip
                }
                .task {
                    guard previewCards == nil else { return }
                    // Refresh on every home visit (each .task fire = a view
                    // appearance), but never poll -- the board super-pane is the
                    // live surface. The board payload already carries content-free
                    // native counts, so this remains one subprocess with no
                    // per-project fan-out.
                    let snapshot = await CommandemRoadmapBoard.loadSnapshot(commandemPath: model.commandemPath)
                    let fresh = snapshot.missions
                    if fresh != cards { cards = fresh }
                    if sourceErrors != snapshot.sourceErrors { sourceErrors = snapshot.sourceErrors }
                    let freshCounts = Dictionary(uniqueKeysWithValues:
                        fresh.map { ($0.id, $0.localCommentCount ?? 0) })
                    if freshCounts != localCommentCounts { localCommentCounts = freshCounts }
                    if !loaded { loaded = true }
                }
            }
        }
        .sheet(item: $localCommentTarget) { target in
            LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath) { count in
                guard let card = visibleCards.first(where: {
                    $0.project == target.project && $0.missionID == target.objectID
                }) else { return }
                localCommentCounts[card.id] = count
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
                Text("-").font(.caption2).foregroundStyle(.tertiary)
            } else {
                ForEach(cs.prefix(laneCap), id: \.id) { card in
                    HomeRoadmapSummaryRow(title: card.title, project: card.project,
                                          missionID: card.missionID,
                                          index: card.index, issue: card.issue ?? 0,
                                          workingDir: card.workingDir,
                                          accent: color,
                                          commentCount: commentCount(card),
                                          onBoard: onBoard,
                                          onComment: { openComments(card) })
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

    /// Recent embedded roadmap history across the fleet (mission 289: it lived
    /// only in roadmap detail). Five flat rows, newest first -- the short-shallow
    /// list the scrolled-region doctrine explicitly exempts. Native comments
    /// remain a distinct button beside each stable Mission target.
    @ViewBuilder private var recentHistory: some View {
        let noted = visibleCards.filter { !($0.lastComment ?? "").isEmpty }
            .sorted { ($0.lastCommentAt ?? "") > ($1.lastCommentAt ?? "") }
            .prefix(5)
        if !noted.isEmpty {
            VStack(alignment: .leading, spacing: 3) {
                Text("Recent roadmap history").font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                ForEach(Array(noted), id: \.id) { c in
                    HStack(spacing: Space.xs) {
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
                        if c.missionID != nil {
                            LocalCommentButton(count: commentCount(c), targetLabel: c.title) {
                                openComments(c)
                            }
                        }
                    }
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
                Circle().fill(MissionStatusPalette.color("done")).frame(width: 7, height: 7)
                    .accessibilityHidden(true)
                Text("Done \(done.count)").font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary)
                // suffix(3): the board JSON is manifest order, so the LAST done
                // missions are the newest finishes.
                ForEach(done.suffix(3), id: \.id) { card in
                    HStack(spacing: 2) {
                        Text(card.title)
                            .font(.caption2).lineLimit(1).truncationMode(.tail)
                            .foregroundStyle(.secondary)
                        if card.missionID != nil {
                            LocalCommentButton(count: commentCount(card), targetLabel: card.title) {
                                openComments(card)
                            }
                        }
                    }
                    .padding(.leading, 6).padding(.trailing, 2).padding(.vertical, 2)
                    .background(MissionStatusPalette.color("done").opacity(0.10), in: Capsule())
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
        }
    }
}

// Equatable leaf row so a home re-eval never re-renders unchanged roadmap rows.
struct HomeRoadmapSummaryRow: View, Equatable {
    let title: String
    let project: String
    let missionID: String?
    // The mission's STORED 1-based index -- the stable address `roadmap --set N`
    // edits and conversation references ("mission 38") use. Shown as a subtle
    // #N so the app views correlate with the CLI; it reads out-of-sequence in
    // workflow-sorted lanes by design (an address, not a rank).
    let index: Int
    /// Linked GitHub issue number (0 = not promoted) -- powers the
    /// right-click "Open issue on GitHub" (272's secondary-action leg).
    var issue: Int = 0
    var workingDir: String = ""
    let accent: Color
    let commentCount: Int
    let onBoard: () -> Void
    let onComment: () -> Void

    static func == (a: HomeRoadmapSummaryRow, b: HomeRoadmapSummaryRow) -> Bool {
        a.title == b.title && a.project == b.project
            && a.missionID == b.missionID && a.index == b.index
            && a.accent == b.accent && a.issue == b.issue
            && a.commentCount == b.commentCount
    }

    var body: some View {
        // A card tap navigates PRECISELY (272 leg 3): the commandem://roadmap
        // deep link lands on THIS mission (project -> Roadmap tab -> mission),
        // not the generic board.
        HStack(spacing: Space.xs) {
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
                Button("Open in Plan") { onBoard() }
                if issue > 0 {
                    // A promoted mission's canonical shared copy (gh-backed; the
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
            .accessibilityLabel("\(title), \(project), mission \(index)")
            if missionID != nil {
                LocalCommentButton(count: commentCount, targetLabel: title, action: onComment)
            }
        }
    }
}
