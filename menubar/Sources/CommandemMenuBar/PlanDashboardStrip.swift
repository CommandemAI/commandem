import SwiftUI

/// The Plan dashboard strip: chrome above the Missions document, never inside
/// its scroller. Renders a precomputed `PlanDashboard.Summary` (derived on
/// card or Active now change, not in `body`). Tiles are the shared `DashTile`
/// in the shared `DashTileGrid` (adaptive, always wraps, no sideways scroll);
/// decision cards are the shared `DashActionCard`, capped, with "Show all"
/// opening the filtered Missions document below (Mission m-8ec4342f).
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

    /// One tile row is at least the shared tile's minimum height; a narrow
    /// pane wraps to more rows instead of scrolling or clipping.
    static let tileHeight: CGFloat = DashCompactTileCard.height
    /// Decision cards drawn in the strip; the rest are one "Show all" away.
    static let visibleCards = 2
    static let headerHeight: CGFloat = 20
    static let stageHeight: CGFloat = 26
    static let cardMinWidth: CGFloat = 260
    static let spacing: CGFloat = Space.sm

    var body: some View {
        let _ = HarnessPhase.count("body.PlanDashboardStrip")
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            VStack(alignment: .leading, spacing: Self.spacing) {
                header.frame(height: Self.headerHeight)
                if !collapsed {
                    tiles
                    stages.frame(height: Self.stageHeight)
                    decisionRow
                }
            }
            .frame(maxWidth: .infinity, alignment: .topLeading)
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

    /// Persisted per window (SceneStorage), written only by the More toggle.
    @SceneStorage("commandem.plan.dashboard.tilesExpanded") var tilesExpanded = false

    private var tiles: some View {
        DashCompactStrip(tiles: summary.tiles.map(PlanDashboard.overviewTile), expanded: $tilesExpanded) { tile in
            let bucket = PlanDashboard.Bucket(rawValue: tile.id)
            let selected = bucket.map { filter == .tile($0) } ?? false
            DashTile(tile: tile, role: .filter(selected: selected, action: {
                guard let bucket else { return }
                onFilter(selected ? nil : .tile(bucket))
            }), identifierPrefix: "plan.dashboard.tile.", compact: true)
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
            VStack(alignment: .leading, spacing: Self.spacing) {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: Self.cardMinWidth), spacing: Self.spacing,
                                             alignment: .top)],
                          alignment: .leading, spacing: Self.spacing) {
                    ForEach(summary.cards.prefix(Self.visibleCards)) { card in
                        PlanDashDecisionCard(card: card, working: working,
                                             onOpen: { onOpen(card.id) }, onChat: { onChat(card.id) },
                                             onMarkDone: { onMarkDone(card.id) })
                    }
                }
                let more = summary.moreCards + max(0, summary.cards.count - Self.visibleCards)
                if more > 0 {
                    DashShowAllButton(title: "Show all", hint: "\(more) more in the list below") {
                        onFilter(.tile(summary.cards.contains { $0.reason == .landedOpen } ? .landedOpen : .nowNoWork))
                    }
                }
            }
            .accessibilityIdentifier("plan.dashboard.decisions")
        }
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
        DashActionCard(project: card.project, avatar: nil, note: stepLine, headline: card.title,
                       headlineLines: 1, tone: card.reason == .landedOpen ? .needsYou : .neutral,
                       identifier: "plan.dashboard.card",
                       chips: { EmptyView() },
                       detail: {
                           if !card.knownBy.isEmpty {
                               Text(card.knownBy).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                                   .lineLimit(2).help(card.knownBy)
                           }
                           if !footer.isEmpty {
                               Text(footer).font(.system(size: 11).monospacedDigit())
                                   .foregroundStyle(appearance.secondary).lineLimit(1)
                           }
                       },
                       footer: {
                           HStack(spacing: 6) {
                               Button("Open", action: onOpen).buttonStyle(.bordered)
                                   .accessibilityIdentifier("plan.dashboard.card.open")
                               Button("Work in Chat", action: onChat).buttonStyle(.bordered)
                                   .accessibilityIdentifier("plan.dashboard.card.chat")
                               if card.reason == .landedOpen {
                                   Button("Mark done", action: onMarkDone).buttonStyle(.borderedProminent)
                                       .disabled(working)
                                       .help("Mark this Mission done. You are asked for evidence first.")
                                       .accessibilityIdentifier("plan.dashboard.card.done")
                               }
                           }
                           .controlSize(.small).padding(.top, 2)
                       })
    }
}
