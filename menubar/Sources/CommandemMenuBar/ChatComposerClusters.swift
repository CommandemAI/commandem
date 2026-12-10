import SwiftUI
import AppKit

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
    // The model claude resolved for the session, so the menu can show what
    // "Default" actually is. Empty until the session lands.
    var sessionModel = ""
    var capabilities: [String]?
    var capabilityProvider: String?
    var negotiatedImages: Bool?

    func supports(_ action: String, agent: String) -> Bool {
        if action == "images", capabilityProvider == agent {
            if let negotiatedImages { return negotiatedImages }
            if CommandemChat.negotiatesImages(agent) { return true }
        }
        if capabilityProvider == agent, let capabilities { return capabilities.contains(action) }
        return agent.isEmpty || agent == "claude"
    }

    init() {}
    @MainActor init(_ chat: CommandemChat) {
        capabilities = chat.adapterCapabilities
        capabilityProvider = chat.capabilityProvider
        negotiatedImages = chat.negotiatedImages
        connected = chat.connected
        busy = chat.busy
        hasSession = !(chat.sessionID ?? "").isEmpty
        hasMessages = chat.hasMessages
        // Sorted HERE, not in the menu body: the body ran at storm rate, so
        // the sort ran with it.
        slashCommands = chat.slashCommands.sorted()
        sessionModel = chat.sessionModel
    }
}

struct ComposerCommandMenu: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let project: String
    let chat: CommandemChat
    let state: ComposerChatState
    let model: CommandemModel
    @Binding var chatAgent: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    var agentAccount: String = "default"
    @Binding var switchOnFlag: Bool
    @Binding var flagFallbackModel: String
    @Binding var pick: SessionPick
    let models: [String]
    let efforts: [String]
    let attachImage: () -> Void
    let forkConversation: () -> Void
    let exportConversation: () -> Void
    var mode: Binding<String> = .constant("default")
    var sessions: [CommandemSessions.SessionInfo] = []
    @State private var showPermissions = false
    @State private var showProviderAccount = false
    @State private var showSessionInfo = false

    static func == (a: Self, b: Self) -> Bool {
        a.project == b.project
            && a.state == b.state
            && a.chatAgent == b.chatAgent
            && a.chatModel == b.chatModel
            && a.chatEffort == b.chatEffort
            && a.agentAccount == b.agentAccount
            && a.switchOnFlag == b.switchOnFlag
            && a.flagFallbackModel == b.flagFallbackModel
            && a.pick == b.pick
            && a.models == b.models
            && a.efforts == b.efforts
            && a.mode.wrappedValue == b.mode.wrappedValue
            && ComposerControlsCluster.sessionsMenuIdentity(a.sessions, b.sessions)
    }

    /// Group the slash commands claude advertises into labelled buckets.
    ///
    /// A flat sorted dump of every command claude advertises is the menu's
    /// worst offender (dozens of entries, no structure). This is a PURE
    /// transform of the live `slashCommands` list -- no hardcoded assumption
    /// about which commands exist, since claude's set varies by version and
    /// project:
    ///
    ///   - A namespaced command ("project:foo", "mcp__server__tool") groups
    ///     under its leading namespace (the text before the first ':' or the
    ///     "__" separator) -- so "project:build"/"project:test" land together.
    ///   - Everything else falls into a single "General" bucket.
    ///
    /// Buckets sort alphabetically by name, commands sort within each bucket,
    /// and "General" is pinned FIRST (the plain built-ins a user reaches for
    /// most). A short list with no namespaces returns one "General" bucket, so
    /// the caller can flatten it rather than nest a pointless submenu.
    static func groupSlashCommands(_ names: [String]) -> [(group: String, commands: [String])] {
        var buckets: [String: [String]] = [:]
        for name in names {
            let ns: String
            if let r = name.range(of: "__"), r.lowerBound != name.startIndex {
                ns = String(name[name.startIndex..<r.lowerBound])
            } else if let i = name.firstIndex(of: ":"), i != name.startIndex {
                ns = String(name[name.startIndex..<i])
            } else {
                ns = "General"
            }
            buckets[ns, default: []].append(name)
        }
        return buckets
            .map { (group: $0.key, commands: $0.value.sorted()) }
            .sorted { a, b in
                // General first, then the namespaces alphabetically.
                if a.group == "General" { return b.group != "General" }
                if b.group == "General" { return false }
                return a.group.localizedCaseInsensitiveCompare(b.group) == .orderedAscending
            }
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
        let _ = RenderWatch.tick("ComposerCommandMenu", context: renderContext)
        // DEFERRED, not a SwiftUI Menu (2026-08-12 field wedge, build 1114).
        // The Buttons-not-Picker conversion below in history removed the
        // SYMBOL-resolution cost, but the Menu itself remained an eager
        // AppKitPopUpAdaptor: living in the streaming composer's subtree, it
        // re-materialized all ~30 items -- each with an uncached per-item
        // accessibility-TEXT resolve -- on every hot update. The 16:46Z hang
        // sample put 163 main-thread samples in that updateNSView chain (the
        // second of two pop-up branches; ModeMenu was the first). While
        // closed this is ONE NSButton; the item list (sections, checkmarks,
        // the slash-command submenu, disabled states) is built fresh at
        // click time, so it is also never stale. The old label doctrine
        // (never .menuStyle(.button) + custom ButtonStyle) is preserved by
        // construction: there is no SwiftUI Menu label to restyle at all.
        //
        // A first-class slash trigger; attachment keeps its separate + action.
        DeferredMenu(glyph: "/", accessibilityLabel: "Chat commands",
                     tint: .secondaryLabelColor) {
            menuItems()
        }
        .frame(width: 26, height: 26)
        // Loaded OFF the render path: the menu is built at click time on main,
        // so shelling the CLI there would block it. The section simply does not
        // appear until the catalog lands (first open of a fresh launch).
        .task { VerbCatalog.shared.loadIfNeeded(commandemPath: model.commandemPath) }
        .help("Chat commands, effort and session info")
        .accessibilityLabel("Chat commands")
        .popover(isPresented: $showSessionInfo, arrowEdge: .bottom) {
            ChatHeaderTelemetry(chat: chat, expandedSession: true)
                .padding(12).frame(width: 330)
        }
        .sheet(isPresented: $showPermissions) { SharedPermissionsView(commandemPath: model.commandemPath) }
        .sheet(isPresented: $showProviderAccount) {
            ProviderAccountView(provider: chatAgent, account: agentAccount,
                                model: model, projects: model.projects.map(\.name),
                                commandemPath: model.commandemPath)
        }
    }

    /// Built when the deferred command menu opens, so it always reflects the
    /// latest inherited settings without subscribing the streaming composer to
    /// UserDefaults. Project beats Profile beats the app default.
    func promptQualityItems() -> [DeferredMenu.Item] {
        let projectOverride = ChatPromptQualityPrefs.projectOverride(project)
        let profileOverride = ChatPromptQualityPrefs.profileOverride(
            agent: chatAgent, account: agentAccount)
        let global = ChatPromptQualityPrefs.global()
        let inheritedProfile = profileOverride ?? global
        let effective = projectOverride ?? inheritedProfile
        let profileLabel = "\(ChatAgentPrefs.label(chatAgent)) / \(agentAccount)"

        return [
            .init(title: "Effective: \(effective ? "On" : "Off")", disabled: true) {},
            .separator,
            .init(title: "This project", isHeader: true),
            .init(title: "Use Profile setting (\(inheritedProfile ? "On" : "Off"))",
                  checked: projectOverride == nil) {
                ChatPromptQualityPrefs.setProject(nil, project: project)
            },
            .init(title: "On", checked: projectOverride == true) {
                ChatPromptQualityPrefs.setProject(true, project: project)
            },
            .init(title: "Off", checked: projectOverride == false) {
                ChatPromptQualityPrefs.setProject(false, project: project)
            },
            .separator,
            .init(title: "Profile: \(profileLabel)", isHeader: true),
            .init(title: "Use app default (\(global ? "On" : "Off"))",
                  checked: profileOverride == nil) {
                ChatPromptQualityPrefs.setProfile(nil, agent: chatAgent, account: agentAccount)
            },
            .init(title: "On", checked: profileOverride == true) {
                ChatPromptQualityPrefs.setProfile(true, agent: chatAgent, account: agentAccount)
            },
            .init(title: "Off", checked: profileOverride == false) {
                ChatPromptQualityPrefs.setProfile(false, agent: chatAgent, account: agentAccount)
            },
        ]
    }

    /// One submenu per CLI group, each entry drafting its command line.
    /// Empty until the catalog loads, which collapses the section rather than
    /// showing a stub.

    func menuItems() -> [DeferredMenu.Item] {
            // Sections are ordered by how often a chat user reaches for them:
            // conversation actions first, then the slash-command palette, then
            // the agent/model configuration, and finally the CLI project
            // commands. Each section carries its own header + a separator so
            // the menu scans as distinct blocks, never one flat list.

            // 1. CONVERSATION -- the everyday actions on the current chat.
            var items: [DeferredMenu.Item] = [
                .init(title: "Conversation", isHeader: true),
                .init(title: "New conversation") { pick = .fresh },
                // claude's /compact: condense the running conversation to free
                // context. Allowed mid-turn -- claude auto-queues a stdin message
                // sent during a turn as the NEXT turn (reference_claude_midturn_
                // stdin_autoqueue), so it need not be greyed while busy.
                .init(title: state.supports("compact", agent: chatAgent) ? "Compact conversation" : "Compaction unavailable for this agent",
                      disabled: !state.connected || !state.supports("compact", agent: chatAgent)) { chat.send("/compact", authorship: .ownerRelayed) },
                // Branch into a new session, leaving the original intact
                // (claude --fork-session).
                .init(title: state.supports("fork", agent: chatAgent) ? "Fork conversation" : "Fork unavailable for this agent",
                      disabled: !state.hasSession || state.busy || !state.supports("fork", agent: chatAgent)) { forkConversation() },
                .init(title: "Export conversation…",
                      disabled: !state.hasMessages) { exportConversation() },
                // Drafts /code-review (never sends; cloud-billed ultra forms are refused).
                .init(title: ReviewAction.menuTitle) { ReviewAction.open(project: project) },
                // End the session entirely (not Stop, which interrupts one
                // reply but keeps chatting).
                .init(title: "End session",
                      disabled: !state.connected) { chat.stop() },
            ]

            items.append(.init(title: "Resume", submenu: sessions.filter { ($0.provider ?? "claude") == chatAgent }.flatMap { session in
                SessionPickerOwnership.menuItems(title: session.title ?? session.id, sessionID: session.id,
                    excluding: chat.registryPreferenceKey, go: { SessionPickerOwnership.go(to: $0, model: model) }) {
                        pick = session.resumePick
                    }
            }))
            items.append(.init(title: "Auto-continue", checked: chat.autoContinue) { chat.autoContinue.toggle() })
            items.append(.init(title: "Auto-continue settings", submenu: [
                .init(title: "Nudge after idle for", submenu: [60.0, 120.0, 180.0, 300.0, 600.0, 900.0, 1800.0].map { seconds in
                    .init(title: "\(Int(seconds / 60)) min", checked: chat.autoContinueDelaySec == seconds) {
                        TestPrefsOverride.defaults.set(seconds, forKey: CommandemChat.autoContinueDelayKey)
                    }
                }),
                .init(title: "Maximum nudges", submenu: [10, 25, 50, 100].map { count in
                    .init(title: "\(count)", checked: chat.autoContinueCap == count) {
                        TestPrefsOverride.defaults.set(count, forKey: "commandem.chat.autoContinueCap")
                    }
                }),
                .init(title: "Reset nudge count", disabled: !chat.autoContinue) { chat.refillAutoContinue() },
                .init(title: "Edit continuation message…") { chat.showContinueEditor = true },
                .init(title: "Enable for new chats", checked: ChatAutoContinuePrefs.defaultOn) {
                    ChatAutoContinuePrefs.setDefaultOn(!ChatAutoContinuePrefs.defaultOn)
                },
                .init(title: "Save as default") { chat.saveAutoContinueAsDefault() },
            ]))
            items.append(ChatLimitResumeTabMenu.item(chat: chat))
            let conversationItems = items.filter { !$0.isHeader }
            items = [
                .init(title: state.supports("images", agent: chatAgent) ? "Attach image…"
                        : (state.negotiatedImages == false ? "Images declined by this agent" : "Images unavailable for this agent"),
                      disabled: !state.supports("images", agent: chatAgent)) { attachImage() },
            ]

            // 2. SLASH COMMANDS -- the live palette claude advertises. Grouped
            // by namespace (see groupSlashCommands) so a long list reads as
            // labelled buckets, not an alphabetical dump. A short un-namespaced
            // list is a single "General" bucket, which we flatten so the user
            // isn't sent through a pointless submenu-of-one.
            if !state.slashCommands.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Slash commands", isHeader: true))
                let groups = Self.groupSlashCommands(state.slashCommands)
                // A closure (not a local func) so it inherits the view body's
                // @MainActor isolation -- chat.send is main-actor-isolated.
                // Not greyed while busy: a slash command sent mid-turn is
                // auto-queued by claude as the next turn (reference_claude_midturn_
                // stdin_autoqueue), so requiring an idle session was needlessly
                // restrictive -- the reported "claude commands greyed out during
                // active sessions". Only a dead session (!connected) disables them.
                let cmdItem: (String) -> DeferredMenu.Item = { cmd in
                    .init(title: "/\(cmd)",
                          disabled: !state.connected) { chat.send("/\(cmd)", authorship: .ownerRelayed) }
                }
                if groups.count == 1 {
                    // One bucket: nest the whole list in a single submenu so the
                    // top level stays compact.
                    items.append(.init(title: "All commands",
                                       submenu: groups[0].commands.map(cmdItem)))
                } else {
                    // Many buckets: one submenu per namespace, labelled + counted.
                    for g in groups {
                        items.append(.init(title: "\(g.group) (\(g.commands.count))",
                                           submenu: g.commands.map(cmdItem)))
                    }
                }
            }

            let contextItems = items
            items = []

            // 3. AGENT -- which engine drives this chat (claude/codex/gemini).
            items.append(.separator)
            items.append(.init(title: "Agent", isHeader: true))
            items.append(contentsOf: AgentPickerMenu.items(preferencesRaw: nil, selected: chatAgent) { chatAgent = $0 })

            if chatAgent != "claude" {
                items.append(.separator)
                items.append(.init(title: "\(ChatAgentPrefs.label(chatAgent)) model", isHeader: true))
                for m in ChatProviderModels.models(for: chatAgent, selected: chatModel) {
                    items.append(.init(title: ChatProviderModels.label(m, agent: chatAgent),
                                       checked: m == chatModel) { chatModel = m })
                }
            }

            // 4. MODEL & EFFORT -- claude-only (a claude model id is invalid
            // for codex/gemini, which use their own default). Model, effort,
            // and the flagged-fallback behaviour all configure the same choice,
            // so they live in one section separated by hairlines.
            if chatAgent == "claude" {
                items.append(.separator)
                items.append(.init(title: "Model", isHeader: true))
                // What claude actually RESOLVED this session to -- so "Default"
                // isn't a mystery (which exact version am I on?). Disabled info.
                if !state.sessionModel.isEmpty {
                    items.append(.init(title: "Running on: \(state.sessionModel)",
                                       disabled: true) {})
                }
                for m in models {
                    items.append(.init(title: ChatModelPrefs.label(m),
                                       checked: m == chatModel) { chatModel = m })
                }
                // When a turn is flagged, optionally fall back to a heavier
                // model. Kept beside model/effort (it configures the same
                // choice) but under its own hairline + label.
                items.append(.separator)
                items.append(.init(title: "Switch model when flagged",
                                   checked: switchOnFlag) { switchOnFlag.toggle() })
                // "default" excluded: a flagged turn already ran on the
                // session's model, so falling back to "default" is a no-op.
                for m in models.filter({ $0 != "default" }) {
                    items.append(.init(title: "Fallback: \(ChatModelPrefs.label(m))",
                                       checked: m == flagFallbackModel) { flagFallbackModel = m })
                }
            }

            items.append(.separator)
            items.append(.init(title: "Show thinking updates", checked: ChatAppearancePrefs.showThinking) {
                TestPrefsOverride.defaults.set(!ChatAppearancePrefs.showThinking, forKey: ChatAppearancePrefs.showThinkingKey)
            })
            if AgentAccountProfiles.supports(chatAgent) || chatAgent == "antigravity" {
                items.append(.separator)
                items.append(.init(title: "Account & sign-in…") { showProviderAccount = true })
            }
            let modelItems = items
            var permissionItems = ChatModePrefs.modes(for: chatAgent).map { value in
                if let reason = ChatModePrefs.unavailableReason(for: value, agent: chatAgent) {
                    return DeferredMenu.Item(title: reason, disabled: true)
                }
                return DeferredMenu.Item(title: "\(ChatModePrefs.providerLabel(value, agent: chatAgent)) (\(ChatModePrefs.providerDescription(value, agent: chatAgent)))",
                                  checked: value == ChatModePrefs.effective(mode.wrappedValue, agent: chatAgent)) { mode.wrappedValue = value }
            }
            if let notice = ProviderPermissionDisclosure.menuNotice(
                agent: chatAgent, mode: mode.wrappedValue) {
                permissionItems.insert(.separator, at: 0)
                permissionItems.insert(.init(title: notice, disabled: true) {}, at: 0)
            }
            permissionItems.append(.separator)
            if state.supports("approvals", agent: chatAgent) {
                permissionItems.append(.init(title: "Shared permissions…") { showPermissions = true })
            } else {
                permissionItems.append(.init(title: "Shared approvals unavailable for this connection", disabled: true) {})
            }
            items = [
                .init(title: "Model & reasoning", submenu: modelItems),
                .init(title: "Permissions", submenu: permissionItems),
                .init(title: "Prompt review", submenu: promptQualityItems()),
                .init(title: "Conversation", submenu: conversationItems),
                .init(title: "Tools & context", submenu: contextItems),
            ]

            // 4b. PROMPT SNIPPETS -- reusable prompt fragments. Unlike a slash
            // command (SENT to claude) these INSERT into the draft for the user
            // to edit before sending (the prompt-era equivalent of VS Code
            // snippets). {project} is filled at insert. Manage in Settings.
            let snippets = PromptSnippetStore.load()
            if !snippets.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Prompt snippets", submenu: snippets.map { s in
                    .init(title: s.title) { chat.pendingDraft = s.rendered(project: project) }
                }))
            }

            // 5. COMMANDEM COMMANDS -- the commandem CLI dispatch verbs. Unlike
            // the claude slash commands (which need a live session and grey out
            // without one), these run the commandem CLI directly, so they are
            // ALWAYS USABLE regardless of connection state. Nested under one
            // "Commandem" subtree with labelled sub-buckets so the top level
            // stays compact and the categories read as a tree (owner ask).
            let cp = model.commandemPath
            items.append(.separator)
            items.append(.init(title: "Commandem commands", submenu: [
                .init(title: "Open", submenu: [
                    .init(title: "Open in VS Code") { CommandemDispatch.openCode(commandemPath: cp, project: project) },
                    .init(title: "Open in Terminal") { CommandemDispatch.openTerminal(commandemPath: cp, project: project) },
                    .init(title: "Open in \(ChatAgentPrefs.label(chatAgent))") {
                        let originPrivacyMode = CommandemDispatchPrivacy.capture(
                            project: project, registryPreferenceKey: chat.registryPreferenceKey)
                        CommandemDispatch.open(commandemPath: cp, project: project, agent: chatAgent,
                                               privacyMode: originPrivacyMode)
                    },
                ]),
                .init(title: "Run", submenu: [
                    .init(title: "Run (run_command)") {
                        let originPrivacyMode = CommandemDispatchPrivacy.capture(
                            project: project, registryPreferenceKey: chat.registryPreferenceKey)
                        CommandemDispatch.runJob(commandemPath: cp, project: project,
                                                 privacyMode: originPrivacyMode)
                    },
                    .init(title: "Stop") { CommandemDispatch.stopJob(commandemPath: cp, project: project) },
                ]),
                .init(title: "Attention", submenu: [
                    .init(title: "Ack (mute)") { CommandemDispatch.ack(commandemPath: cp, project: project) },
                    .init(title: "Ack clear") { CommandemDispatch.ackClear(commandemPath: cp, project: project) },
                    .init(title: "Snooze \(SnoozePrefs.label(for: SnoozePrefs.defaultDuration))") { CommandemDispatch.snooze(commandemPath: cp, project: project, duration: SnoozePrefs.defaultDuration) },
                    .init(title: "Snooze clear") { CommandemDispatch.snoozeClear(commandemPath: cp, project: project) },
                ]),
            ] + allVerbItems(project: project)))

            // 5b. THE WHOLE TREE lives under the same subtree, one submenu per
            // CLI group. The four buckets above stay because they DISPATCH
            // directly (fire-and-forget, no arguments to decide); everything
            // else DRAFTS an editable command line into the composer instead.
            //
            // That split is deliberate. The tree contains verbs that deploy,
            // kill runs, serve a network surface and start unattended agents,
            // and most verbs need arguments a menu cannot guess -- so a
            // one-click execute would be both dangerous and usually wrong.
            // Drafting reuses the app's existing hand-off (chat.pendingDraft,
            // the roadmap and review-card path) and leaves the decision with
            // the user.

            // 6. MY ACTIONS -- the SAME user-defined custom commands as the
            // cmd-K palette (UserDefaults "commandem.customCommands": name +
            // commandem ARGV, {project} substitution), surfaced in chat too
            // (phase 331). Runs `commandem <argv>`; never a raw shell line.
            let customRaw = TestPrefsOverride.defaults.stringArray(forKey: "commandem.customCommands") ?? []
            let customs: [(String, [String])] = customRaw.compactMap { entry in
                let p = entry.components(separatedBy: "\u{1}")
                guard p.count == 2, !p[0].isEmpty, !p[1].isEmpty else { return nil }
                return (p[0], p[1].split(separator: " ").map(String.init))
            }
            if !customs.isEmpty {
                items.append(.init(title: "My actions", submenu: customs.map { name, args in
                    .init(title: "\u{2041} \(name)") {
                        let a = args.map { $0 == "{project}" ? project : $0 }
                        let path = model.commandemPath
                        let originPrivacyMode = CommandemDispatchPrivacy.capture(
                            project: project, registryPreferenceKey: chat.registryPreferenceKey)
                        Task {
                            _ = await CommandemDispatch.chatAction(commandemPath: path, arguments: a,
                                                                   privacyMode: originPrivacyMode)
                        }
                    }
                }))
            }
            let configuration: [DeferredMenu.Item] = [
                .init(title: "Session info…") { showSessionInfo = true }, .separator
            ]
            return configuration + items
    }
    private func allVerbItems(project: String) -> [DeferredMenu.Item] {
        let groups = VerbCatalog.shared.grouped
        guard !groups.isEmpty else { return [] }
        var out: [DeferredMenu.Item] = [.separator,
                                        .init(title: "All commands (drafts into composer)", isHeader: true)]
        for g in groups {
            out.append(.init(title: "\(g.title) (\(g.verbs.count))", submenu: g.verbs.map { v in
                // The short description rides along as the item's own text so
                // the tree is browsable by someone who does not already know
                // the verb -- the point of listing all of it.
                .init(title: v.name) {
                    chat.pendingDraft = VerbCatalog.draft(for: v, project: project)
                }
            }))
        }
        return out
    }
}

// ComposerControlsCluster: the right-side cluster -- Mode, auto-continue, and
// the session menu. The session menu enumerates every session as an NSMenu
// item, so rebuilding it per keystroke multiplied item churn by the session
// count; behind == it rebuilds only when the sessions/pick/mode actually
// change (or when the chat flags it reads flip, via its own subscription).
struct ComposerControlsCluster: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let chat: CommandemChat
    // A reference to the shared model, used only to raise the Settings super-pane
    // via model.pendingWindowCommand (the codebase's existing one-shot signal) from
    // the auto-continue menu's "Open settings". A singleton reference, so it is
    // deliberately excluded from == (identity is always equal).
    let model: CommandemModel
    @Binding var mode: String
    @Binding var pick: SessionPick
    let sessions: [CommandemSessions.SessionInfo]
    let sessionLabel: String
    var chatAgent: String = "claude"
    /// Opens the History view for this pane (the session-list icon's History
    /// entry). A closure, so it is excluded from == like `model`.
    var onOpenHistory: (() -> Void)? = nil
    /// Composer redesign narrow-width collapse: a smaller truncation cap on
    /// the merged mode pill's label at a narrow strip width.
    var compact: Bool = false

    static func == (a: Self, b: Self) -> Bool {
        a.mode == b.mode
            && a.chatAgent == b.chatAgent
            && a.pick == b.pick
            && sessionsMenuIdentity(a.sessions, b.sessions)
            && a.sessionLabel == b.sessionLabel
            && a.compact == b.compact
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
        a.count == b.count && zip(a, b).allSatisfy { $0.id == $1.id && $0.provider == $1.provider && $0.title == $1.title }
    }

    // Coordinator review (2026-10-20, clutter-budget item): the merged mode
    // + auto-continue pill this body used to render on its own moved INTO
    // ComposerProviderPill's menu (agent/model/effort/mode/auto-continue
    // are all "how this turn executes," one control). `modeAndAutoContinuePill`
    // and `autoContinueItems` stay as reusable, independently-tested static
    // logic (ComposerProviderPill.menuItems() calls `autoContinueItems`
    // directly); this cluster's body renders the session pill for every pick.
    var body: some View {
        let _ = RenderWatch.tick("ComposerControlsCluster", context: renderContext)
        HStack(spacing: 6) {
            // Owner reversed the hide-on-default rule (2026-11-10): every
            // provider and pick must expose the current ID in one click.
            sessionMenu
        }
        .font(.caption)
        .controlSize(.small)
    }

    /// Pure label combinator, unit-tested: the mode's own name, plus
    /// " · loop" only while auto-continue is armed.
    static func combinedModeLabel(modeLabel: String, autoContinueOn: Bool) -> String {
        autoContinueOn ? "\(modeLabel) · loop" : modeLabel
    }

    /// Auto-continue's full control surface as `DeferredMenu.Item`s -- the
    /// AppKit-menu twin of the old SwiftUI `autoContinueMenu`
    /// (`.contextMenu`), rebuilt here because the merged pill is now ONE
    /// `DeferredMenu`, which only ever takes `DeferredMenu.Item`s. Not a
    /// shared extraction of `ComposerCommandMenu`'s OWN "/"-menu copy of
    /// these same items (deliberately duplicated rather than refactored,
    /// to avoid touching that already-hot, already-tested menu body under
    /// this mission's time budget) -- both read the SAME `chat.autoContinue*`
    /// state, so they can never disagree.
    static func autoContinueItems(chat: CommandemChat, model: CommandemModel?) -> [DeferredMenu.Item] {
        [
            .init(title: "Auto-continue", checked: chat.autoContinue) { chat.autoContinue.toggle() },
            .init(title: "Auto-continue settings", submenu: [
                .init(title: "Nudge after idle for", submenu: [60.0, 120.0, 180.0, 300.0, 600.0, 900.0, 1800.0].map { seconds in
                    .init(title: "\(Int(seconds / 60)) min", checked: chat.autoContinueDelaySec == seconds) {
                        TestPrefsOverride.defaults.set(seconds, forKey: CommandemChat.autoContinueDelayKey)
                    }
                }),
                .init(title: "Maximum nudges", submenu: [10, 25, 50, 100].map { count in
                    .init(title: "\(count)", checked: chat.autoContinueCap == count) {
                        TestPrefsOverride.defaults.set(count, forKey: "commandem.chat.autoContinueCap")
                    }
                }),
                .init(title: "Reset nudge count", disabled: !chat.autoContinue) { chat.refillAutoContinue() },
                .init(title: "Edit continuation message…") { chat.showContinueEditor = true },
                .init(title: "Enable for new chats", checked: ChatAutoContinuePrefs.defaultOn) {
                    ChatAutoContinuePrefs.setDefaultOn(!ChatAutoContinuePrefs.defaultOn)
                },
                .init(title: "Save as default") { chat.saveAutoContinueAsDefault() },
                .init(title: "More auto-continue settings…", disabled: model == nil) { model?.openSettings(.agents) },
            ]),
            ChatLimitResumeTabMenu.item(chat: chat),
        ]
    }

    // The full auto-continue control surface, built lazily when the button is
    // right-clicked. Everything the user asked to reach here: retries, the delay
    // between attempts, refill, the new-chat default, save-as-default, and the
    // Settings link.
    @ViewBuilder private var autoContinueMenu: some View {
        // Plain-language header so the menu explains itself -- auto-continue is not
        // obvious, and "attempts/budget" jargon confused the point (owner feedback).
        Section("Nudges a chat that's gone quiet to keep going") {
            // How long the session must sit idle before it gets one nudge.
            Menu("Nudge after idle for") {
                ForEach([60.0, 120.0, 180.0, 300.0, 600.0, 900.0, 1800.0], id: \.self) { s in
                    Button {
                        TestPrefsOverride.defaults.set(s, forKey: CommandemChat.autoContinueDelayKey)
                    } label: { menuCheck(Self.delayLabel(s), selected: abs(chat.autoContinueDelaySec - s) < 0.01) }
                }
            }
            // How many nudges before it gives up on its own.
            Menu("Give up after (nudges)") {
                ForEach([10, 25, 50, 100], id: \.self) { n in
                    Button {
                        TestPrefsOverride.defaults.set(n, forKey: "commandem.chat.autoContinueCap")
                    } label: { menuCheck("\(n) nudges", selected: chat.autoContinueCap == n) }
                }
            }
            Button("Reset the nudge count") { chat.refillAutoContinue() }
                .disabled(!chat.autoContinue)
        }
        Divider()
        // Global default: arm auto-continue on every newly-opened chat the user
        // hasn't explicitly toggled (owner request). A per-project on/off wins.
        Button {
            ChatAutoContinuePrefs.setDefaultOn(!ChatAutoContinuePrefs.defaultOn)
        } label: {
            menuCheck("Turn on automatically for new chats", selected: ChatAutoContinuePrefs.defaultOn)
        }
        // Snapshot THIS chat's on/off + budget + delay as the default for new chats.
        Button("Save these settings as the default") { chat.saveAutoContinueAsDefault() }
        Divider()
        // Edit the MESSAGE sent each auto-continue turn, scoped This chat / All
        // chats (the editor sheet is presented by the chat pane).
        Button("Edit the message it sends itself\u{2026}") { chat.showContinueEditor = true }
        Button("More auto-continue settings\u{2026}") {
            // Select the tab that holds the Auto-continue section, then raise the
            // Settings super-pane via the existing one-shot signal the window
            // already observes (.onChange(model.pendingWindowCommand) -> "settings").
            // Reusing it avoids adding a modifier to CommandemWindow's body, which
            // is already at the Swift type-checker's complexity ceiling.
            model.openSettings(.agents)
        }
    }

    /// Human label for the between-turns wait: sub-minute as seconds, else minutes.
    static func delayLabel(_ s: Double) -> String {
        if s < 60 {
            return s == s.rounded() ? String(format: "%.0f sec", s) : String(format: "%.1f sec", s)
        }
        let m = s / 60
        return m == m.rounded() ? String(format: "%.0f min", m) : String(format: "%.1f min", m)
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
                     accessibilityLabel: "Session: \(sessionLabel)",
                     contextItems: {
                         [.init(title: "Chat Settings…") {
                             model.openSettings(.chat)
                         }]
                     }) {
            var items: [DeferredMenu.Item] = []
            // The live session id, copyable (owner, 2026-10-08: the session
            // menu is where the id belongs, not trailing text in the header).
            // Read at click time, so it is never a stale capture.
            if let sid = chat.sessionID, !sid.isEmpty {
                items.append(.init(title: "Current session \(sid.prefix(8))", isHeader: true))
                items.append(.init(title: "Copy session ID") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(sid, forType: .string)
                })
                items.append(.separator)
            }
            items.append(.init(title: "New conversation") { pick = .fresh })
            if !sessions.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Resume a session", isHeader: true))
                for s in sessions.prefix(Self.menuSessionCap) {
                    items += SessionPickerOwnership.menuItems(
                        title: "\(s.displayTitle)  ·  \(s.lastActivity.prefix(16))  ·  \(s.messageCountLabel)",
                        sessionID: s.id, excluding: chat.registryPreferenceKey, checked: pick == s.resumePick,
                        go: { SessionPickerOwnership.go(to: $0, model: model) }) { pick = s.resumePick }
                }
                if sessions.count > Self.menuSessionCap {
                    items.append(.separator)
                    items.append(.init(title:
                        "\(sessions.count - Self.menuSessionCap) older sessions -- open the History tab"))
                }
            }
            if let onOpenHistory {
                items.append(.separator)
                items.append(.init(title: "History…") { onOpenHistory() })
            }
            return items
        }
        .fixedSize()
        .help("Session: \(sessionLabel). Right-click for Chat Settings.")
    }
}
