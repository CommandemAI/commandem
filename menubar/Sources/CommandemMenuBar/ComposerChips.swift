import SwiftUI

/// The composer chips use their own observations and plain identity inputs,
/// so streaming message updates do not invalidate the row's chip views.
struct ComposerChips: View, Equatable {
    let chat: CommandemChat
    let model: CommandemModel
    let identity: SquadronChatIdentity

    static func == (lhs: ComposerChips, rhs: ComposerChips) -> Bool {
        lhs.chat === rhs.chat && lhs.identity == rhs.identity
    }

    var body: some View {
        HStack(spacing: 6) {
            ComposerSquadronChip(identity: identity, model: model, chat: chat).equatable()
            ChatProbeBadge(chat: chat)
        }
    }
}

struct ComposerSquadronChip: View, Equatable {
    let identity: SquadronChatIdentity
    let model: CommandemModel
    let chat: CommandemChat
    @State private var matches: [SquadronChatMatch] = []
    @State private var updatesEnabled = true
    @State private var presented: SquadronJSON?
    @State private var expanded = false
    @State private var detail: SquadronJSON?
    @AppStorage(ProbePrefs.enabledKey) private var probesEnabled = true

    static func == (lhs: ComposerSquadronChip, rhs: ComposerSquadronChip) -> Bool {
        lhs.identity == rhs.identity && lhs.chat === rhs.chat
    }

    #if DEBUG
    @MainActor static var onBodyForTesting: (() -> Void)?
    @MainActor static var onMatchCheckForTesting: (() -> Void)?
    #endif

    private struct MatchInput: Equatable {
        let identity: SquadronChatIdentity
        let revision: Int
    }

    private struct DetailInput: Equatable {
        let id: String
        let revision: Int
        let expanded: Bool
    }

    var body: some View {
        #if DEBUG
        let _ = Self.onBodyForTesting?()
        #endif
        let store = SquadronStore.shared
        let key = MatchInput(identity: identity, revision: store.revision)
        Group {
            if let match = matches.first {
                OverviewAppearanceBoundary(appearanceOverride: nil) {
                    ComposerSquadronButton(match: match, count: matches.count) {
                        expanded = false
                        detail = nil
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
            detail = nil
            presented = request.squadron
        }
        .task(id: key) {
            let next = SquadronChatMatch.resolveAll(identity, in: store.openSquadrons)
            if next != matches { matches = next }
            let enabled = SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey)
            if enabled != updatesEnabled { updatesEnabled = enabled }
            store.watchChat(chat, identity: identity)
            #if DEBUG
            Self.onMatchCheckForTesting?()
            #endif
        }
        .popover(item: $presented) { squadron in
            OverviewAppearanceBoundary(appearanceOverride: nil) {
                squadronPopover(squadron)
            }
        }
    }

    private func squadronPopover(_ squadron: SquadronJSON) -> some View {
        let store = SquadronStore.shared
        let current = detail ?? store.openSquadrons.first { $0.id == squadron.id } ?? squadron
        let key = DetailInput(id: squadron.id, revision: store.revision, expanded: expanded)
        let card = BridgePlan.squadronPlan(current, runs: [], stopWithoutAsking: false)
        var context = BridgeActionContext()
        context.register(current)
        context.confirmSquadronMemberStops = true
        return ScrollView {
            VStack(alignment: .leading, spacing: Space.sm) {
                if matches.count > 1, matches.contains(where: { $0.squadron.id == current.id }) {
                    Picker("Squadron", selection: Binding(get: { current.id }, set: { id in
                        guard let next = matches.first(where: { $0.squadron.id == id }) else { return }
                        expanded = false
                        detail = nil
                        presented = next.squadron
                    })) {
                        ForEach(matches, id: \.squadron.id) { match in
                            Text(match.squadron.title).tag(match.squadron.id)
                        }
                    }
                }
                if matches.contains(where: { $0.source != .workbench }), !chat.registryPreferenceKey.isEmpty {
                    Toggle("Post squadron updates in this chat", isOn: $updatesEnabled)
                        .accessibilityIdentifier("chat.squadron.updates")
                        .onChange(of: updatesEnabled) { _, enabled in
                            SquadronChatUpdates.setEnabled(enabled, tab: chat.registryPreferenceKey)
                            store.watchChat(chat, identity: identity)
                        }
                }
                BridgeSquadronCard(squadron: card, now: Date(), expanded: expanded) { expanded.toggle() }
                if let match = matches.first(where: { $0.squadron.id == current.id }) {
                    Text(match.description).font(.caption).foregroundStyle(.secondary)
                }
                Text(ProbeBadgeState.resolve(override: chat.probeOverride, masterOn: probesEnabled).accessibilityLabel)
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(Space.md)
        }
        .frame(width: 480)
        .frame(maxHeight: 540)  // bounded-scroller: one squadron card, details are one attributed Text plus a lane/span-capped Canvas, own popover host
        .bridgeActions(model: model, paneHost: nil, context: context, onChanged: {
            Task { await store.refresh(commandemPath: model.commandemPath) }
        })
        .task(id: key) {
            guard key.expanded else { return }
            let loaded = await SquadronStore.loadDetail(commandemPath: model.commandemPath,
                                                        project: squadron.project, id: key.id)
            if !Task.isCancelled { detail = loaded }
        }
        .onChange(of: store.revision) {
            if !store.openSquadrons.contains(where: { $0.id == squadron.id }) {
                presented = nil
                detail = nil
            }
        }
    }
}

struct ComposerSquadronButton: View {
    let match: SquadronChatMatch
    var count = 1
    let open: () -> Void

    private var label: String {
        count == 1 ? "Squadron " + match.squadron.title : "\(count) squadrons"
    }
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Button(action: open) {
            HStack(spacing: 5) {
                Circle().fill(appearance.dash(match.tone)).frame(width: 7, height: 7)
                Image(systemName: "person.3.fill").font(.system(size: 11))
            }
            .composerChip()
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(count == 1 ? match.squadron.title + " · " + match.description : label)
        .accessibilityLabel(label)
        .accessibilityValue(count == 1 ? match.description : "Open the squadron list")
        .accessibilityIdentifier("chat.squadron.chip")
    }
}
