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

/// A summary tile that filters its dashboard: the Overview tile in a button.
struct DashTileButton<Extra: View>: View {
    let tile: OverviewTile
    let selected: Bool
    let action: () -> Void
    let extra: Extra

    init(tile: OverviewTile, selected: Bool, action: @escaping () -> Void, @ViewBuilder extra: () -> Extra) {
        self.tile = tile; self.selected = selected; self.action = action; self.extra = extra()
    }

    var body: some View {
        let help = OverviewTilePresentation.fullHelp(tile)
        Button(action: action) {
            OverviewTileCard(tile: tile, selected: selected, affordance: tile.destinationLabel != nil) { extra }
        }
        .buttonStyle(.plain)
        .help(help.isEmpty ? (tile.destinationLabel ?? tile.label) : help)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(tile.label): \(tile.value). \(help.replacingOccurrences(of: "\n", with: ". "))")
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("dashboard.tile." + tile.id)
    }
}

extension DashTileButton where Extra == EmptyView {
    init(tile: OverviewTile, selected: Bool, action: @escaping () -> Void) {
        self.init(tile: tile, selected: selected, action: action, extra: { EmptyView() })
    }
}

/// The tile row: one even row when the pane is wide enough for every tile
/// (no empty trailing column), otherwise the Overview's adaptive grid.
struct DashTileGrid<Tile: View>: View {
    let tiles: [OverviewTile]
    let tile: (OverviewTile) -> Tile
    init(tiles: [OverviewTile], @ViewBuilder tile: @escaping (OverviewTile) -> Tile) {
        self.tiles = tiles; self.tile = tile
    }
    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(alignment: .top, spacing: Space.sm) {
                ForEach(tiles) { t in tile(t).frame(minWidth: 128, maxWidth: .infinity, maxHeight: .infinity) }
            }
            .fixedSize(horizontal: false, vertical: true)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: Space.sm)], spacing: Space.sm) {
                ForEach(tiles) { t in tile(t) }
            }
        }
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
