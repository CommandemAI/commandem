import Charts
import SwiftUI

// Live per-project Overview, also used by the fixture renderer. Trigger: the
// owner called the current Overview "nearly all white text with barely any
// useful info" with "no widgets or graphics or visualizations". Mechanism: the
// page was one NSTextView document of paragraphs. Change: cards in Home's
// surface language (HomeCard/HomeRow/HomeMeter), a vitals row, real meters and
// two Swift Charts. Truth: every element reads `ProjectOverviewModel`, which
// keeps unknown separate from zero.

struct ProjectOverviewContent: View, Equatable {
    static func == (a: Self, b: Self) -> Bool {
        a.model == b.model && a.width == b.width && a.previewHoverDay == b.previewHoverDay && a.appearanceOverride?.key == b.appearanceOverride?.key
    }

    let model: ProjectOverviewModel
    /// Width of the page including its own padding; the page chooses one or two
    /// columns from it.
    let width: CGFloat
    /// Snapshot hook: pretend the pointer is over this day in both charts.
    var previewHoverDay: Date? = nil
    /// Synthetic/legacy typed renderer input; nil follows the selected app level.
    var appearanceOverride: OverviewAppearance? = nil
    /// Every click goes through here, to a route that already exists.
    var open: (OverviewDestination) -> Void = { _ in }

    private var wide: Bool { width >= 900 }
    var body: some View {
        let _ = RenderWatch.tick("ProjectOverviewContent")
        OverviewAppearanceBoundary(appearanceOverride: appearanceOverride) {
            VStack(alignment: .leading, spacing: Space.md) {
                header.overviewSection("header")
                needsYou.overviewSection("needs")
                agents.accessibilityIdentifier("combined.overview.agents").overviewSection("agents")
                vitals.overviewSection("vitals")
                missions.overviewSection("missions")
                VStack(alignment: .leading, spacing: Space.md) { activity }.overviewSection("activity")
                if let note = model.receiptAttributionNote {
                    Text(note).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
                whatChanged.overviewSection("changes")
                health.overviewSection("health")
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    // MARK: 0. Header

    private var header: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Text("Overview").font(.title3.weight(.semibold)).modifier(OverviewHeadingInk())
            if let b = model.branch {
                Label(b, systemImage: "arrow.triangle.branch")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    .labelStyle(.titleAndIcon)
            }
            Spacer(minLength: Space.sm)
            if let line = model.savedLine {
                Text(line).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    .lineLimit(1)
            }
        }
    }

    // MARK: 1. Vitals

    @ViewBuilder private var vitals: some View {
        if SeededDemoWorkspace.active {
            VStack(alignment: .leading, spacing: Space.sm) {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 172), spacing: Space.sm)], spacing: Space.sm) {
                    ForEach(model.tiles.filter { !["runs", "tokens"].contains($0.id) }) {
                        OverviewTileView(tile: $0, open: open)
                    }
                }
                Text("Agent jobs and tokens: Not available in the demo.")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
        } else {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 172), spacing: Space.sm)], spacing: Space.sm) {
                ForEach(model.tiles) { OverviewTileView(tile: $0, open: open) }
            }
        }
    }

    // MARK: 2. Needs you

    @ViewBuilder private var needsYou: some View {
        switch model.needsYou {
        case .unavailable(let why):
            OverviewQuietLine(systemImage: "questionmark.circle", title: "Needs you",
                              detail: "Not available. " + why, tone: .neutral)
        case .ok(let rows) where rows.isEmpty:
            OverviewEmptyNeedsYouLine()
        case .ok(let rows):
            OverviewSectionCard("Needs you", systemImage: "hand.raised.fill", count: rows.count, tone: .needsYou, prominentCount: true) {
                VStack(alignment: .leading, spacing: Space.xs) {
                    ForEach(rows) { r in
                        HomeRow(title: r.title, detail: r.detail, leading: {
                            OverviewStateIcon(systemImage: "exclamationmark.circle.fill", tone: .needsYou, size: 13)
                        }, trailing: {
                            if let d = r.destination, let label = r.actionLabel {
                                Button(label) { open(d) }.controlSize(.small)
                                    .accessibilityLabel("\(label): \(r.title)")
                            }
                        })
                    }
                }
            }
        }
    }

    // MARK: 3. Agents

    @ViewBuilder private var agents: some View {
        switch model.agents {
        case .unavailable(let why):
            OverviewUnavailableCard(title: "Agents", systemImage: "person.2", reason: why)
        case .ok(let list) where list.rows.isEmpty:
            OverviewQuietLine(systemImage: "person.2", title: "Agents",
                              detail: list.older.map { "None live or recent. \($0.count) older finished runs (\($0.breakdown))." }
                                  ?? "No lanes or runs recorded.", tone: .neutral)
        case .ok(let list):
            OverviewSectionCard("Agents", systemImage: "person.2", count: list.totalCount,
                     accessory: {
                Text(list.rows.contains { $0.stateLabel == "Unknown" }
                     ? "Unknown: owner or process state could not be confirmed"
                     : "Last observed app and worker state").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }, content: {
                VStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(list.rows) { OverviewAgentRowView(row: $0, open: open) }
                    if list.hiddenCount > 0 {
                        Text("+ \(list.hiddenCount) more").font(HomeType.secondary)
                            .foregroundStyle(HomeType.secondaryColor)
                    }
                    if let o = list.older {
                        Button { open(.agents) } label: {
                            Text("\(o.count) older finished \(o.count == 1 ? "run" : "runs") (\(o.breakdown)), not counted above")
                                .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        }
                        .buttonStyle(.plain)
                        .accessibilityHint("Opens Bridge")
                    }
                }
            })
        }
    }

    // MARK: 4. Missions

    @ViewBuilder private var missions: some View {
        switch model.missions {
        case .unavailable(let why):
            OverviewUnavailableCard(title: "Missions", systemImage: "flag", reason: why)
        case .ok(let list) where list.rows.isEmpty:
            OverviewQuietLine(systemImage: "flag", title: "Missions",
                              detail: "No Missions marked now or next.", tone: .neutral)
        case .ok(let list):
            OverviewSectionCard("Missions", systemImage: "flag", count: list.rows.count, accessory: {
                Button("Open Missions") { open(.missions) }.buttonStyle(.link).font(HomeType.secondary)
                    .accessibilityIdentifier("combined.overview.missions")
            }, content: {
                VStack(alignment: .leading, spacing: Space.md) {
                    ForEach(list.rows) { r in OverviewMissionRowView(row: r, open: open) }
                    if list.hasMore {
                        Text("More Missions are open. See the Missions tab.").font(HomeType.secondary)
                            .foregroundStyle(HomeType.secondaryColor)
                    }
                }
            })
        }
    }

    // MARK: 5. Activity

    @ViewBuilder private var activity: some View {
        if !SeededDemoWorkspace.active { OverviewActivityCard(source: model.agentActivity) }
        let commitsCard = OverviewCommitsCard(source: model.commits, previewHoverDay: previewHoverDay)
        let runsCard = OverviewRunsCard(source: model.runs, previewHoverDay: previewHoverDay)
        if SeededDemoWorkspace.active {
            commitsCard
            OverviewQuietLine(systemImage: "info.circle", title: "Provider activity",
                detail: "Not available in the demo.", tone: .neutral)
        } else if wide, case .ok(let series) = model.runs, series.showsChart {
            HStack(alignment: .top, spacing: Space.md) {
                commitsCard.frame(maxWidth: .infinity, alignment: .topLeading).layoutPriority(1)
                runsCard.frame(width: max(380, (width - 2 * Space.lg - Space.md) * 0.44), alignment: .topLeading)
            }
        } else {
            commitsCard
            runsCard
        }
        if !SeededDemoWorkspace.active, let chats = model.chatChecks, chats.available {
            let detail = "\(chats.linked) linked chats: \(chats.verified) verified, \(chats.failed) failed, \(chats.unverified) unverified. " + chats.reason
            OverviewQuietLine(systemImage: "checkmark.bubble", title: "Recorded chat candidates", detail: detail, tone: .neutral)
                .help(detail)
        } else if !SeededDemoWorkspace.active {
            OverviewQuietLine(systemImage: "questionmark.bubble", title: "Chat checks",
                detail: "Recorded chat-check counts unavailable. Shared and unchecked chat work remains Unverified.", tone: .neutral)
        }
    }

    // MARK: 6. What changed

    @ViewBuilder private var whatChanged: some View {
        switch model.changes {
        case .unavailable(let why):
            OverviewUnavailableCard(title: "What changed", systemImage: "clock.arrow.circlepath", reason: why)
        case .ok(let c) where c.isEmpty:
            OverviewQuietLine(systemImage: "clock.arrow.circlepath", title: "What changed",
                              detail: "No finished runs or news saved.", tone: .neutral)
        case .ok(let c):
            OverviewSectionCard("What changed", systemImage: "clock.arrow.circlepath", accessory: {
                HStack(spacing: Space.sm) {
                    if let n = model.newsUnread {
                        Text(n == 0 ? "No unread updates" : "\(n) unread \(n == 1 ? "update" : "updates")")
                            .font(HomeType.secondary.weight(n == 0 ? .regular : .semibold))
                            .foregroundStyle(n == 0 ? HomeType.secondaryColor : .primary)
                    }
                    Button("Open News") { open(.news) }.buttonStyle(.link).font(HomeType.secondary)
                        .accessibilityIdentifier("combined.overview.news")
                }
            }, content: {
                OverviewChangesList(changes: c, open: open)
            })
        }
    }

    // MARK: 7. Health

    private var health: some View {
        OverviewSectionCard("Health", systemImage: "heart.text.square") {
            OverviewChipFlow(chips: model.chips, open: open)
        }
    }
}

// MARK: - Building blocks

struct OverviewTileView: View {
    let tile: OverviewTile
    let open: (OverviewDestination) -> Void
    @Environment(\.overviewAppearance) private var appearance

    private var card: some View { OverviewTileCard(tile: tile) }

    var body: some View {
        if let d = tile.destination {
            Button { open(d) } label: { card }
                .buttonStyle(.plain)
                .help(OverviewTilePresentation.fullHelp(tile).isEmpty ? (tile.destinationLabel ?? "Open details") : OverviewTilePresentation.fullHelp(tile))
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(tile.label): \(tile.value). \(OverviewTilePresentation.fullHelp(tile).replacingOccurrences(of: "\n", with: ". "))")
                .accessibilityHint("Opens \(tile.destinationLabel ?? "details")")
                .accessibilityAddTraits(.isButton)
                .accessibilityIdentifier("combined.overview.tile." + tile.id)
        } else {
            card
                .help(OverviewTilePresentation.fullHelp(tile))
                .accessibilityElement(children: .ignore)
                .accessibilityLabel("\(tile.label): \(tile.value). \(OverviewTilePresentation.fullHelp(tile))")
        }
    }
}

/// The tile surface itself, shared by the Overview vitals and the Bridge and
/// Review dashboards so every summary tile in the app is one component.
/// `extra` sits under the support line (the Bridge usage meters); `selected`
/// draws the accent ring a dashboard uses for its active filter.
struct OverviewTileCard<Extra: View>: View {
    let tile: OverviewTile
    var selected: Bool = false
    /// Shows the "Details >" corner; nil = only when the tile has a destination.
    var affordance: Bool? = nil
    let extra: Extra
    @Environment(\.overviewAppearance) private var appearance

    init(tile: OverviewTile, selected: Bool = false, affordance: Bool? = nil, @ViewBuilder extra: () -> Extra) {
        self.tile = tile; self.selected = selected; self.affordance = affordance; self.extra = extra()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Image(systemName: tile.systemImage).font(.system(size: 12))
                    .foregroundStyle(tile.tone == .neutral ? appearance.secondary : appearance.tone(tile.tone))
                    .accessibilityHidden(true)
                Text(tile.label).font(HomeType.secondary).foregroundStyle(appearance.heading).lineLimit(1)
            }
            Text(tile.value)
                .font(.system(size: 22, weight: .semibold))
                .foregroundStyle(OverviewTilePresentation.isQuiet(tile) ? appearance.secondary : (tile.tone == .neutral ? appearance.primary : appearance.tone(tile.tone)))
                .lineLimit(1).minimumScaleFactor(0.7)
            Text(OverviewTilePresentation.support(tile).isEmpty ? " " : OverviewTilePresentation.support(tile))
                .font(HomeType.secondary).foregroundStyle(appearance.secondary).lineLimit(tile.id == "tokens" ? 2 : 1)
                .help(OverviewTilePresentation.fullHelp(tile))
            extra
            Spacer(minLength: 0)
            // Reserved even with no destination, so tiles never change size.
            HStack(spacing: 2) {
                Spacer(minLength: 0)
                Text(tile.destinationLabel ?? "Details").font(.system(size: 11))
                Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold))
            }
            .foregroundStyle(appearance.secondary)
            .opacity((affordance ?? (tile.destination != nil)) ? 1 : 0)
            .accessibilityHidden(true)
        }
        .frame(maxWidth: .infinity, minHeight: 112, maxHeight: .infinity, alignment: .topLeading)
        .overviewCardSurface(tone: tile.tone)
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(Color.accentColor.opacity(selected ? 0.85 : 0), lineWidth: 1.5))
        .overviewSection("tile." + tile.id)
        .contentShape(Rectangle())
    }
}
extension OverviewTileCard where Extra == EmptyView {
    init(tile: OverviewTile, selected: Bool = false, affordance: Bool? = nil) {
        self.init(tile: tile, selected: selected, affordance: affordance, extra: { EmptyView() })
    }
}

/// A collapsed one-liner for "nothing here" or "not available": no box.
/// The ordinary successful-empty state, shared with the minimum-width render.
struct OverviewEmptyNeedsYouLine: View {
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "checkmark.circle").font(.system(size: 13))
                .foregroundStyle(appearance.tone(.good)).accessibilityHidden(true)
            ViewThatFits(in: .horizontal) {
                Text("Nothing needs you (runs from the last 48 hours)").fixedSize()
                Text("Nothing needs you · 48h").fixedSize()
                Text("Nothing needs you").fixedSize()
            }
            .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Space.xs)
        .help("Nothing needs you. Run results count from the last 48 hours.")
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Nothing needs you. Run results count from the last 48 hours.")
    }
}

private struct OverviewQuietLine: View {
    @Environment(\.overviewAppearance) private var appearance
    let systemImage: String
    let title: String
    let detail: String
    let tone: HomeTone
    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: systemImage).font(.system(size: 13))
                .foregroundStyle(tone == .neutral ? appearance.secondary : appearance.tone(tone))
                .accessibilityHidden(true)
            Text(title).font(.callout.weight(.semibold)).foregroundStyle(appearance.heading)
            Text(detail).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).lineLimit(2)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, Space.xs)
        .accessibilityElement(children: .combine)
    }
}

/// A source that is not available collapses to a header and its reason. It never
/// draws an empty list or an all-clear.
private struct OverviewUnavailableCard: View {
    @Environment(\.overviewAppearance) private var appearance
    let title: String
    let systemImage: String
    let reason: String
    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
            Image(systemName: systemImage).font(.system(size: 12)).foregroundStyle(HomeType.secondaryColor)
            Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(appearance.heading)
            Text("Not available. " + reason).font(HomeType.secondary)
                .foregroundStyle(HomeType.secondaryColor).lineLimit(2)
            Spacer(minLength: 0)
        }
        .overviewCardSurface()
        .accessibilityElement(children: .combine)
    }
}

private struct OverviewOutcomeChip: View {
    @Environment(\.overviewAppearance) private var appearance
    let outcome: OverviewOutcome?
    let text: String
    var note: String? = nil
    var body: some View {
        let tone: HomeTone = outcome == .failed ? .failed : (outcome == .verified ? .good : .neutral)
        HStack(spacing: 4) {
            Image(systemName: outcome?.systemImage ?? "questionmark.circle").font(.system(size: 11))
            Text(text).font(.system(size: 11, weight: .medium)).lineLimit(1)
        }
        .foregroundStyle(appearance.capsuleInk(tone))
        .padding(.horizontal, 6).padding(.vertical, 1)
        .background(appearance.tone(tone).opacity(tone == .neutral ? 0.12 : 0.16), in: Capsule())
        .help(note ?? "")
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(text + (note.map { ". " + $0 } ?? ""))
    }
}

private struct OverviewAgentRowView: View {
    @Environment(\.overviewAppearance) private var appearance
    let row: OverviewAgentRow
    let open: (OverviewDestination) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Image(systemName: row.stateImage).font(.system(size: 13))
                    .foregroundStyle(appearance.agentState(row))
                    .frame(width: 16).accessibilityHidden(true)
                Text(row.title).font(Typography.projectName).lineLimit(1)
                if row.count > 1 { HomeCountBadge(count: row.count) }
                Text(row.stateLabel).font(HomeType.secondary)
                    .foregroundStyle(appearance.agentState(row))
                Spacer(minLength: Space.sm)
                if let r = row.result { OverviewOutcomeChip(outcome: r.outcome, text: r.text, note: r.note) }
                if let d = row.destination, let l = row.destinationLabel {
                    Button(l) { open(d) }.controlSize(.small)
                        .accessibilityIdentifier(d == .chat ? "combined.overview.chat" : "combined.overview.other")
                }
            }
            if let n = row.stateNote {
                Text(n).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).padding(.leading, 22)
            }
            if let task = row.task {
                Text((row.taskIsRecorded ? "Recorded task: " : "") + OverviewText.headline(task, limit: 140))
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    .lineLimit(1).truncationMode(.tail).padding(.leading, 22)
            }
        }
        .accessibilityElement(children: .contain)
    }
}

private struct OverviewMissionRowView: View {
    @Environment(\.overviewAppearance) private var appearance
    let row: OverviewMissionRow
    let open: (OverviewDestination) -> Void
    var body: some View {
        Button { open(.missions) } label: { content }
            .buttonStyle(.plain)
            .accessibilityHint("Opens the Missions tab")
    }
    private var content: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                Text(MissionStatusPalette.glyph(row.status))
                    .font(.system(size: 11)).foregroundStyle(MissionStatusPalette.color(row.status))
                    .accessibilityHidden(true)
                Text(row.status.capitalized).font(.system(size: 11, weight: .medium))
                    .foregroundStyle(HomeType.secondaryColor)
                Spacer(minLength: 0)
                if row.total > 0 {
                    Text("\(row.done) of \(row.total) tasks").font(HomeType.number)
                        .foregroundStyle(HomeType.secondaryColor)
                } else {
                    Text("No tasks yet").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold))
                    .foregroundStyle(HomeType.secondaryColor).accessibilityHidden(true)
            }
            Text(row.title).font(Typography.projectName).lineLimit(2)
                .fixedSize(horizontal: false, vertical: true)
            if let f = row.fraction {
                OverviewProgressBar(fraction: f)
            }
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// A real progress bar: single accent hue for magnitude, same-ramp track.
private struct OverviewProgressBar: View {
    let fraction: Double
    var body: some View {
        Capsule().fill(Color.accentColor.opacity(0.18))
            .frame(height: 6)
            .overlay(alignment: .leading) {
                GeometryReader { g in
                    Capsule().fill(Color.accentColor)
                        .frame(width: max(fraction > 0 ? 6 : 0, g.size.width * fraction))
                }
            }
            .accessibilityHidden(true)
    }
}

private struct OverviewChangesList: View {
    let changes: OverviewChanges
    let open: (OverviewDestination) -> Void
    @State private var showCommits = false
    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(changes.finishedRuns) { change in
                if case .run(let runID, let title, let meta, let outcome, let note) = change {
                    HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                        OverviewOutcomeChip(outcome: outcome, text: outcome?.label ?? "Not classified", note: note)
                            .frame(width: 124, alignment: .leading)
                        Button { open(.receiptRun(runID.replacingOccurrences(of: "run:", with: ""))) } label: {
                            Text(title).font(.callout).lineLimit(1).truncationMode(.tail)
                        }
                        .buttonStyle(.plain).help(note ?? "Open the run report")
                        Spacer(minLength: Space.sm)
                        Text(meta).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor).lineLimit(1)
                    }
                }
            }
            if !changes.finishedRuns.isEmpty && !changes.news.isEmpty { Divider().opacity(0.5) }
            ForEach(changes.news) { change in
                if case .news(_, let title, let meta) = change {
                    HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                        Image(systemName: "sparkle").font(.system(size: 11))
                            .foregroundStyle(HomeType.secondaryColor)
                            .frame(width: changes.finishedRuns.isEmpty ? 16 : 100, alignment: .leading)
                            .accessibilityHidden(true)
                        Text(title).font(.callout).lineLimit(1).truncationMode(.tail)
                        Spacer(minLength: Space.sm)
                        Text(meta).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                }
            }
            if !changes.collapsedCommits.isEmpty {
                Button { showCommits.toggle() } label: {
                    HStack(spacing: 6) {
                        Image(systemName: showCommits ? "chevron.down" : "chevron.right")
                            .font(.system(size: 10, weight: .semibold)).frame(width: 12)
                        Text("\(changes.collapsedCommits.count) maintenance commits")
                            .font(HomeType.secondary)
                    }
                    .foregroundStyle(HomeType.secondaryColor).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                if showCommits {
                    ForEach(changes.collapsedCommits) { change in
                        if case .news(_, let title, let meta) = change {
                            HStack {
                                Text(title).font(HomeType.secondary).lineLimit(1)
                                Spacer(minLength: Space.sm)
                                Text(meta).font(HomeType.secondary)
                            }
                            .foregroundStyle(HomeType.secondaryColor).padding(.leading, 18)
                        }
                    }
                }
            }
        }
    }
}

private struct OverviewChipFlow: View {
    @Environment(\.overviewAppearance) private var appearance
    let chips: [OverviewChip]
    let open: (OverviewDestination) -> Void
    var body: some View {
        OverviewFlowLayout(spacing: Space.sm) {
            ForEach(chips) { c in
                chip(c)
            }
        }
    }
    @ViewBuilder private func chip(_ c: OverviewChip) -> some View {
        if let d = c.destination {
            Button { open(d) } label: { chipBody(c) }.buttonStyle(.plain)
                .accessibilityHint("Opens the details")
        } else { chipBody(c) }
    }
    private func chipBody(_ c: OverviewChip) -> some View {
        Group {
            Group {
                HStack(spacing: 5) {
                    Image(systemName: c.systemImage).font(.system(size: 12))
                    Text(c.label).font(.system(size: 12, weight: .medium)).lineLimit(1)
                }
                .foregroundStyle(appearance.capsuleInk(c.tone))
                .padding(.horizontal, 9).padding(.vertical, 4)
                .background(appearance.tone(c.tone).opacity(c.tone == .neutral ? 0.12 : 0.16), in: Capsule())
                .fixedSize()
                .accessibilityElement(children: .combine)
            }
        }
    }
}

/// Left-to-right wrapping layout: chips keep their natural width and never truncate.
struct OverviewFlowLayout: Layout {
    var spacing: CGFloat
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(width: proposal.width ?? .infinity, subviews: subviews).size
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let r = arrange(width: bounds.width, subviews: subviews)
        for (i, f) in r.frames.enumerated() {
            subviews[i].place(at: CGPoint(x: bounds.minX + f.minX, y: bounds.minY + f.minY),
                              proposal: ProposedViewSize(f.size))
        }
    }
    private func arrange(width: CGFloat, subviews: Subviews) -> (size: CGSize, frames: [CGRect]) {
        var frames: [CGRect] = []
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0, maxX: CGFloat = 0
        for v in subviews {
            let s = v.sizeThatFits(.unspecified)
            if x > 0, x + s.width > width { x = 0; y += rowH + spacing; rowH = 0 }
            frames.append(CGRect(origin: CGPoint(x: x, y: y), size: s))
            x += s.width + spacing; rowH = max(rowH, s.height); maxX = max(maxX, x - spacing)
        }
        return (CGSize(width: maxX, height: y + rowH), frames)
    }
}

// MARK: - Charts (dataviz skill: form first, color last)
//
// Form: commits per day is magnitude over time, ONE series, so columns in one
// sequential hue (the system accent), no legend (the title names it). Run
// outcomes are three STATUS states, so they take the app's own StatusPalette
// with icon + label in the legend, stacked with a 2 pt surface gap. Two charts,
// one axis each, never a dual axis. No categorical palette is added.

private enum OverviewChartMetrics {
    static let plotHeight: CGFloat = 96
    static let gap: CGFloat = 2
}

/// The full day range the chart covers, so a quiet stretch is drawn as empty time
/// instead of being cut from the axis.
private func overviewDomain(_ days: [Date]) -> ClosedRange<Date> {
    let first = days.first ?? Date()
    let last = Calendar.current.date(byAdding: .day, value: 1, to: days.last ?? first) ?? first
    return first...last
}

/// Tick labels drawn in plain SwiftUI beside the chart. Swift Charts' own leading
/// axis labels rendered white in the light-mode off-screen harness whatever style
/// was set (cause not found), so the labels are ours and the plot height is fixed.
private struct OverviewYAxisFrame<Content: View>: View {
    let top: Int
    @ViewBuilder let content: Content
    var body: some View {
        let ticks = top <= 3 ? Array((0...top).reversed()) : [top, top / 2, 0]
        HStack(alignment: .top, spacing: 6) {
            VStack(alignment: .trailing, spacing: 0) {
                ForEach(Array(ticks.enumerated()), id: \.offset) { i, t in
                    Text("\(t)").font(.system(size: 10).monospacedDigit())
                        .foregroundStyle(HomeType.secondaryColor)
                    if i < ticks.count - 1 { Spacer(minLength: 0) }
                }
            }
            .frame(width: 26, height: OverviewChartMetrics.plotHeight + 12, alignment: .top)
            .offset(y: -6)
            content
        }
    }
}

private func overviewDayLabel(_ d: Date) -> String {
    d.formatted(.dateTime.month(.abbreviated).day())
}

/// Maps a pointer x (in plot coordinates) to the nearest day in `days`.
private func overviewNearestDay(_ proxy: ChartProxy, x: CGFloat, days: [Date]) -> Date? {
    guard let d: Date = proxy.value(atX: x), !days.isEmpty else { return nil }
    return days.min { abs($0.timeIntervalSince(d)) < abs($1.timeIntervalSince(d)) }
}

struct OverviewCommitsCard: View {
    nonisolated static func plotMaximum(_ peak: Int) -> Int {
        // Leave at least 20% of the plot above the highest bar so its top
        // annotation cannot paint into the separate card header.
        OverviewBins.niceMax(Int(ceil(Double(max(0, peak)) * 1.25)))
    }

    let source: OverviewSource<[OverviewCommitBin]>
    var previewHoverDay: Date?
    @State private var hover: Date?

    var body: some View {
        let _ = RenderWatch.tick("OverviewCommitsCard")
        switch source {
        case .unavailable(let why):
            OverviewUnavailableCard(title: "Commits per day", systemImage: "chart.bar", reason: why)
        case .ok(let bins):
            let total = bins.reduce(0) { $0 + $1.count }
            let active = hover ?? previewHoverDay
            let shown = active.flatMap { d in bins.first { $0.day == d } }
            OverviewSectionCard("Commits per day", systemImage: "chart.bar", accessory: {
                if let s = shown {
                    Text("\(overviewDayLabel(s.day)): \(s.count) \(s.count == 1 ? "commit" : "commits")")
                        .font(HomeType.secondary.weight(.semibold))
                } else {
                    Text(total == 0 ? "Last 30 days" : "\(total) in the last 30 days")
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
            }, content: {
                if total == 0 {
                    Text("No commits in the last 30 days.").font(HomeType.secondary)
                        .foregroundStyle(HomeType.secondaryColor)
                        .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
                } else {
                    OverviewYAxisFrame(top: Self.plotMaximum(bins.map(\.count).max() ?? 1)) {
                        chart(bins, shown: shown)
                    }
                }
            })
        }
    }

    private func chart(_ bins: [OverviewCommitBin], shown: OverviewCommitBin?) -> some View {
        let peak = bins.map(\.count).max() ?? 1
        let top = Self.plotMaximum(peak)
        let peakBin = bins.first { $0.count == peak }
        return Chart {
            ForEach(bins) { b in
                BarMark(x: .value("Day", b.day, unit: .day), y: .value("Commits", Double(b.count)), width: .ratio(0.62))
                    .foregroundStyle(Color.accentColor.opacity(shown == nil || shown?.day == b.day ? 1 : 0.45))
                    .cornerRadius(3)
            }
            if let p = peakBin, shown == nil {
                RuleMark(x: .value("Day", p.day, unit: .day), yStart: .value("", Double(p.count)), yEnd: .value("", Double(p.count)))
                    .opacity(0)
                    .annotation(position: .top, spacing: 2, overflowResolution: .init(x: .fit(to: .chart), y: .disabled)) {
                        Text("\(p.count)").font(.system(size: 11, weight: .semibold).monospacedDigit())
                            .foregroundStyle(HomeType.secondaryColor)
                    }
            }
            if let s = shown {
                RuleMark(x: .value("Day", s.day, unit: .day))
                    .foregroundStyle(Color.secondary.opacity(0.35))
                    .lineStyle(StrokeStyle(lineWidth: 1))
            }
        }
        .chartYScale(domain: 0...Double(top))
        .chartXScale(domain: overviewDomain(bins.map(\.day)))
        .chartYAxis {
            AxisMarks(position: .leading, values: [0, Double(top) / 2, Double(top)]) { _ in
                AxisGridLine(stroke: StrokeStyle(lineWidth: 1)).foregroundStyle(Color.secondary.opacity(0.15))
            }
        }
        .chartXAxis {
            AxisMarks(values: .stride(by: .day, count: 7)) { _ in
                AxisValueLabel(format: .dateTime.month(.abbreviated).day())
            }
        }
        .chartPlotStyle { $0.frame(height: OverviewChartMetrics.plotHeight) }
        .chartOverlay { proxy in
            GeometryReader { geo in
                Rectangle().fill(.clear).contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let p):
                            guard let frame = proxy.plotFrame else { return }
                            hover = overviewNearestDay(proxy, x: p.x - geo[frame].origin.x, days: bins.map(\.day))
                        case .ended: hover = nil
                        }
                    }
            }
        }
        .accessibilityLabel("Commits per day for the last 30 days. Busiest day \(peak) commits.")
    }
}

struct OverviewRunsCard: View {
    @Environment(\.overviewAppearance) private var appearance
    let source: OverviewSource<OverviewRunSeries>
    var previewHoverDay: Date?
    @State private var hover: Date?

    var body: some View {
        let _ = RenderWatch.tick("OverviewRunsCard")
        switch source {
        case .unavailable(let why):
            OverviewSectionCard(OverviewJobCopy.title, systemImage: "chart.bar.xaxis") {
                Text(OverviewJobCopy.subtitle).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                Text("Not available. " + why).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
        case .ok(let series):
            let active = hover ?? previewHoverDay
            let shown = active.flatMap { d in series.bins.first { $0.day == d } }
            OverviewSectionCard(OverviewJobCopy.title, systemImage: "chart.bar.xaxis", accessory: {
                if let s = shown {
                    Text("\(overviewDayLabel(s.day)): \(readout(s))").font(HomeType.secondary.weight(.semibold))
                        .lineLimit(1)
                } else {
                    Text(series.total == 0 ? "Last 30 days" : "\(series.total) agent jobs")
                        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                }
            }, content: {
                Text(OverviewJobCopy.subtitle).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                if !series.showsChart {
                    Text(series.summaryLine).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                } else {
                    VStack(alignment: .leading, spacing: Space.sm) {
                        OverviewYAxisFrame(top: OverviewBins.niceMax(series.bins.map(\.total).max() ?? 1)) {
                            chart(series, shown: shown)
                        }
                        legend(series)
                    }
                }
            })
        }
    }

    private func color(_ o: OverviewOutcome) -> Color {
        switch o {
        case .verified: return appearance.state(.good)
        case .unverified: return appearance.secondary
        case .failed: return appearance.state(.bad)
        }
    }

    private func legend(_ s: OverviewRunSeries) -> some View {
        HStack(spacing: Space.md) {
            ForEach(OverviewOutcome.allCases, id: \.self) { o in
                HStack(spacing: 4) {
                    RoundedRectangle(cornerRadius: 2).fill(color(o)).frame(width: 10, height: 10)
                    Image(systemName: o.systemImage).font(.system(size: 10))
                    Text(o.label).font(HomeType.secondary)
                }
                .foregroundStyle(HomeType.secondaryColor)
                .help(OverviewJobCopy.help(o))
            }
            Spacer(minLength: 0)
        }
        .overlay(alignment: .trailing) {
            if s.unclassified > 0 {
                Text("\(s.unclassified) not classified, not drawn").font(HomeType.secondary)
                    .foregroundStyle(HomeType.secondaryColor)
            }
        }
    }

    private func readout(_ b: OverviewRunBin) -> String {
        var parts: [String] = []
        if b.verified > 0 { parts.append("\(b.verified) verified") }
        if b.unverified > 0 { parts.append("\(b.unverified) unverified") }
        if b.failed > 0 { parts.append("\(b.failed) failed") }
        return parts.isEmpty ? "no finished runs" : parts.joined(separator: ", ")
    }

    private func chart(_ s: OverviewRunSeries, shown: OverviewRunBin?) -> some View {
        let peak = s.bins.map(\.total).max() ?? 1
        let top = OverviewBins.niceMax(peak)
        // 2 pt surface gap between stacked segments, expressed in value units.
        let g = OverviewChartMetrics.gap * Double(top) / Double(OverviewChartMetrics.plotHeight)
        let order: [(OverviewOutcome, KeyPath<OverviewRunBin, Int>)] =
            [(.verified, \.verified), (.unverified, \.unverified), (.failed, \.failed)]
        return Chart {
            ForEach(s.bins) { b in
                let dim = shown != nil && shown?.day != b.day
                ForEach(0..<order.count, id: \.self) { idx in
                    let (o, kp) = order[idx]
                    let n = b[keyPath: kp]
                    if n > 0 {
                        let below = order[..<idx].reduce(0) { $0 + b[keyPath: $1.1] }
                        BarMark(x: .value("Day", b.day, unit: .day),
                                yStart: .value("From", Double(below) + (below > 0 ? g / 2 : 0)),
                                yEnd: .value("To", Double(below + n) - (below + n < b.total ? g / 2 : 0)),
                                width: .ratio(0.62))
                            .foregroundStyle(color(o).opacity(dim ? 0.45 : 1))
                            .cornerRadius(2)
                    }
                }
            }
            if let sel = shown {
                RuleMark(x: .value("Day", sel.day, unit: .day))
                    .foregroundStyle(Color.secondary.opacity(0.35))
            }
        }
        .chartYScale(domain: 0...Double(top))
        .chartXScale(domain: overviewDomain(s.bins.map(\.day)))
        .chartYAxis {
            AxisMarks(position: .leading, values: top <= 3 ? Array(0...top).map(Double.init) : [0, Double(top) / 2, Double(top)]) { _ in
                AxisGridLine(stroke: StrokeStyle(lineWidth: 1)).foregroundStyle(Color.secondary.opacity(0.15))
            }
        }
        .chartXAxis {
            AxisMarks(values: .stride(by: .day, count: 7)) { _ in
                AxisValueLabel(format: .dateTime.month(.abbreviated).day())
            }
        }
        .chartPlotStyle { $0.frame(height: OverviewChartMetrics.plotHeight) }
        .chartOverlay { proxy in
            GeometryReader { geo in
                Rectangle().fill(.clear).contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let p):
                            guard let frame = proxy.plotFrame else { return }
                            hover = overviewNearestDay(proxy, x: p.x - geo[frame].origin.x, days: s.bins.map(\.day))
                        case .ended: hover = nil
                        }
                    }
            }
        }
        .accessibilityLabel("Agent jobs per day for the last 30 days, by outcome. \(s.total) classified jobs. " + OverviewJobCopy.subtitle)
    }
}
