import SwiftUI

// The composer bar's two menu clusters, extracted from ChatPaneView extension
// properties into EQUATABLE child structs (the ChatTranscriptView boundary
// pattern; render-perf doctrine). As extension computed properties they were
// re-evaluated on EVERY pane body run -- i.e., every composer keystroke --
// rebuilding menu item lists whose AppKit popup adaptors + per-item AX label
// resolution are the measured popup term of the typing/switch lag (deep-pass
// baselines 2026-07-26: 37 updateNSView + 30 popup-adaptor frames per 12s of
// typing; the commandMenu label's own comment records the 99%-CPU storm class
// this machinery can reach). Behind .equatable(), a keystroke's == sees
// identical value inputs and SKIPS both subtrees entirely.
//
// == compares VALUE data only -- binding wrapped values, the pick, the value
// lists -- while the chat/model REFERENCES and action closures are excluded by
// design (the ChatMessageRow convention).
//
// CORRECTED 2026-08-03, by measurement. This header used to argue that chat.*
// flags were deliberately READ INSIDE the bodies, on the theory that
// @Observable would subscribe each cluster to "exactly what it reads" and a
// keystroke would re-render nothing. The reasoning was backwards for a Menu:
// reading a property SUBSCRIBES to it, so excluding `chat` from == did not
// protect anything -- it only hid the subscription from the == that was
// supposed to be the boundary. A live capture during a freeze settled it:
// main pinned in PlatformItemList.Item.accessibilityEffectiveText ->
// AXSwiftUIDescriptionForSymbolName -> uncached _CFBundleCopyLocalizedString,
// with render_storms.log showing ComposerCommandMenu at a SUSTAINED 190/s
// (locked to ChatPaneView's rate -- one invalidation source driving both).
// A Menu builds content eagerly, so every one of those evals re-resolved the
// AX label of every item.
//
// So the chat flags are now passed IN as a ComposerChatState value: the
// cluster subscribes to nothing, and == genuinely bounds it. The general rule
// this cost us three weeks to learn: on @Observable, an Equatable view that
// reads a tracked property in its body is NOT bounded by its ==.

/// The chat state this menu needs, captured as a VALUE by the owner.
///
/// This exists because the menu's `==` excluded `chat` while its body READ
/// `chat.connected/busy/sessionID/hasMessages/slashCommands` -- and on
/// `@Observable`, a body read IS a subscription, so `==` never protected it.
/// The menu re-evaluated on every one of those property changes, and a
/// SwiftUI `Menu` builds its content EAGERLY, which re-resolves the AX label
/// of every item: uncached CFBundle localized-string lookups, the cost every
/// freeze sample bottoms out in (a live capture on 2026-08-03 caught
/// `PlatformItemList.Item.accessibilityEffectiveText` ->
/// `AXSwiftUIDescriptionForSymbolName` -> `_CFBundleCopyLocalizedString`
/// pinning main, while the storm log showed this menu at a sustained 190/s).
///
/// Taking the state as a plain value means the menu subscribes to NOTHING:
/// the owner reads the properties (it already re-renders on them) and this
/// view rebuilds only when one of these fields actually changes.
struct ComposerChatState: Equatable {
    var connected = false
    var busy = false
    var hasSession = false
    var hasMessages = false
    var slashCommands: [String] = []

    init() {}
    @MainActor init(_ chat: CommandemChat) {
        connected = chat.connected
        busy = chat.busy
        hasSession = !(chat.sessionID ?? "").isEmpty
        hasMessages = chat.hasMessages
        // Sorted HERE, not in the menu body: the body ran at storm rate, so
        // the sort ran with it.
        slashCommands = chat.slashCommands.sorted()
    }
}

struct ComposerCommandMenu: View, Equatable {
    let project: String
    let chat: CommandemChat
    let state: ComposerChatState
    let model: CommandemModel
    @Binding var chatAgent: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    @Binding var switchOnFlag: Bool
    @Binding var flagFallbackModel: String
    @Binding var pick: SessionPick
    let models: [String]
    let efforts: [String]
    let attachImage: () -> Void
    let forkConversation: () -> Void
    let exportConversation: () -> Void

    static func == (a: Self, b: Self) -> Bool {
        a.project == b.project
            && a.state == b.state
            && a.chatAgent == b.chatAgent
            && a.chatModel == b.chatModel
            && a.chatEffort == b.chatEffort
            && a.switchOnFlag == b.switchOnFlag
            && a.flagFallbackModel == b.flagFallbackModel
            && a.pick == b.pick
            && a.models == b.models
            && a.efforts == b.efforts
    }

    /// A menu row that shows selection WITHOUT an SF Symbol.
    ///
    /// The obvious spelling -- Label(title, systemImage: "checkmark") -- costs
    /// more than it looks. Every symbol label makes SwiftUI resolve an
    /// ACCESSIBILITY DESCRIPTION for the symbol
    /// (AccessibilityImageLabel.SystemSymbolTextStorage ->
    /// AXSwiftUIDescriptionForSymbolName -> uncached
    /// _CFBundleCopyLocalizedString), and a Menu builds its content EAGERLY,
    /// so that lookup runs for every item on every evaluation. Measured at
    /// 99% CPU with 301 samples in accessibilityEffectiveText (2026-08-07) --
    /// the same class as the Pickers this replaced, just reached by a
    /// different route.
    ///
    /// A text checkmark carries the same meaning to both sighted users and
    /// VoiceOver (it is part of the item's text) with no symbol resolution.
    private func menuItemLabel(_ title: String, selected: Bool) -> Text {
        Text(selected ? "✓ \(title)" : "   \(title)")
    }

    var body: some View {
        let _ = RenderWatch.tick("ComposerCommandMenu")
        Menu {
            Section("Chat") {
                Button { attachImage() } label: { Text("Attach image…") }
                Button { pick = .fresh } label: { Text("New conversation") }
                // claude's /compact: condense the running conversation to free
                // context. Sends the slash command on the live session (same as
                // typing /compact); only when connected + idle.
                Button { chat.send("/compact") } label: {
                    Text("Compact conversation")
                }
                .disabled(!state.connected || state.busy)
                // Branch the current conversation into a new session, leaving
                // the original intact (claude --fork-session). Explore a
                // different direction without losing where you were.
                Button { forkConversation() } label: {
                    Text("Fork conversation")
                }
                .disabled(!state.hasSession || state.busy)
                // Save the whole transcript to Markdown (client-side -- the
                // messages are already in memory).
                Button { exportConversation() } label: {
                    Text("Export conversation…")
                }
                .disabled(!state.hasMessages)
                // Disconnect the claude proxy for this project. Niche -- the
                // session also tears down on window/app close -- so it lives
                // here rather than crowding the header. NOT the same as Stop
                // (which interrupts the current reply but keeps chatting); this
                // ends the session entirely.
                Button(role: .destructive) { chat.stop() } label: {
                    Text("End session")
                }
                .disabled(!state.connected)
            }
            // The live slash commands claude advertises (built-in + this
            // project's custom .claude/commands), in a submenu so the list
            // doesn't crowd the menu. Sends the command as a turn.
            if !state.slashCommands.isEmpty {
                Menu("Slash commands") {
                    ForEach(state.slashCommands, id: \.self) { cmd in
                        Button("/\(cmd)") { chat.send("/\(cmd)") }
                            .disabled(!state.connected || state.busy)
                    }
                }
            }
            // Buttons + a checkmark, NOT a Picker. A Picker inside a Menu is
            // an AppKitPopUpAdaptor, and a Menu builds its content EAGERLY --
            // so every eval of this view drove
            // AppKitPopUpAdaptor.updateNSView, whose uncached CFBundle
            // localized/AX-label lookups are the cost the freeze samples keep
            // bottoming out in (121 samples deep in a wedged layout pass,
            // 2026-08-07). The .equatable() boundary cannot prevent it: fresh
            // capturing closures defeat SwiftUI's skip, so `==` is not
            // reliably consulted. Buttons render as plain menu items with no
            // AppKit pop-up behind them. Same idiom ChatModePrefs already
            // uses for the tool-permission menu.
            Section("Agent") {
                ForEach(ChatAgentPrefs.all, id: \.self) { a in
                    Button { chatAgent = a } label: {
                        menuItemLabel(ChatAgentPrefs.label(a), selected: a == chatAgent)
                    }
                }
            }
            // Model / effort are claude-only (a claude model id is invalid for
            // codex/gemini, which use their own default), so hide them when a
            // non-claude agent is selected.
            if chatAgent == "claude" {
                Section("Model") {
                    ForEach(models, id: \.self) { m in
                        Button { chatModel = m } label: {
                            menuItemLabel(ChatModelPrefs.label(m), selected: m == chatModel)
                        }
                    }
                    Divider()
                    ForEach(efforts, id: \.self) { e in
                        Button { chatEffort = e } label: {
                            menuItemLabel("Effort: \(e)", selected: e == chatEffort)
                        }
                    }
                }
            }
            Section("When flagged") {
                Toggle("Switch model when flagged", isOn: $switchOnFlag)
                // "default" excluded: a flagged turn already ran on the
                // session's model, so falling back to "default" is a no-op.
                ForEach(models.filter { $0 != "default" }, id: \.self) { m in
                    Button { flagFallbackModel = m } label: {
                        menuItemLabel("Fallback: \(ChatModelPrefs.label(m))",
                                      selected: m == flagFallbackModel)
                    }
                }
            }
            Section("Project commands") {
                Button { CommandemDispatch.openCode(commandemPath: model.commandemPath, project: project) } label: {
                    Text("Open in VS Code")
                }
                Button { CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: project) } label: {
                    Text("Open in Terminal")
                }
                Button { CommandemDispatch.runJob(commandemPath: model.commandemPath, project: project) } label: {
                    Text("Run")
                }
                Button { CommandemDispatch.stopJob(commandemPath: model.commandemPath, project: project) } label: {
                    Text("Stop")
                }
                Button { CommandemDispatch.ack(commandemPath: model.commandemPath, project: project) } label: {
                    Text("Ack (mute attention)")
                }
                Button { CommandemDispatch.snooze(commandemPath: model.commandemPath, project: project, duration: "24h") } label: {
                    Text("Snooze 24h")
                }
            }
        } label: {
            // Match the + attach button's glyph + 26x26 hit area.
            //
            // DO NOT restyle this back to `.menuStyle(.button)` +
            // `.buttonStyle(HoverFillButtonStyle())` to chase hover-fill parity
            // with "+". That combination pegs the main thread at 99% CPU: a
            // custom ButtonStyle on a `.button`-styled Menu makes SwiftUI rebuild
            // the ENTIRE menu item list every layout pass, and because every item
            // here is a Label(systemImage:), each rebuild re-resolves every
            // symbol's localized accessibility description (AXSwiftUIDescription-
            // ForSymbolName -> CoreFoundation string-table lookups) -- a render
            // storm that froze the app (root-caused from a `sample` of the hang;
            // the top frames were AppKitPopUpAdaptor -> PlatformItemList.Item.-
            // update, bottoming out in the symbol AX lookups). `.menuStyle(-
            // .borderlessButton)` is the known-good style that never storms.
            // Consistency with the adjacent "+" is kept by leveling "+" DOWN to
            // `.buttonStyle(.plain)` (see attachButton) so both are plain
            // glyphs -- NOT by making this Menu masquerade as a filled button,
            // which is the pattern that stormed.
            Text("/")
                .font(ChatAppearancePrefs.chromeFont(15, weight: .medium))
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .foregroundStyle(.secondary)
        .help("Commands: chat actions + project commands (commandem CLI)")
        .accessibilityLabel("Command menu")
    }
}

// ComposerControlsCluster: the right-side cluster -- Mode, auto-continue, and
// the session menu. The session menu enumerates every session as an NSMenu
// item, so rebuilding it per keystroke multiplied item churn by the session
// count; behind == it rebuilds only when the sessions/pick/mode actually
// change (or when the chat flags it reads flip, via its own subscription).
struct ComposerControlsCluster: View, Equatable {
    let chat: CommandemChat
    @Binding var mode: String
    @Binding var pick: SessionPick
    let sessions: [CommandemSessions.SessionInfo]
    let sessionLabel: String

    static func == (a: Self, b: Self) -> Bool {
        a.mode == b.mode
            && a.pick == b.pick
            && sessionsMenuIdentity(a.sessions, b.sessions)
            && a.sessionLabel == b.sessionLabel
    }

    /// Compare only what changes the resume MENU's structure: membership,
    /// order, and titles -- never lastActivity/messages.
    ///
    /// Full SessionInfo equality made the STREAMING session's ticking message
    /// count a re-render of this cluster on every refresh, and this cluster
    /// holds the composer's Menus -- eager AppKit pop-ups whose rebuild
    /// re-resolves an accessibility label per item. That is the
    /// AppKitPopUpAdaptor chain in the 2026-08-12 04:49 idle-wedge sample
    /// (205 + 173 samples): the owner wasn't touching the app; the mounted
    /// chat was streaming, and every count tick rebuilt the pop-ups.
    ///
    /// Tradeoff, stated: the "N msgs" / date inside the CLOSED menu can go
    /// stale mid-stream; it refreshes when membership, order, a title, or the
    /// pick next changes. The trigger label -- the visible part -- is compared
    /// separately above and stays fresh.
    static func sessionsMenuIdentity(_ a: [CommandemSessions.SessionInfo],
                                     _ b: [CommandemSessions.SessionInfo]) -> Bool {
        a.count == b.count && zip(a, b).allSatisfy { $0.id == $1.id && $0.title == $1.title }
    }

    var body: some View {
        let _ = RenderWatch.tick("ComposerControlsCluster")
        HStack(spacing: 6) {
            ModeMenu(mode: $mode)
                .fixedSize()
            autoContinueToggle
            sessionMenu
        }
        .font(.caption)
        .controlSize(.small)
    }

    // Auto-continue toggle: when ON, the pane keeps the agent going after each
    // turn (bounded) without you sending every message -- the interactive-chat
    // analog of `commandem nudge --watch`. The number is the remaining turn
    // budget; sending a message refills it, and it stops on a question, an
    // approval prompt, or the cap.
    private var autoContinueToggle: some View {
        Button {
            chat.autoContinue.toggle()
        } label: {
            HStack(spacing: 3) {
                Image(systemName: chat.autoContinue ? "infinity.circle.fill" : "infinity")
                if chat.autoContinue { Text("\(chat.autoContinueRemaining)") }
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(chat.autoContinue ? Color.accentColor : .secondary)
        .fixedSize()
        .help(chat.autoContinue
            ? "Auto-continue ON: the agent keeps going after each turn (\(chat.autoContinueRemaining) left). Sending a message refills it; it stops on a question, an approval, or the cap."
            : "Auto-continue: keep the agent going after each turn without sending every message (bounded by a turn cap).")
    }

    /// How many sessions the composer's resume menu lists.
    ///
    /// A SwiftUI Menu builds its content EAGERLY, and every item costs an
    /// uncached accessibility-label resolution -- the AppKitPopUpAdaptor ->
    /// PlatformItemList.Item.accessibilityEffectiveText -> Text.resolve chain
    /// that this app has been bitten by before (the tray-menu Picker rebuild).
    /// This project had 82 session files, so opening or updating the composer
    /// built 82 items and resolved 82 AX labels, which is the 2026-08-11 freeze
    /// the owner hit by clicking @latest: a 5.5s wedge reported views=none,
    /// because none of that work is a view body eval.
    ///
    /// The cap is on the MENU only. Older sessions stay reachable in the
    /// History tab, which lists and resumes them, so this bounds a hot render
    /// path without removing a way to reach anything.
    static let menuSessionCap = 15

    // DEFERRED, not a SwiftUI Menu -- and this is the load-bearing choice.
    // This cluster lives inside the streaming chat pane, whose subtree updates
    // many times a second mid-stream; an eager Menu materialized its 15 items
    // (with per-item AX label resolution) on every one of those updates, which
    // the soak A/B isolated as THE wedge variable (roadmap composition: 15
    // items FAIL, 0 items PASS, everything else identical). While closed this
    // is one NSButton; the item list is built fresh at click time, so it is
    // also never stale.
    private var sessionMenu: some View {
        DeferredMenu(symbolName: "bubble.left.and.bubble.right",
                     accessibilityLabel: "Session: \(sessionLabel)") {
            var items: [DeferredMenu.Item] = [
                .init(title: "New conversation") { pick = .fresh }
            ]
            if !sessions.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Resume a session", isHeader: true))
                for s in sessions.prefix(Self.menuSessionCap) {
                    items.append(.init(
                        title: "\(s.displayTitle)  ·  \(s.lastActivity.prefix(16))  ·  \(s.messages) msgs",
                        checked: pick == .resume(s.id)) { pick = .resume(s.id) })
                }
                if sessions.count > Self.menuSessionCap {
                    items.append(.separator)
                    items.append(.init(title:
                        "\(sessions.count - Self.menuSessionCap) older sessions -- open the History tab"))
                }
            }
            return items
        }
        .fixedSize()
        .help("Session: \(sessionLabel)")
    }
}
