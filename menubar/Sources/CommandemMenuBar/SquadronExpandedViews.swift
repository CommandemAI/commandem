import SwiftUI

// The expanded squadron view and watch mode. Shells render and dispatch: the
// workspace facts come from Go (`squadron show --json`), the poller runs off
// the main thread, and the only live reads are the two leaf views below
// (`SquadronChatLeaf`, `SquadronChatTile`) that observe one chat.

/// What the expanded view needs from the window that a render path must not
/// fetch itself: the binary to run and a way to tell the owner something.
struct SquadronExpandedHost {
    var commandemPath: String?
    var flash: (String) -> Void = { _ in }
}

private struct SquadronExpandedHostKey: EnvironmentKey {
    static let defaultValue = SquadronExpandedHost()
}
extension EnvironmentValues {
    var squadronExpandedHost: SquadronExpandedHost {
        get { self[SquadronExpandedHostKey.self] }
        set { self[SquadronExpandedHostKey.self] = newValue }
    }
}

/// Finds the open chat for a lane address. Defaults to the app's registry;
/// snapshots install fixture chats so the tiles can show real transcripts.
struct SquadronChatResolver {
    var resolve: @MainActor (String) -> CommandemChat? = { ChatRegistry.shared.runningChat(announceAddress: $0) }
}
private struct SquadronChatResolverKey: EnvironmentKey {
    static let defaultValue = SquadronChatResolver()
}
extension EnvironmentValues {
    var squadronChatResolver: SquadronChatResolver {
        get { self[SquadronChatResolverKey.self] }
        set { self[SquadronChatResolverKey.self] = newValue }
    }
}

/// Members | Watch, over one squadron's detail.
struct SquadronExpandedView: View {
    enum Mode: String, CaseIterable { case members = "Members", watch = "Watch" }

    let seed: SquadronJSON
    let now: Date
    /// Fixtures (snapshots) pass the detail so nothing is fetched.
    var fixedEscalations: [AdmiralEscalation]? = nil
    var initialMode: Mode = .members
    @Environment(\.overviewAppearance) private var appearance
    @Environment(\.squadronExpandedHost) private var host
    @State private var mode: Mode
    @State private var poller: SquadronExpandedPoller?
    @State private var watched: [String] = []

    init(seed: SquadronJSON, now: Date, fixedEscalations: [AdmiralEscalation]? = nil, initialMode: Mode = .members) {
        self.seed = seed; self.now = now; self.fixedEscalations = fixedEscalations
        self.initialMode = initialMode
        _mode = State(initialValue: initialMode)
    }

    private var squadron: SquadronJSON { poller?.detail ?? seed }
    private var escalations: [AdmiralEscalation] { fixedEscalations ?? poller?.escalations ?? [] }
    private var members: [SquadronMemberJSON] { squadron.members.filter { $0.dismissed != true } }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            strip
            Picker("View", selection: $mode) {
                ForEach(Mode.allCases, id: \.self) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.segmented).labelsHidden().frame(maxWidth: 220)
            .accessibilityIdentifier("bridge.squadron.mode")
            switch mode {
            case .members: memberCards
            case .watch: watchGrid
            }
        }
        .accessibilityIdentifier("bridge.squadron.expanded")
        .task(id: seed.id) {
            guard fixedEscalations == nil, poller == nil, host.commandemPath != nil else { return }
            let path = host.commandemPath
            let p = SquadronExpandedPoller(project: seed.project, squadronID: seed.id) { args in
                await CommandemExec.capture(commandemPath: path, args, timeout: 30)
            }
            poller = p
            p.start()
        }
        .onDisappear { poller?.stop(); poller = nil }
    }

    private var strip: some View {
        let s = SquadronStrip.make(squadron, escalations: escalations)
        return VStack(alignment: .leading, spacing: 2) {
            Text(s.progress).font(.system(size: 12, weight: .medium))
            ForEach(Array(s.currentTasks.enumerated()), id: \.offset) { _, t in
                Text(t).font(.system(size: 11)).foregroundStyle(appearance.secondary).lineLimit(1)
            }
            if s.escalations.isEmpty {
                Text("No open Admiral escalations for this squadron")
                    .font(.system(size: 11)).foregroundStyle(appearance.secondary)
            } else {
                ForEach(Array(s.escalations.enumerated()), id: \.offset) { _, e in
                    Label(e, systemImage: "exclamationmark.triangle.fill")
                        .font(.system(size: 11)).foregroundStyle(appearance.dash(.needsYou)).lineLimit(1)
                }
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("bridge.squadron.strip")
    }

    // Cards are bounded by `cardCap`; the activity canvas below stays one Canvas.
    static let cardCap = 12

    private var memberCards: some View {
        let shown = Array(members.prefix(Self.cardCap))
        return VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(shown) { m in
                SquadronMemberCardView(member: m, project: squadron.project, now: now,
                                       watched: watched.contains(m.id),
                                       toggleWatch: { toggleWatch(m.id) })
            }
            if members.count > shown.count {
                Text("+\(members.count - shown.count) more members. Run `commandem squadron show` for the rest.")
                    .font(.caption).foregroundStyle(appearance.secondary)
            }
        }
    }

    private func toggleWatch(_ id: String) {
        if let i = watched.firstIndex(of: id) { watched.remove(at: i) }
        else if watched.count < SquadronWatchLayout.maxTiles { watched.append(id) }
        else { host.flash("Watch mode shows up to \(SquadronWatchLayout.maxTiles) chats at once.") }
    }

    private var watchGrid: some View {
        let picked = watched.isEmpty
            ? SquadronWatchLayout.capped(members.filter { Self.address(of: $0) != nil })
            : members.filter { watched.contains($0.id) }
        return SquadronWatchGrid(members: SquadronWatchLayout.capped(picked), project: squadron.project)
    }

    static func address(of m: SquadronMemberJSON) -> String? {
        [m.chat_address, m.session_id].compactMap { $0 }.first { !$0.isEmpty }
    }
}

/// One member card. Static facts come from the Go-built card model; the chat
/// state and tail come from the one leaf view that observes the chat.
struct SquadronMemberCardView: View {
    let member: SquadronMemberJSON
    let project: String
    let now: Date
    let watched: Bool
    let toggleWatch: () -> Void
    @Environment(\.overviewAppearance) private var appearance
    @Environment(\.squadronExpandedHost) private var host
    @ObservedObject private var directory = AgentProfileDirectory.shared
    @State private var chatOpen = false
    @State private var noteOpen = false
    @State private var note = ""

    var body: some View {
        let card = SquadronMemberCard.make(member: member, profile: directory.row(for: member.id), now: now)
        let profile = directory.row(for: member.id)
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: Space.sm) {
                AgentAvatarView(seed: member.id, picture: profile?.picture, role: member.role,
                                ring: profile?.ringState ?? .idle, size: 36)
                VStack(alignment: .leading, spacing: 1) {
                    HStack(spacing: 6) {
                        Text(card.name).font(.system(size: 13, weight: .semibold))
                        Text(card.statusWord).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                    }
                    Text([card.agentLine, card.role].filter { !$0.isEmpty }.joined(separator: " \u{00B7} "))
                        .font(.system(size: 11)).foregroundStyle(appearance.secondary)
                    Text(card.task).font(.system(size: 12)).lineLimit(2)
                }
                Spacer(minLength: 0)
            }
            // Workspace: one text block, selectable.
            if !card.workspaceLines.isEmpty || card.buildLine != nil {
                Text((card.workspaceLines + (card.buildLine.map { [$0] } ?? [])).joined(separator: "\n"))
                    .font(.system(size: 11, design: .monospaced)).foregroundStyle(appearance.secondary)
                    .textSelection(.enabled)
            }
            if let address = card.chatAddress {
                SquadronChatLeaf(address: address)
            }
            HStack(spacing: Space.sm) {
                if card.chatAddress != nil {
                    Button(chatOpen ? "Hide chat" : "Open chat") { chatOpen.toggle() }
                        .accessibilityIdentifier("bridge.squadron.member.chat")
                    Button(watched ? "Unwatch" : "Watch") { toggleWatch() }
                    Button("Send note") { noteOpen.toggle() }
                        .accessibilityIdentifier("bridge.squadron.member.note")
                }
                if let dir = card.workspaceDir {
                    Button("Open workspace") { openFileInVSCode(dir) { host.flash($0) } }
                        .accessibilityIdentifier("bridge.squadron.member.workspace")
                }
            }
            .buttonStyle(.link).font(.system(size: 11))
            if noteOpen, let address = card.chatAddress {
                HStack {
                    TextField("Note to \(card.name)", text: $note).textFieldStyle(.roundedBorder)
                    Button("Send") {
                        let action = SquadronMemberAction.sendNote(project: project, address: address, text: note)
                        guard let args = action.announceArguments, !note.trimmingCharacters(in: .whitespaces).isEmpty else { return }
                        let path = host.commandemPath, flash = host.flash
                        Task.detached {
                            let r = await CommandemExec.capture(commandemPath: path, args, timeout: 20)
                            await MainActor.run { flash(r.ok ? "Note sent" : "Could not send the note") }
                        }
                        note = ""; noteOpen = false
                    }
                }
            }
            if chatOpen, let address = card.chatAddress {
                SquadronChatTile(address: address, title: card.name, mode: .live, minHeight: 280)
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("bridge.squadron.member.\(member.id)")
    }
}

/// The card's chat state and last lines. The only place a card reads the chat's
/// streaming properties, so a token re-renders this leaf and nothing around it.
struct SquadronChatLeaf: View {
    let address: String
    @Environment(\.overviewAppearance) private var appearance
    @Environment(\.squadronChatResolver) private var resolver

    var body: some View {
        if let chat = resolver.resolve(address) {
            SquadronChatLeafBody(chat: chat)
        } else {
            Text("Chat: " + SquadronChatState.notOpen.label)
                .font(.system(size: 11)).foregroundStyle(appearance.secondary)
        }
    }
}

private struct SquadronChatLeafBody: View {
    let chat: CommandemChat
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        let state = SquadronChatState.from(busy: chat.busy, hasPendingApproval: chat.pendingConfirm != nil,
                                           lastError: chat.lastError)
        let tail = SquadronChatTail.lines(from: chat.messages.suffix(8).map { ($0.role, $0.text) })
        VStack(alignment: .leading, spacing: 1) {
            Text("Chat: " + state.label).font(.system(size: 11, weight: .medium))
            if !tail.isEmpty {
                Text(tail.joined(separator: "\n")).font(.system(size: 11)).foregroundStyle(appearance.secondary)
                    .lineLimit(SquadronChatTail.maxLines)
            }
        }
        .accessibilityElement(children: .combine)
    }
}

/// Watch mode: up to `SquadronWatchLayout.maxTiles` live chats in a grid that
/// follows the width (ceil(sqrt(N)) columns, bounded by what fits).
struct SquadronWatchGrid: View {
    let members: [SquadronMemberJSON]
    let project: String
    @Environment(\.overviewAppearance) private var appearance
    @State private var focused: Int? = nil

    var body: some View {
        if members.isEmpty {
            Text("No member has a chat to watch yet.").font(.caption).foregroundStyle(appearance.secondary)
        } else {
            let modes = SquadronWatchLayout.renderModes(count: members.count, focused: focused)
            SquadronWatchGridLayout(spacing: Space.sm) {
                ForEach(Array(members.enumerated()), id: \.element.id) { i, m in
                    SquadronChatTile(address: SquadronExpandedView.address(of: m) ?? "", title: m.id,
                                     mode: modes[i], minHeight: 240)
                        .onTapGesture { focused = i }
                }
            }
            .accessibilityIdentifier("bridge.squadron.watch")
        }
    }
}

/// Lays N tiles in `SquadronWatchLayout.columns` columns at the proposed width,
/// a fixed height per row. Being a Layout it reports its own height, so the
/// grid never clips when the width changes the column count.
struct SquadronWatchGridLayout: Layout {
    var spacing: CGFloat
    static let rowHeight: CGFloat = 260

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? 640
        let cols = SquadronWatchLayout.columns(count: subviews.count, width: width)
        let rows = SquadronWatchLayout.rows(count: subviews.count, columns: cols)
        return CGSize(width: width, height: CGFloat(rows) * Self.rowHeight + CGFloat(max(0, rows - 1)) * spacing)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let cols = SquadronWatchLayout.columns(count: subviews.count, width: bounds.width)
        let w = (bounds.width - CGFloat(cols - 1) * spacing) / CGFloat(cols)
        for (i, v) in subviews.enumerated() {
            let r = i / cols, c = i % cols
            v.place(at: CGPoint(x: bounds.minX + CGFloat(c) * (w + spacing),
                                y: bounds.minY + CGFloat(r) * (Self.rowHeight + spacing)),
                    anchor: .topLeading, proposal: ProposedViewSize(width: w, height: Self.rowHeight))
        }
    }
}

/// One watched chat: the main chat's transcript view over the member's live
/// chat, or a note when that chat is not open in this app. `throttled` shows a
/// capped tail refreshed at most every few seconds instead of streaming.
struct SquadronChatTile: View {
    let address: String
    let title: String
    let mode: SquadronTileRenderMode
    var minHeight: CGFloat = 240
    @Environment(\.overviewAppearance) private var appearance
    @Environment(\.squadronChatResolver) private var resolver

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.system(size: 11, weight: .semibold)).lineLimit(1)
            if let chat = resolver.resolve(address) {
                switch mode {
                case .live:
                    ChatTranscriptView(project: chat.registryProject, chat: chat,
                                       bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "Small",
                                       showAllHistory: false, expandedTools: [], findScrollTarget: nil,
                                       isResume: false, onShowAllHistory: {}, actions: ChatListDocView.noopActions)
                        .equatable()
                case .throttled:
                    SquadronThrottledTail(chat: chat)
                }
            } else {
                Spacer(minLength: 0)
                Text("This chat is not open in this app.").font(.caption).foregroundStyle(appearance.secondary)
                Spacer(minLength: 0)
            }
        }
        .padding(6)
        .frame(maxWidth: .infinity, minHeight: minHeight, maxHeight: .infinity, alignment: .topLeading)
        .overviewCardSurface()
        .accessibilityIdentifier("bridge.squadron.tile")
    }
}

/// The throttled tile body: a capped tail refreshed by a timer task. The read
/// happens in the task, outside body evaluation, so it never subscribes to the
/// chat's per-token changes.
private struct SquadronThrottledTail: View {
    let chat: CommandemChat
    @State private var lines: [String] = []
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        Text(lines.joined(separator: "\n"))
            .font(.system(size: 11)).foregroundStyle(appearance.secondary)
            .task {
                while !Task.isCancelled {
                    lines = SquadronChatTail.lines(from: chat.messages.suffix(8).map { ($0.role, $0.text) })
                    try? await Task.sleep(for: .seconds(SquadronWatchLayout.throttleInterval))
                }
            }
    }
}
