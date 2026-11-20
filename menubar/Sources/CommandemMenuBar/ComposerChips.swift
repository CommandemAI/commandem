import SwiftUI

/// The composer chips use their own observations and plain identity inputs,
/// so streaming message updates do not invalidate the row's chip views.
struct ComposerChips: View, Equatable {
    let chat: CommandemChat
    let model: CommandemModel
    let compact: Bool
    let identity: SquadronChatIdentity

    static func == (lhs: ComposerChips, rhs: ComposerChips) -> Bool {
        lhs.chat === rhs.chat && lhs.identity == rhs.identity && lhs.compact == rhs.compact
    }

    var body: some View {
        HStack(spacing: 6) {
            ComposerSquadronChip(identity: identity, compact: compact, model: model, chat: chat)
            ChatProbeBadge(chat: chat)
        }
    }
}

private struct ComposerSquadronChip: View {
    let identity: SquadronChatIdentity
    let compact: Bool
    let model: CommandemModel
    let chat: CommandemChat
    @State private var match: SquadronChatMatch?
    @State private var presented: SquadronJSON?
    @State private var expanded = false
    @AppStorage(ProbePrefs.enabledKey) private var probesEnabled = true

    private struct MatchInput: Equatable {
        let identity: SquadronChatIdentity
        let revision: Int
    }

    var body: some View {
        let store = SquadronStore.shared
        let key = MatchInput(identity: identity, revision: store.revision)
        Group {
            if let match {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    ComposerSquadronButton(match: match, compact: compact) {
                        expanded = false
                        presented = match.squadron
                    }
                }
            } else if presented != nil {
                // Give a transcript-opened popover an anchor in a chat whose
                // own identity does not match any squadron.
                Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
            }
        }
        .onChange(of: store.presentation) { _, request in
            guard let request, request.chat == ObjectIdentifier(chat) else { return }
            expanded = false
            presented = request.squadron
        }
        .task(id: key) {
            match = SquadronChatMatch.resolve(identity, in: store.openSquadrons)
        }
        .popover(item: $presented) { squadron in
            OverviewAppearanceBoundary(appearanceOverride: nil) {
                squadronPopover(squadron)
            }
        }
    }

    private func squadronPopover(_ squadron: SquadronJSON) -> some View {
        let current = SquadronStore.shared.openSquadrons.first { $0.id == squadron.id } ?? squadron
        let card = BridgePlan.squadronPlan(current, runs: [], stopWithoutAsking: false)
        var context = BridgeActionContext()
        context.register(current)
        context.confirmSquadronMemberStops = true
        return ScrollView {
            VStack(alignment: .leading, spacing: Space.sm) {
                BridgeSquadronCard(squadron: card, now: Date(), expanded: expanded) { expanded.toggle() }
                if let match, match.squadron.id == current.id {
                    Text(match.description).font(.caption).foregroundStyle(.secondary)
                }
                Text(ProbeBadgeState.resolve(override: chat.probeOverride, masterOn: probesEnabled).accessibilityLabel)
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(Space.md)
        }
        .frame(width: 480)
        .frame(maxHeight: 540)
        .bridgeActions(model: model, paneHost: nil, context: context)
    }
}

private struct ComposerSquadronButton: View {
    let match: SquadronChatMatch
    let compact: Bool
    let open: () -> Void
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Button(action: open) {
            HStack(spacing: 5) {
                Circle().fill(appearance.dash(match.tone)).frame(width: 7, height: 7)
                if compact {
                    Image(systemName: "person.3.fill").font(.system(size: 11))
                } else {
                    Text(BridgeDoc.clip(match.squadron.title, 18)).font(.system(size: 11)).lineLimit(1)
                }
            }
            .composerChip()
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(match.squadron.title + " · " + match.description)
        .accessibilityLabel(match.squadron.title)
        .accessibilityIdentifier("chat.squadron.chip")
    }
}
