import SwiftUI

/// The Plan dashboard strip: bounded chrome above the Missions document, never
/// inside its scroller. Renders a precomputed `PlanDashboard.Summary` (derived
/// on card or Active now change, not in `body`). Fixed heights keep the whole
/// strip at or under `maxHeight`; a crowded fleet scrolls the tile row
/// sideways and shows at most three decision cards.
///
/// The tile is local (`PlanDashTileView`), styled with the Overview tile's
/// surface, type and inks. Overview's `OverviewTileView` opens a route, and
/// these tiles filter the document instead; a shared dashboard tile can
/// replace both later.
struct PlanDashboardStrip: View {
    let summary: PlanDashboard.Summary
    let filter: PlanDashboard.Filter?
    let collapsed: Bool
    let working: Bool
    let onToggleCollapsed: () -> Void
    let onFilter: (PlanDashboard.Filter?) -> Void
    let onOpen: (String) -> Void
    let onChat: (String) -> Void
    let onMarkDone: (String) -> Void

    static let tileWidth: CGFloat = 172
    static let tileMinWidth: CGFloat = 148
    static let tileHeight: CGFloat = 92
    static let headerHeight: CGFloat = 20
    static let stageHeight: CGFloat = 26
    static let cardHeight: CGFloat = 100
    static let cardMinWidth: CGFloat = 232
    static let spacing: CGFloat = Space.sm
    /// The strip's tallest layout: header, tiles, stages, cards.
    static let maxHeight: CGFloat = headerHeight + tileHeight + stageHeight + cardHeight + 3 * spacing

    var body: some View {
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            VStack(alignment: .leading, spacing: Self.spacing) {
                header.frame(height: Self.headerHeight)
                if !collapsed {
                    tiles.frame(height: Self.tileHeight)
                    stages.frame(height: Self.stageHeight)
                    decisionRow.frame(height: summary.cards.isEmpty ? Self.stageHeight : Self.cardHeight)
                }
            }
            .frame(maxHeight: Self.maxHeight, alignment: .top)
            .fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("plan.dashboard")
    }

    // MARK: Header

    private var header: some View {
        HStack(spacing: Space.sm) {
            Button(action: onToggleCollapsed) {
                HStack(spacing: 4) {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                        .rotationEffect(.degrees(collapsed ? 0 : 90))
                    Text("Dashboard").font(.subheadline.weight(.semibold))
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(collapsed ? "Show the Plan dashboard" : "Hide the Plan dashboard")
            .accessibilityIdentifier("plan.dashboard.toggle")
            if collapsed {
                Text(digest).font(HomeType.secondary).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: Space.sm)
            if let filter {
                HStack(spacing: 4) {
                    Text("Showing: " + PlanDashboard.filterLabel(filter))
                        .font(HomeType.secondary).lineLimit(1)
                    Button { onFilter(nil) } label: {
                        Image(systemName: "xmark.circle.fill").font(.system(size: 11))
                    }
                    .buttonStyle(.plain)
                    .help("Clear the dashboard filter")
                    .accessibilityLabel("Clear the dashboard filter")
                    .accessibilityIdentifier("plan.dashboard.clearFilter")
                }
                .padding(.horizontal, Space.sm).padding(.vertical, 2)
                .background(Capsule().fill(Color.accentColor.opacity(0.14)))
            }
        }
    }

    private var digest: String {
        summary.tiles.prefix(4).map { "\($0.label) \($0.value)" }.joined(separator: " · ")
    }

    // MARK: Tiles

    /// Six tiles share the row when it is wide enough; otherwise they keep
    /// their 172 pt width and the row scrolls sideways (never wraps).
    private var tiles: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: Self.spacing) {
                ForEach(summary.tiles) { tile in
                    // idealWidth matters: ViewThatFits compares ideal sizes, and a
                    // tile's text would otherwise ask for more than 148.
                    tileView(tile).frame(minWidth: Self.tileMinWidth, idealWidth: Self.tileMinWidth,
                                         maxWidth: .infinity)
                        .frame(height: Self.tileHeight)
                }
            }
            ScrollView(.horizontal, showsIndicators: true) {
                HStack(spacing: Self.spacing) {
                    ForEach(summary.tiles) { tile in
                        tileView(tile).frame(width: Self.tileWidth, height: Self.tileHeight)
                    }
                }
            }
        }
    }

    private func tileView(_ tile: PlanDashboard.Tile) -> some View {
        PlanDashTileView(tile: tile, selected: filter == .tile(tile.id)) {
            onFilter(filter == .tile(tile.id) ? nil : .tile(tile.id))
        }
    }

    // MARK: Stage strip

    private var stages: some View {
        HStack(spacing: 4) {
            ForEach(Array(summary.stages.enumerated()), id: \.element.id) { i, stage in
                if i > 0 {
                    Image(systemName: "chevron.compact.right").font(.system(size: 11))
                        .foregroundStyle(.tertiary).accessibilityHidden(true)
                }
                PlanDashStageCell(stage: stage, selected: filter == .stage(stage.step)) {
                    onFilter(filter == .stage(stage.step) ? nil : .stage(stage.step))
                }
            }
            Text(stageCaption).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                .padding(.leading, Space.sm)
                .layoutPriority(-1)
            Spacer(minLength: 0)
        }
    }

    private var stageCaption: String {
        let open = summary.stages.reduce(0) { $0 + $1.count }
        var s = "open Missions by recorded step"
        if summary.openUngraded > 0 { s += " · \(summary.openUngraded) not graded" }
        return open == 0 && summary.openUngraded == 0 ? "no open Missions" : s
    }

    // MARK: Needs a decision

    @ViewBuilder private var decisionRow: some View {
        if summary.cards.isEmpty {
            HStack(spacing: Space.sm) {
                Text("Needs a decision").font(HomeType.secondary.weight(.semibold))
                Text(PlanDashboard.emptyCardsLine).font(HomeType.secondary).foregroundStyle(.secondary)
                    .lineLimit(1)
                Spacer(minLength: 0)
            }
            .accessibilityIdentifier("plan.dashboard.decisions.empty")
        } else {
            ViewThatFits(in: .horizontal) {
                ForEach((1...summary.cards.count).reversed(), id: \.self) { n in
                    cardsRow(shown: n)
                }
            }
            .accessibilityIdentifier("plan.dashboard.decisions")
        }
    }

    private func cardsRow(shown: Int) -> some View {
        let more = summary.moreCards + (summary.cards.count - shown)
        return HStack(alignment: .top, spacing: Self.spacing) {
            ForEach(summary.cards.prefix(shown)) { card in
                PlanDashDecisionCard(card: card, working: working,
                                     onOpen: { onOpen(card.id) }, onChat: { onChat(card.id) },
                                     onMarkDone: { onMarkDone(card.id) })
                    .frame(minWidth: Self.cardMinWidth, maxWidth: .infinity)
                    .frame(height: Self.cardHeight)
            }
            if more > 0 {
                Button {
                    onFilter(.tile(summary.cards.contains { $0.reason == .landedOpen } ? .landedOpen : .nowNoWork))
                } label: {
                    Text("\(more) more").font(HomeType.secondary).foregroundStyle(.secondary)
                        .fixedSize()
                        .frame(maxHeight: .infinity)
                }
                .buttonStyle(.plain)
                .help("Show every Mission waiting on a decision in the list below")
                .accessibilityIdentifier("plan.dashboard.decisions.more")
            }
        }
    }
}

/// One dashboard tile. Same surface, inks and type scale as `OverviewTileView`;
/// a click filters the Missions document instead of opening a route.
struct PlanDashTileView: View {
    let tile: PlanDashboard.Tile
    let selected: Bool
    let action: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    private var homeTone: HomeTone {
        switch tile.tone {
        case .neutral: return .neutral
        case .warn: return .needsYou
        case .bad: return .failed
        case .good: return .good
        }
    }

    var body: some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 6) {
                    Image(systemName: tile.systemImage).font(.system(size: 12))
                        .foregroundStyle(homeTone == .neutral ? appearance.secondary : appearance.tone(homeTone))
                        .accessibilityHidden(true)
                    Text(tile.label).font(HomeType.secondary).foregroundStyle(appearance.heading).lineLimit(1)
                        .minimumScaleFactor(0.8)
                }
                Text(tile.value)
                    .font(.system(size: 22, weight: .semibold).monospacedDigit())
                    .foregroundStyle(tile.quiet ? appearance.secondary
                                     : (homeTone == .neutral ? appearance.primary : appearance.tone(homeTone)))
                    .lineLimit(1).minimumScaleFactor(0.6)
                Text(tile.support.isEmpty ? " " : tile.support)
                    .font(HomeType.secondary).foregroundStyle(appearance.secondary).lineLimit(1)
                    .minimumScaleFactor(0.85).truncationMode(.tail)
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .overviewCardSurface(tone: tile.quiet ? .neutral : homeTone)
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(Color.accentColor, lineWidth: selected ? 1.5 : 0))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(tile.help + (selected ? "\nClick again to clear the filter." : "\nClick to show these Missions below."))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(tile.label): \(tile.value). \(tile.support)")
        .accessibilityHint(selected ? "Clears the filter" : "Filters the Missions list")
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("plan.dashboard.tile." + tile.id.rawValue)
    }
}

/// One stage cell: the step word and its count of open Missions. A zero cell
/// is dimmed, never hidden, so the five steps always read in order.
struct PlanDashStageCell: View {
    let stage: PlanDashboard.Stage
    let selected: Bool
    let action: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                Text(stage.label).font(HomeType.secondary)
                Text("\(stage.count)").font(HomeType.value)
            }
            .foregroundStyle(stage.count == 0 ? appearance.secondary.opacity(0.7) : appearance.primary)
            .padding(.horizontal, Space.sm).padding(.vertical, 3)
            .background(RoundedRectangle(cornerRadius: Radius.sm)
                .fill(selected ? Color.accentColor.opacity(0.18)
                      : Color(nsColor: appearance.card).opacity(stage.count == 0 ? 0.5 : 1)))
            .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(selected ? Color.accentColor : appearance.secondary.opacity(0.18), lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("\(stage.count) open Missions whose recorded step is \(stage.label)")
        .accessibilityLabel("\(stage.label): \(stage.count) open Missions")
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("plan.dashboard.stage." + stage.step.rawValue)
    }
}

/// One "Needs a decision" card: what landed or sits idle, how it is known,
/// and the three moves that settle it. Mark done goes through the board's own
/// move, which keeps the done-evidence prompt.
struct PlanDashDecisionCard: View {
    let card: PlanDashboard.Card
    let working: Bool
    let onOpen: () -> Void
    let onChat: () -> Void
    let onMarkDone: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    private var stepLine: String {
        [card.stepWord, card.trustLabel].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private var footer: String {
        [card.tasks, card.landedSHA.map { "commit " + $0 }].compactMap { $0 }.joined(separator: " · ")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text(card.project).font(.caption.weight(.semibold)).foregroundStyle(appearance.secondary)
                    .lineLimit(1)
                Text(stepLine).font(.caption).foregroundStyle(appearance.tone(card.reason == .landedOpen ? .needsYou : .neutral))
                    .lineLimit(1)
                Spacer(minLength: 0)
            }
            Text(card.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                .lineLimit(1).truncationMode(.tail)
                .help(card.title)
            Text(card.knownBy.isEmpty ? " " : card.knownBy).font(.caption).foregroundStyle(appearance.secondary)
                .lineLimit(1).truncationMode(.tail)
                .help(card.knownBy)
            Spacer(minLength: 0)
            HStack(spacing: Space.sm) {
                Text(footer).font(.caption.monospacedDigit()).foregroundStyle(appearance.secondary).lineLimit(1)
                Spacer(minLength: 0)
                Button("Open", action: onOpen).accessibilityIdentifier("plan.dashboard.card.open")
                Button("Work in Chat", action: onChat).accessibilityIdentifier("plan.dashboard.card.chat")
                if card.reason == .landedOpen {
                    Button("Mark done", action: onMarkDone).disabled(working)
                        .help("Mark this Mission done. You are asked for evidence first.")
                        .accessibilityIdentifier("plan.dashboard.card.done")
                }
            }
            .buttonStyle(.borderless).font(.caption).controlSize(.small)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .overviewCardSurface(tone: card.reason == .landedOpen ? .needsYou : .neutral)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("plan.dashboard.card")
    }
}
