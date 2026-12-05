import SwiftUI

// The Review dashboard's views (Mission m-fd46e6ce, Fable's spec). Tiles are
// fixed chrome; at most ReviewDashboard.cardCap cards; everything else is ONE
// Text over the ReviewDoc document. Nothing here merges, rejects or runs git:
// every button opens the existing `commandem-bridge://` action, which the
// pane's BridgeActionHost hands to Review & Merge (with its confirmation).

struct ReviewDashboardContent: View {
    let derived: ReviewDerived
    let now: Date
    var avatars: [String: ProjectAvatar] = [:]
    let filter: ReviewFilter?
    var selectTile: (String) -> Void = { _ in }

    static let documentAnchor = "review.document"

    var body: some View {
        ScrollViewReader { proxy in
            VStack(alignment: .leading, spacing: Space.sm) {
                content { withAnimation(Motion.animation(.easeInOut(duration: 0.2))) {
                    proxy.scrollTo(Self.documentAnchor, anchor: .top)
                } }
            }
        }
    }

    @ViewBuilder private func content(showAll: @escaping () -> Void) -> some View {
        DashTileGrid(tiles: ReviewDashboard.tiles(derived.counts, now: now)) { tile in
            DashTile(tile: tile, role: .filter(selected: filter?.rawValue == tile.id,
                                               action: { selectTile(tile.id) }))
        }
        if filter == nil || filter == .toDecide {
            DashSectionHeader(title: "To decide", systemImage: "arrow.triangle.merge", count: derived.counts.toDecide,
                              tone: derived.counts.toDecide > 0 ? .needsYou : .neutral)
            if let empty = derived.emptyLine {
                Text(empty).font(HomeType.secondary).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .overviewCardSurface()
            }
            ForEach(derived.cards.prefix(ReviewDashboard.cardCap)) { card in
                ReviewCardView(card: card, now: now, avatar: avatars[card.row.project])
            }
            if derived.hiddenCards > 0 {
                DashShowAllButton(title: "Show all \(derived.cards.count + derived.hiddenCards)",
                                  hint: "\(derived.hiddenCards) more in the list below", action: showAll)
            }
        }
        if let line = derived.filteredEmptyLine {
            Text(line).font(HomeType.secondary).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .overviewCardSurface()
        }
        if !derived.document.text.characters.isEmpty {
            Text(derived.document.text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, Space.md)
                .id(Self.documentAnchor)
        }
    }
}

struct ReviewCardView: View {
    let card: ReviewCard
    let now: Date
    let avatar: ProjectAvatar?
    @Environment(\.overviewAppearance) private var appearance

    private var trustTone: DashTone {
        switch MissionTrustStateVocab.from(card.trustState) {
        case .verified: return .good
        case .checkPassedUnproven: return .info
        case .failed, .tampered, .couldNotRun: return .failed
        default: return .neutral
        }
    }

    var body: some View {
        let row = card.row
        let glyph = TrustGlyph.forState(card.trustState, trust: card.trust)
        DashActionCard(project: row.project, avatar: avatar, note: dashAge(row.finishedAt, now: now) ?? "age unknown",
                       headline: BridgeDoc.clip(row.headline, ReviewDoc.taskCap),
                       tone: trustTone == .failed ? .failed : .neutral, identifier: "review.card",
                       chips: {
                           OverviewFlowLayout(spacing: 6) {
                               DashChip(text: card.trustLabel, systemImage: TrustGlyph.systemImage(for: glyph.shape),
                                        tone: trustTone, help: card.trustHelp)
                               DashChip(text: "Ended: " + card.ended, systemImage: "flag.checkered")
                               if let stat = row.diffStat, !stat.isEmpty {
                                   DashChip(text: BridgeDoc.clip(stat, 60), systemImage: "plus.forwardslash.minus")
                               }
                               if !card.kind.isEmpty { DashChip(text: card.kind, systemImage: "gearshape") }
                               if let agent = card.agent { DashChip(text: agent, systemImage: "cpu") }
                               if let m = card.missionRef {
                                   DashChip(text: "Mission " + BridgeDoc.clip(m, 40), systemImage: "flag")
                               }
                           }
                       },
                       detail: {
                           Text("How it is known: " + card.knownBy).font(.system(size: 11))
                               .foregroundStyle(appearance.secondary).lineLimit(2).help(card.trustHelp)
                           if let says = card.agentSays {
                               Text("Agent says: " + says).font(.system(size: 11))
                                   .foregroundStyle(appearance.dash(.needsYou)).lineLimit(2)
                           }
                       },
                       footer: {
                           HStack(spacing: 6) {
                               DashActions(actions: row.actions.filter { [.diff, .merge, .reject].contains($0.verb) },
                                           subject: row.headline)
                               Spacer(minLength: Space.sm)
                               DashActions(actions: row.actions.filter { [.debrief, .retry].contains($0.verb) },
                                           subject: row.headline)
                           }
                           .padding(.top, 2)
                       })
    }
}
