import SwiftUI

// Shared parts of the Bridge and Review dashboards (Mission m-92ecc379). Every
// surface here is the Overview's: the tile is OverviewTileCard, the card is
// overviewCardSurface, ink comes from the OverviewAppearance in the
// environment, so Bridge, Review and Overview read as one app.
//
// Actions never get a new path: a card button opens the same
// `commandem-bridge://<verb>/<id>` link the text documents emitted, and the
// pane's BridgeActionHost maps it through BridgeActionMap exactly as before
// (Allow and Deny still hand off to the Inbox approvals record).

/// Tones for chips and dots: the Overview's four plus "in flight".
enum DashTone: Equatable {
    case needsYou, failed, good, neutral, info

    var home: HomeTone {
        switch self {
        case .needsYou: return .needsYou
        case .failed: return .failed
        case .good: return .good
        case .neutral, .info: return .neutral
        }
    }
}

extension OverviewAppearance {
    func dash(_ tone: DashTone) -> Color { tone == .info ? state(.info) : self.tone(tone.home) }
    func dashInk(_ tone: DashTone) -> Color { tone == .info ? state(.info) : capsuleInk(tone.home) }
}

/// What a tile does when clicked. One tile view, three roles: a dashboard
/// filter (selected ring, clears on a second click), a route to an existing
/// destination, or a plain display with no click.
enum DashTileRole {
    case filter(selected: Bool, action: () -> Void)
    case route(OverviewDestination, open: (OverviewDestination) -> Void)
    case display

    var isSelected: Bool {
        if case .filter(let selected, _) = self { return selected }
        return false
    }
}

/// THE summary tile (Mission m-8ec4342f). It replaces DashTileButton,
/// PlanDashTileView and OverviewTileView's button: one surface
/// (`OverviewTileCard`), one model (`OverviewTile`), one set of accessibility
/// identifiers. `identifierPrefix` defaults to `dashboard.tile.` for filters
/// and displays and `combined.overview.tile.` for routes; Plan passes its own
/// so its existing identifiers keep working.
struct DashTile<Extra: View>: View {
    let tile: OverviewTile
    let role: DashTileRole
    var identifierPrefix: String? = nil
    /// The compact face (about 64 pt: title and value on one line, subtitle
    /// only if it fits) for dashboard strips that must stay short.
    var compact: Bool = false
    let extra: Extra

    init(tile: OverviewTile, role: DashTileRole, identifierPrefix: String? = nil, compact: Bool = false,
         @ViewBuilder extra: () -> Extra) {
        self.tile = tile; self.role = role; self.identifierPrefix = identifierPrefix
        self.compact = compact; self.extra = extra()
    }

    @ViewBuilder private var face: some View {
        if compact {
            DashCompactTileCard(tile: tile, selected: role.isSelected)
        } else {
            OverviewTileCard(tile: tile, selected: role.isSelected, affordance: affordance) { extra }
        }
    }

    static func identifier(for tile: OverviewTile, role: DashTileRole, prefix: String? = nil) -> String {
        if let prefix { return prefix + tile.id }
        if case .route = role { return "combined.overview.tile." + tile.id }
        return "dashboard.tile." + tile.id
    }

    private var affordance: Bool {
        switch role {
        case .filter: return tile.destinationLabel != nil
        case .route: return true
        case .display: return false
        }
    }

    var body: some View {
        let help = OverviewTilePresentation.fullHelp(tile)
        let label = "\(tile.label): \(tile.value). \(help.replacingOccurrences(of: "\n", with: ". "))"
        let id = Self.identifier(for: tile, role: role, prefix: identifierPrefix)
        let card = face
        switch role {
        case .filter(let selected, let action):
            Button(action: action) { card }
                .buttonStyle(.plain)
                .help(help.isEmpty ? (tile.destinationLabel ?? tile.label) : help)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(label)
                .accessibilityHint(selected ? "Clears the filter" : "Filters the list")
                .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
                .accessibilityIdentifier(id)
        case .route(let destination, let open):
            Button { open(destination) } label: { card }
                .buttonStyle(.plain)
                .help(help.isEmpty ? (tile.destinationLabel ?? "Open details") : help)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(label)
                .accessibilityHint("Opens \(tile.destinationLabel ?? "details")")
                .accessibilityAddTraits(.isButton)
                .accessibilityIdentifier(id)
        case .display:
            card
                .help(help)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(label)
                .accessibilityIdentifier(id)
        }
    }
}

extension DashTile where Extra == EmptyView {
    init(tile: OverviewTile, role: DashTileRole, identifierPrefix: String? = nil, compact: Bool = false) {
        self.init(tile: tile, role: role, identifierPrefix: identifierPrefix, compact: compact,
                  extra: { EmptyView() })
    }
}

/// The compact tile face: icon, title and value on one line; the subtitle
/// below it only when it fits (never wraps, never grows the tile).
struct DashCompactTileCard: View {
    static let height: CGFloat = 64
    let tile: OverviewTile
    var selected: Bool = false
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let _ = HarnessPhase.count("body.DashCompactTileCard")
        let quiet = OverviewTilePresentation.isQuiet(tile)
        let support = OverviewTilePresentation.support(tile)
        let valueColor = quiet ? appearance.secondary
            : (tile.tone == .neutral ? appearance.primary : appearance.tone(tile.tone))
        let icon = OverviewTileIcon(name: tile.systemImage)
            .foregroundStyle(tile.tone == .neutral ? appearance.secondary : appearance.tone(tile.tone))
        // Title and value on one line when both fit; otherwise the value drops
        // under the title (a long value such as "Not graded" never clips the title).
        ViewThatFits(in: .horizontal) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    icon.accessibilityHidden(true)
                    Text(tile.label).font(HomeType.secondary).foregroundStyle(appearance.heading)
                        .lineLimit(1).fixedSize(horizontal: true, vertical: false)
                    Spacer(minLength: 4)
                    Text(tile.value).font(.system(size: 17, weight: .semibold)).foregroundStyle(valueColor)
                        .lineLimit(1).fixedSize(horizontal: true, vertical: false)
                }
                ViewThatFits(in: .horizontal) {
                    Text(support.isEmpty ? " " : support).font(HomeType.secondary)
                        .foregroundStyle(appearance.secondary).lineLimit(1).fixedSize(horizontal: true, vertical: false)
                    Text(" ").font(HomeType.secondary)
                }
            }
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    icon.accessibilityHidden(true)
                    Text(tile.label).font(HomeType.secondary).foregroundStyle(appearance.heading)
                        .lineLimit(1).minimumScaleFactor(0.75)
                }
                Text(tile.value).font(.system(size: 15, weight: .semibold)).foregroundStyle(valueColor)
                    .lineLimit(1).minimumScaleFactor(0.6)
            }
        }
        .harnessPhase("dashTile.ViewThatFits")
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
        .overviewCardSurface(tone: tile.tone)
        .frame(height: Self.height)
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(Color.accentColor.opacity(selected ? 0.85 : 0), lineWidth: 1.5))
        .contentShape(Rectangle())
    }
}

/// What a compact strip draws: tiles, then at most one "More (N)" slot when
/// the collapsed strip would pass two rows, or "Fewer" when expanded.
enum DashStripItem: Equatable {
    case tile(Int), more(Int), fewer

    static func items(count: Int, columns: Int, expanded: Bool) -> [DashStripItem] {
        let c = max(1, columns)
        let all = (0..<max(0, count)).map { DashStripItem.tile($0) }
        if count <= 2 * c { return all }
        if expanded { return all + [.fewer] }
        let visible = 2 * c - 1
        return Array(all.prefix(visible)) + [.more(count - visible)]
    }

    static func rows(_ itemCount: Int, columns: Int) -> Int {
        let c = max(1, columns)
        return itemCount == 0 ? 0 : (itemCount + c - 1) / c
    }
}

/// A short tile strip: compact tiles, never more than two rows while
/// collapsed. The column count is derived once from the measured width
/// (`columns(width:tiles:)`), so one layout is built per pass. It replaces an
/// outer `ViewThatFits` over eight candidate layouts, which laid out every
/// tile eight times at mount (Mission m-aa38f554: 3.3 s of 4.0 s).
/// `expanded` is the caller's (a SceneStorage, so it persists per window).
struct DashCompactStrip<Tile: View>: View {
    static var minimumTileWidth: CGFloat { 140 }
    /// Columns that fit `width`, at most one per tile plus the toggle slot and
    /// never more than 8: the most `c` with `c` minimum cells and `c - 1` gaps
    /// inside the width, else 1. This is what the old outer `ViewThatFits`
    /// over 8...1 candidates chose, computed once instead of laid out 8 times.
    static func mostColumns(tiles: Int) -> Int { max(1, min(tiles + 1, 8)) }
    static func columns(width: CGFloat, tiles: Int) -> Int {
        let most = mostColumns(tiles: tiles)
        guard width.isFinite else { return most }
        let fit = Int(((min(width, 10_000) + Space.sm) / (minimumTileWidth + Space.sm)).rounded(.down))
        return max(1, min(most, fit))
    }

    let tiles: [OverviewTile]
    @Binding var expanded: Bool
    let tile: (OverviewTile) -> Tile

    init(tiles: [OverviewTile], expanded: Binding<Bool>, @ViewBuilder tile: @escaping (OverviewTile) -> Tile) {
        self.tiles = tiles; self._expanded = expanded; self.tile = tile
    }

    /// The column count from the measured width. It starts at a typical
    /// count and is replaced after the first layout; a resize that keeps the
    /// same count writes nothing and re-renders nothing.
    @State private var measured = 3

    var body: some View {
        let _ = DashStripDiagnostics.noteBody()
        let _ = HarnessPhase.count("body.DashCompactStrip")
        let forced = DashStripDiagnostics.forcedColumns
        layout(columns: forced ?? min(measured, Self.mostColumns(tiles: tiles.count)))
            .frame(maxWidth: .infinity, alignment: .leading)
            .onGeometryChange(for: Int.self, of: { [count = tiles.count] in
                Self.columns(width: $0.size.width, tiles: count)
            }, action: { if forced == nil, measured != $0 { measured = $0 } })
            .onAppear { DashStripDiagnostics.noteMounted(tiles: tiles.count) }
    }

    private func layout(columns c: Int) -> some View {
        DashStripDiagnostics.noteLayoutBuild()
        let items = DashStripItem.items(count: tiles.count, columns: c, expanded: expanded)
        let rows = stride(from: 0, to: items.count, by: c).map { Array(items[$0..<min($0 + c, items.count)]) }
        return VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                HStack(spacing: Space.sm) {
                    ForEach(Array(row.enumerated()), id: \.offset) { _, item in
                        cell(item).frame(minWidth: Self.minimumTileWidth, idealWidth: Self.minimumTileWidth,
                                         maxWidth: .infinity)
                    }
                    ForEach(0..<(c - row.count), id: \.self) { _ in
                        Color.clear.frame(minWidth: Self.minimumTileWidth, idealWidth: Self.minimumTileWidth,
                                          maxWidth: .infinity, maxHeight: 0)
                    }
                }
            }
        }
    }

    @ViewBuilder private func cell(_ item: DashStripItem) -> some View {
        switch item {
        case .tile(let i): tile(tiles[i])
        case .more(let n): DashStripToggle(title: "More (\(n))", systemImage: "chevron.down") { expanded = true }
        case .fewer: DashStripToggle(title: "Fewer", systemImage: "chevron.up") { expanded = false }
        }
    }
}

/// The "More (N)" / "Fewer" slot: same height and surface as a compact tile.
struct DashStripToggle: View {
    let title: String
    let systemImage: String
    let action: () -> Void
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Text(title).font(HomeType.secondary)
                Image(systemName: systemImage).font(.system(size: 10, weight: .semibold))
            }
            .foregroundStyle(appearance.secondary)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .overviewCardSurface()
            .frame(height: DashCompactTileCard.height)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(systemImage == "chevron.down" ? "Show the remaining tiles" : "Show fewer tiles")
        .accessibilityLabel(title)
        .accessibilityIdentifier("dashboard.strip.toggle")
    }
}

/// The tile row: one adaptive grid, minimum 160, that ALWAYS wraps. Nothing
/// scrolls sideways and no tile is clipped at any width.
struct DashTileGrid<Tile: View>: View {
    static var minimumTileWidth: CGFloat { 160 }
    /// Columns the adaptive grid fits in `width` for `count` tiles (pure, so
    /// the wrapping rule is testable without a render).
    static func columnCount(width: CGFloat, count: Int, spacing: CGFloat = Space.sm) -> Int {
        guard count > 0 else { return 0 }
        let fit = Int(((width + spacing) / (minimumTileWidth + spacing)).rounded(.down))
        return max(1, min(count, fit))
    }

    let tiles: [OverviewTile]
    let tile: (OverviewTile) -> Tile
    /// A last grid cell that observes its own state (the Bridge's Admiral tile).
    let trailing: AnyView?
    init(tiles: [OverviewTile], trailing: AnyView? = nil, @ViewBuilder tile: @escaping (OverviewTile) -> Tile) {
        self.tiles = tiles; self.trailing = trailing; self.tile = tile
    }
    var body: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: Self.minimumTileWidth), spacing: Space.sm)],
                  alignment: .leading, spacing: Space.sm) {
            ForEach(tiles) { t in tile(t) }
            if let trailing { trailing }
        }
    }
}

/// The one action card: avatar, project and age, headline, chips, detail
/// lines, then a footer of actions. Bridge rows, Review cards and Plan
/// decision cards all draw through it, so every "needs you" card in the app
/// has one surface. Actions in the footer open `commandem-bridge://` links
/// (DashActions) and run only through BridgeActionMap.
struct DashActionCard<Chips: View, Detail: View, Footer: View>: View {
    let project: String
    let avatar: ProjectAvatar?
    let note: String
    let headline: String
    var headlineLines: Int = 2
    var tone: DashTone = .neutral
    let identifier: String
    let chips: Chips
    let detail: Detail
    let footer: Footer
    @Environment(\.overviewAppearance) private var appearance

    init(project: String, avatar: ProjectAvatar?, note: String, headline: String, headlineLines: Int = 2,
         tone: DashTone = .neutral, identifier: String,
         @ViewBuilder chips: () -> Chips, @ViewBuilder detail: () -> Detail, @ViewBuilder footer: () -> Footer) {
        self.project = project; self.avatar = avatar; self.note = note; self.headline = headline
        self.headlineLines = headlineLines; self.tone = tone; self.identifier = identifier
        self.chips = chips(); self.detail = detail(); self.footer = footer()
    }

    var body: some View {
        HStack(alignment: .top, spacing: Space.md) {
            DashAvatar(project: project, avatar: avatar)
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Text(project.isEmpty ? "Fleet" : project).font(.system(size: 12, weight: .medium))
                        .foregroundStyle(appearance.secondary).lineLimit(1)
                    Spacer(minLength: Space.sm)
                    Text(note).font(.system(size: 11).monospacedDigit()).foregroundStyle(appearance.secondary)
                }
                Text(headline)
                    .font(.system(size: 13, weight: .semibold)).foregroundStyle(appearance.primary)
                    .lineLimit(headlineLines).fixedSize(horizontal: false, vertical: true)
                chips
                detail
                footer
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface(tone: tone.home)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier(identifier)
    }
}

/// Per-account usage meters inside the Usage tile.
struct DashUsageMeters: View {
    let meters: [BridgeUsageMeter]
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            ForEach(meters.prefix(4)) { m in
                HStack(spacing: 6) {
                    Text(m.label).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                        .lineLimit(1).truncationMode(.middle).frame(maxWidth: .infinity, alignment: .leading)
                        .layoutPriority(1).help(m.label)
                    HomeMeter(fraction: m.usedPct / 100, width: 32)
                    Text("\(Int(m.usedPct.rounded()))%").font(.system(size: 11).monospacedDigit())
                        .foregroundStyle(appearance.secondary).frame(width: 30, alignment: .trailing)
                }
            }
            if meters.count > 4 {
                Text("\(meters.count - 4) more").font(.system(size: 11)).foregroundStyle(appearance.secondary)
            }
        }
        .padding(.top, 2)
    }
}

/// A section title over its cards: icon, title, count capsule, optional note.
struct DashSectionHeader: View {
    let title: String
    let systemImage: String
    let count: Int?
    var tone: DashTone = .neutral
    var line: String? = nil
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: Space.sm) {
                Image(systemName: systemImage).font(.system(size: 12))
                    .foregroundStyle(tone == .neutral ? appearance.secondary : appearance.dash(tone))
                    .accessibilityHidden(true)
                Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(appearance.heading)
                if let count {
                    Text("\(count)").font(.system(size: 11, weight: .semibold).monospacedDigit())
                        .foregroundStyle(appearance.dashInk(tone))
                        .padding(.horizontal, 7).padding(.vertical, 1)
                        .background(appearance.dash(tone).opacity(tone == .neutral ? 0.12 : 0.16), in: Capsule())
                }
                Spacer(minLength: 0)
            }
            if let line, !line.isEmpty {
                Text(line).font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(2)
            }
        }
        .padding(.top, Space.md)
        .padding(.horizontal, 2)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A small capsule fact: phase, agent and model, trust label, diff stat.
struct DashChip: View {
    let text: String
    var systemImage: String? = nil
    var tone: DashTone = .neutral
    var help: String? = nil
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        HStack(spacing: 4) {
            if let systemImage { Image(systemName: systemImage).font(.system(size: 10, weight: .semibold)) }
            Text(text).font(.system(size: 11, weight: .medium)).lineLimit(1)
        }
        .foregroundStyle(appearance.dashInk(tone))
        .padding(.horizontal, 7).padding(.vertical, 2)
        .background(appearance.dash(tone).opacity(tone == .neutral ? 0.12 : 0.16), in: Capsule())
        .fixedSize()
        .help(help ?? text)
    }
}

/// A row of action buttons for one card. Each button opens the action's
/// existing link, so the pane's BridgeActionHost runs it (confirmations,
/// hand-offs and CLI verbs unchanged).
struct DashActions: View {
    let actions: [BridgeAction]
    var subject: String = ""
    @Environment(\.openURL) private var openURL

    static func isDestructive(_ v: BridgeAction.Verb) -> Bool {
        [.stop, .deny, .reject, .stopMember, .stopSquadron, .cancelContext].contains(v)
    }
    static func isPrimary(_ v: BridgeAction.Verb) -> Bool {
        [.allow, .approve, .merge, .taskOnly].contains(v)
    }
    static func systemImage(_ v: BridgeAction.Verb) -> String? {
        switch v {
        case .open: return "arrow.up.right.square"
        case .stop, .stopMember, .stopSquadron: return "stop.fill"
        case .allow, .approve: return "checkmark"
        case .deny, .reject: return "xmark"
        case .debrief: return "doc.text.magnifyingglass"
        case .retry, .retryOtherAccount: return "arrow.clockwise"
        case .diff: return "plus.forwardslash.minus"
        case .merge: return "arrow.triangle.merge"
        case .nudge: return "bell"
        case .reviewApproval, .reviewPrivacyRecovery: return "tray.and.arrow.down"
        default: return nil
        }
    }

    var body: some View {
        HStack(spacing: 6) {
            ForEach(Array(actions.enumerated()), id: \.offset) { _, a in
                button(a)
            }
        }
        .controlSize(.small)
    }

    @ViewBuilder private func button(_ a: BridgeAction) -> some View {
        let label = Label(a.label, systemImage: Self.systemImage(a.verb) ?? "circle")
            .labelStyle(DashActionLabelStyle(showsIcon: Self.systemImage(a.verb) != nil))
        let tap = { if let url = BridgeDoc.url(for: a) { openURL(url) } }
        Group {
            if Self.isPrimary(a.verb) {
                Button(action: tap) { label }.buttonStyle(.borderedProminent)
            } else if Self.isDestructive(a.verb) {
                Button(role: .destructive, action: tap) { label }.buttonStyle(.bordered).tint(StatusPalette.bad)
            } else {
                Button(action: tap) { label }.buttonStyle(.bordered)
            }
        }
        .accessibilityLabel(subject.isEmpty ? a.label : "\(a.label): \(subject)")
        .accessibilityIdentifier("dashboard.action.\(a.verb.rawValue)")
    }
}

private struct DashActionLabelStyle: LabelStyle {
    let showsIcon: Bool
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 4) {
            if showsIcon { configuration.icon.font(.system(size: 10, weight: .semibold)) }
            configuration.title
        }
    }
}

/// "Show all N": a capped section's way to its full list (the one-document
/// view, or the existing pane for that list).
struct DashShowAllButton: View {
    let title: String
    var hint: String = ""
    let action: () -> Void
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        HStack(spacing: Space.sm) {
            Button(action: action) {
                HStack(spacing: 3) {
                    Text(title)
                    Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold))
                }
                .font(HomeType.secondary)
            }
            .buttonStyle(.link)
            if !hint.isEmpty {
                Text(hint).font(.system(size: 11)).foregroundStyle(appearance.secondary)
            }
        }
        .padding(.leading, 2)
        .accessibilityIdentifier("dashboard.showAll")
    }
}

/// Quiet one-liners (quota, sites, hygiene): no box, as on the Overview.
struct DashQuietLines: View {
    let lines: [String]
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(lines, id: \.self) { line in
                HStack(spacing: Space.sm) {
                    Image(systemName: "info.circle").font(.system(size: 11)).foregroundStyle(appearance.secondary)
                    Text(line).font(HomeType.secondary).foregroundStyle(appearance.secondary).lineLimit(2)
                }
            }
        }
        .padding(.top, Space.md).padding(.horizontal, 2)
    }
}

/// Project identity on a card: the sidebar's avatar when the pane knows it,
/// else a neutral monogram.
struct DashAvatar: View {
    let project: String
    let avatar: ProjectAvatar?
    var size: CGFloat = 22
    var body: some View {
        if let avatar {
            ProjectAvatar(emoji: avatar.emoji, imagePath: avatar.imagePath, colorHex: avatar.colorHex,
                          monogram: avatar.monogram, size: size)
        } else {
            ProjectAvatar(monogram: String(project.prefix(1)).uppercased(), size: size)
        }
    }
}

/// "18m ago", or "age unknown" when the source gave no usable stamp.
func dashAge(_ stamp: String?, now: Date) -> String? {
    guard let stamp, !stamp.isEmpty else { return nil }
    let a = monitorAgo(stamp, now: now)
    return a == "?" ? nil : a
}
