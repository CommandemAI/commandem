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

    private var subscriptionIdentity: SquadronChatIdentity {
        var subscription = identity
        subscription.tab = chat.registryPreferenceKey
        return subscription
    }

    var body: some View {
        HStack(spacing: 6) {
            ComposerSquadronChip(identity: subscriptionIdentity, model: model, chat: chat).equatable()
            ChatProbeBadge(chat: chat)
        }
    }
}

struct ComposerSquadronChip: View, Equatable {
    let identity: SquadronChatIdentity
    let model: CommandemModel
    let chat: CommandemChat
    @State private var matches: [SquadronChatMatch] = []
    @State private var availableSquadrons: [SquadronJSON] = []
    @State private var updatesEnabled = true
    @State private var presented: SquadronJSON?
    @State private var popoverOpen = false
    @State private var isBinding = false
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
        let project: String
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
        let key = MatchInput(identity: identity, project: chat.registryProject, revision: store.revision)
        let origin = availableSquadrons.first { SquadronChatUpdates.isOrigin(identity, of: $0) }
        let match = matches.first
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            ComposerSquadronButton(title: origin?.title ?? availableSquadrons.first?.title ?? "Squadrons",
                                   description: match?.description ?? "Open squadron list",
                                   tone: match?.tone ?? .info, count: availableSquadrons.count) {
                expanded = origin?.queue != nil
                detail = nil
                presented = origin
                popoverOpen = true
            }
        }
        .onChange(of: store.presentation) { _, request in
            guard let request, request.chat == ObjectIdentifier(chat) else { return }
            expanded = false
            detail = nil
            presented = request.squadron
            popoverOpen = true
        }
        .task(id: key) {
            let next = SquadronChatMatch.resolveAll(identity, in: store.openSquadrons)
            if next != matches { matches = next }
            let origins = store.openSquadrons.filter { SquadronChatUpdates.isOrigin(identity, of: $0) }
            let related = Set((next.map(\.squadron) + origins).map(\.id))
            let visible = Self.projectSquadrons(key.project, related: related, rows: store.openSquadrons)
            if visible != availableSquadrons { availableSquadrons = visible }
            let enabled = SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey)
            if enabled != updatesEnabled { updatesEnabled = enabled }
            store.watchChat(chat, identity: identity)
            #if DEBUG
            Self.onMatchCheckForTesting?()
            #endif
        }
        .onDisappear { store.unwatchChat(chat) }
        .popover(isPresented: $popoverOpen) {
            OverviewAppearanceBoundary(appearanceOverride: nil) {
                if let presented {
                    squadronPopover(presented)
                } else {
                    squadronPicker()
                        .padding(Space.md)
                        .frame(minWidth: 240, alignment: .leading)
                }
            }
        }
    }

    static func projectSquadrons(_ project: String, related: Set<String>, rows: [SquadronJSON]) -> [SquadronJSON] {
        rows.filter { row in
            row.open != false && (related.contains(row.id) ||
                                  (!project.isEmpty && row.project.caseInsensitiveCompare(project) == .orderedSame))
        }
    }

    private func squadronPicker() -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            if availableSquadrons.isEmpty {
                Text("No open squadrons in this project.").foregroundStyle(.secondary)
            } else {
                Text("Load a squadron into this chat").font(.headline)
                ForEach(availableSquadrons) { squadron in
                    Button(squadron.title) { selectSquadron(squadron) }
                        .disabled(isBinding || identity.tab?.isEmpty != false)
                        .accessibilityIdentifier("chat.squadron.load." + squadron.id)
                }
            }
        }
    }

    private func selectSquadron(_ squadron: SquadronJSON) {
        guard !isBinding, let tab = identity.tab, !tab.isEmpty else { return }
        if SquadronChatUpdates.isOrigin(identity, of: squadron), squadron.origin_chat_tab != nil {
            expanded = squadron.queue != nil
            detail = nil
            presented = squadron
            return
        }
        isBinding = true
        Task {
            defer { isBinding = false }
            let result = await CommandemExec.capture(
                commandemPath: model.commandemPath,
                ["squadron", "link", squadron.project, squadron.id, "--chat", tab,
                 "--chat-address", identity.address, "--json"],
                timeout: 10
            )
            guard result.ok,
                  let linked = SquadronStore.decodeDetail(result.output, project: squadron.project, id: squadron.id) else {
                model.flash(result.combined.isEmpty ? "Could not load this squadron." : result.combined)
                return
            }
            presented = linked
            detail = linked
            expanded = linked.queue != nil
            await SquadronStore.shared.refresh(commandemPath: model.commandemPath)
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
                if !availableSquadrons.isEmpty {
                    Menu("Load a squadron") {
                        ForEach(availableSquadrons) { row in
                            Button(row.title) { selectSquadron(row) }
                        }
                    }
                    .disabled(isBinding || identity.tab?.isEmpty != false)
                }
                if SquadronChatUpdates.isOrigin(identity, of: current), !chat.registryPreferenceKey.isEmpty {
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
    let title: String
    let description: String
    let tone: DashTone
    let count: Int
    let open: () -> Void

    init(title: String, description: String, tone: DashTone, count: Int, open: @escaping () -> Void) {
        self.title = title
        self.description = description
        self.tone = tone
        self.count = count
        self.open = open
    }

    init(match: SquadronChatMatch, count: Int = 1, open: @escaping () -> Void) {
        self.init(title: match.squadron.title, description: match.description, tone: match.tone, count: count, open: open)
    }

    private var label: String {
        if count == 0 { return "Squadrons" }
        return count == 1 ? "Squadron " + title : "\(count) squadrons"
    }
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Button(action: open) {
            HStack(spacing: 5) {
                if count > 0 {
                    Circle().fill(appearance.dash(tone)).frame(width: 7, height: 7)
                }
                Image(systemName: "person.3.fill").font(.system(size: 11))
            }
            .composerChip()
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help(count == 1 ? title + " · " + description : label)
        .accessibilityLabel(label)
        .accessibilityValue(count == 1 ? description : "Open the squadron list")
        .accessibilityIdentifier("chat.squadron.chip")
    }
}
