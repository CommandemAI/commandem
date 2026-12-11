import AppKit
import SwiftUI
import UniformTypeIdentifiers

private struct SettingsAgentSetupTarget: Identifiable {
    let id = UUID()
    let identity: AgentSetupIdentity
}

// Harness-only native endpoint. A request belongs to its exact attached
// window; another Settings presentation cannot claim a broadcast request.
private struct SettingsLiveAgentSetupReceiver: NSViewRepresentable {
    let onRequest: () -> Void

    func makeNSView(context: Context) -> SettingsLiveAgentSetupNSView {
        let view = SettingsLiveAgentSetupNSView(frame: .zero)
        view.onRequest = onRequest
        return view
    }

    func updateNSView(_ view: SettingsLiveAgentSetupNSView, context: Context) {
        view.onRequest = onRequest
    }

    static func dismantleNSView(_ view: SettingsLiveAgentSetupNSView, coordinator: ()) {
        view.retire()
    }
}

private final class SettingsLiveAgentSetupNSView: NSView {
    var onRequest: (() -> Void)?

    override init(frame: NSRect) {
        super.init(frame: frame)
        setAccessibilityElement(false)
        NotificationCenter.default.addObserver(self, selector: #selector(receive(_:)),
            name: LiveSnapshot.agentSetupRequest, object: nil)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }

    deinit { NotificationCenter.default.removeObserver(self) }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    @objc private func receive(_ notification: Notification) {
        guard Thread.isMainThread, LiveSnapshot.enabled,
              let target = notification.object as? NSWindow,
              let window, target === window else { return }
        onRequest?()
    }

    func retire() {
        NotificationCenter.default.removeObserver(self)
        onRequest = nil
    }
}

/// The same production control is rendered by the Chat settings form and its
/// focused visual check. No window-level AppStorage observer is needed: panes
/// read this choice at the next last-tab action.
struct ChatTabFallbackSetting: View {
    @AppStorage(ChatTabFallbackPrefs.key) private var rawMode = ChatTabFallbackPrefs.defaultMode

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Picker("Last chat tab fallback", selection: Binding(
                get: { (ChatTabFallbackPrefs.Mode(rawValue: rawMode) ?? .roadmap).rawValue },
                set: { rawMode = $0 })) {
                ForEach(ChatTabFallbackPrefs.Mode.allCases, id: \.rawValue) { mode in
                    Text(mode.label).tag(mode.rawValue)
                }
            }
            .pickerStyle(.segmented)
            Text("When a pane's last chat tab moves or closes, show the project Overview or stay on Chat. Closing a sole tab keeps its conversation; moving it leaves a fresh chat.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Stable destinations shared by Settings' sidebar and contextual links in
/// the rest of the app. Keeping the IDs here prevents a button from silently
/// landing on a stale tab after Settings is reorganized.
enum SettingsSection: String, CaseIterable {
    case agents
    case loadouts = "work-modes"
    case security
    case chat = "chat-defaults"
    case audio
    case notifications
    case appearance
    case layout
    case projects
    case mobile
    case keyboard
    case system

    var title: String {
        switch self {
        case .chat: "Chat"
        case .audio: "Audio"
        case .notifications: "Notifications"
        case .mobile: "Mobile"
        case .agents: "Profiles"
        case .loadouts: "Loadouts"
        case .security: "Security"
        case .appearance: "Appearance"
        case .layout: "Layout"
        case .projects: "Projects"
        case .keyboard: "Input"
        case .system: "System"
        }
    }

    var icon: String {
        switch self {
        case .chat: "bubble.left.and.bubble.right"
        case .audio: "speaker.wave.2"
        case .notifications: "bell.badge"
        case .mobile: "iphone"
        case .agents: "person.crop.circle"
        case .loadouts: "slider.horizontal.3"
        case .security: "shield.lefthalf.filled"
        case .appearance: "paintbrush"
        case .layout: "rectangle.split.3x1"
        case .projects: "folder"
        case .keyboard: "keyboard"
        case .system: "gearshape"
        }
    }
}

/// The small, stable set of configuration surfaces that deserve one-click
/// access from the window toolbar, macOS menu bar, and tray. Profiles and
/// Loadouts open their full editors directly; Security and All Settings open
/// the durable Settings destinations rather than inventing another editor.
enum ConfigurationDestination: String, CaseIterable {
    case profiles
    case loadouts
    case security
    case allSettings = "all-settings"

    var title: String {
        switch self {
        case .profiles: "Profiles"
        case .loadouts: "Loadouts"
        case .security: "Security"
        case .allSettings: "All Settings"
        }
    }

    var windowCommand: String { "configure:" + rawValue }
}

@MainActor
extension CommandemModel {
    /// Select the destination before raising Settings so both an already-
    /// mounted super-pane and a newly-created Settings scene show the intended
    /// section on their first frame.
    func openSettings(_ section: SettingsSection) {
        TestPrefsOverride.defaults.set(section.rawValue, forKey: "commandem.settingsTab")
        pendingWindowCommand = "settings"
    }

    func openConfiguration(_ destination: ConfigurationDestination) {
        pendingWindowCommand = destination.windowCommand
    }
}

// SettingsWindowView is the REAL Settings surface (a Settings scene: app menu
// "Settings…", Cmd-comma, the window-toolbar gear, and the palette all land
// here). It surfaces the highest-traffic preferences as a normal macOS
// settings form -- previously these lived only as a submenu of the TRAY
// dropdown, which made "change the default model" a two-click hunt behind the
// menu-bar icon. The tray submenu remains as a convenience mirror; both read
// the same @AppStorage keys, so there is no drift surface.
struct SettingsWindowView: View {
#if DEBUG
    var testDriverRawAttachment: AppTestDriverRawAttachment? = nil
#endif
    @State private var showPolicyEditor = false
    @State private var showDirectivesEditor = false
    @State private var showAgentModelManager = false
    @State private var agentSetupTarget: SettingsAgentSetupTarget?
    @State private var showLoadouts = false
    // Grok Build remains experimental. Chat uses the watched Default mode
    // with --approve; this section keeps its separate native sign-in route.
    // Named account profiles and a discovered model catalog remain unavailable.
    @State private var showGrokSetup = false
    static let grokSupportSummary = "Chat with Default mode and approval cards; no Plan or Accept edits mode. Pick a model from the list Grok reports, keep named accounts, and resume saved conversations. Sign in natively; Commandem can only say sign-in is not verified."
    // A plain (non-observed) reference: Settings only needs the resolved
    // commandem path to shell `prefs --json`; it must not re-render on the
    // stream's ticks.
    let model: CommandemModel
    // The manager outlives the conditional Input section. Production uses the
    // app-lifetime instance; snapshots and hosted controls supply private state.
    @StateObject private var gestureBindings: GestureBindingSettingsModel
    // Stable ownership without draft subscriptions on this large Settings body.
    @State private var appearanceText: SettingsAppearanceTextPersistence
    // The catalog owns a physical read across conditional Audio presentations;
    // each mounted section owns only its own live subscription.
    let speechVoiceCatalog: SpeechVoiceCatalog

    @MainActor
    init(model: CommandemModel, gestureBindings: GestureBindingSettingsModel? = nil,
         speechVoiceCatalog: SpeechVoiceCatalog? = nil) {
        self.model = model
        _gestureBindings = StateObject(wrappedValue: gestureBindings ?? .shared)
        _appearanceText = State(initialValue: SettingsAppearanceTextPersistence())
        // Resolve the snapshot boundary on every presentation. An already
        // initialized live singleton must never bypass snapshot no-load mode.
        self.speechVoiceCatalog = speechVoiceCatalog ?? .defaultForPresentation()
    }

    // The local button and DEBUG controller seam share this exact action.
    private func presentSettingsFileEditor() { showFileEditor = true }

#if DEBUG
    private var rawFileEditorPresented: Binding<Bool> {
        if let attachment = testDriverRawAttachment {
            let installed = $showFileEditor
            return Binding(get: { installed.wrappedValue }, set: { requested in
                attachment.bindingRequested(requested)
                installed.wrappedValue = requested
            })
        }
        return $showFileEditor
    }
    private func rawFileEditorDismissed() {
        testDriverRawAttachment?.sheetDismissed()
    }
    private func rawFileEditor() -> SettingsFileEditor {
        if let attachment = testDriverRawAttachment {
            var editor = SettingsFileEditor(commandemPath: model.commandemPath,
                                            environment: attachment.environment)
            editor.testDriverRawAttachment = attachment
            return editor
        }
        return SettingsFileEditor(commandemPath: model.commandemPath)
    }
#endif

    private func presentAgentSetup() {
        let agent = ChatAgentPrefs.all.contains(defaultAgent) ? defaultAgent : "claude"
        agentSetupTarget = SettingsAgentSetupTarget(identity: AgentSetupIdentity(
            provider: agent, profile: AgentAccountPrefs.global(agent: agent),
            commandemPath: model.commandemPath, scopeKey: "settings",
            generation: 0, ownerID: "settings"))
    }

    @AppStorage(ChatAgentPrefs.defaultKey) private var defaultAgent = "claude"
    @AppStorage(AgentModelPreferences.key) private var agentModelCatalog = ""
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(StatusPalette.styleKey) private var statusStyle = StatusPalette.style.rawValue
    @AppStorage(ControlDensityPrefs.key) private var controlDensity = ControlDensityPrefs.defaultName
    @AppStorage("commandem.chatAllowElevated") private var allowElevated = false
    // Hard-floor override arm: with a live gate, EVERY floor command (ssh, scp,
    // cloud CLIs, publishers, git history rewrite) PROMPTS for a per-call
    // Allow/Deny instead of being walled. Seeds COMMANDEM_CHAT_ALLOW_OVERRIDE.
    @AppStorage("commandem.chatAllowOverride") private var allowOverride = false
    // Review & Merge asks before merging an agent branch unless the owner chose
    // "Don't ask again" in that dialog; this is where it is turned back on.
    @AppStorage(BranchMergePrefs.skipConfirmKey) private var skipBranchMergeConfirm = false
    // The Full-auto (bypassPermissions) autonomy contract. Redefines what
    // "Full auto" mode does when the agent reaches an outward/irreversible tool.
    @AppStorage(ChatAutonomyPrefs.key) private var chatAutonomy = ChatAutonomyPrefs.defaultTier
    // Read only so the posture row below refreshes when the default mode changes.
    @AppStorage(ChatModePrefs.defaultKey) private var storedDefaultChatMode = ""
    @AppStorage(PrivacyModePrefs.globalKey) private var privacyModeRaw = PrivacyMode.standard.rawValue
    // Chat appearance -- previously reachable ONLY from the tray submenu, so the
    // "convenience mirror" claim above had quietly become false. Mirrored here.
    @AppStorage(ChatAppearancePrefs.colorKey) private var bubbleColor = "Blue"
    @AppStorage(ChatBackgroundCatalog.key) private var chatBackground = "none"
    @AppStorage(ChatAppearancePrefs.designKey) private var chatFontDesign = "System"
    @AppStorage(TranscriptLookPrefs.familyKey) private var transcriptFamilyRaw = ""
    @AppStorage(TranscriptLookPrefs.lineSpacingKey) private var transcriptLineSpacingRaw = ""
    @AppStorage(TranscriptLookPrefs.wrapCodeKey) private var transcriptWrapCode = false
    @AppStorage(TranscriptLookPrefs.densityKey) private var transcriptDensityRaw = ""
    @AppStorage(TranscriptLookPrefs.colourKey) private var transcriptColourRaw = ""
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"
    @AppStorage(ChatAppearancePrefs.speedKey) private var chatAnimationSpeed = "Normal"
    @AppStorage(ChatAppearancePrefs.senderKey) private var chatShowSender = true
    @AppStorage("commandem.companionFullPane") private var companionFullPane = true
    @AppStorage(ChatAppearancePrefs.thinkingIconKey) private var thinkingIcon = ""
    @AppStorage(ChatAppearancePrefs.bubbleRadiusKey) private var bubbleRadius = 14.0
    @AppStorage(ChatAppearancePrefs.longUserStyleKey) private var longUserStyle = "block"
    @AppStorage(ChatAppearancePrefs.inlineActionsKey) private var inlineActions = false
    @AppStorage(ChatAppearancePrefs.foldStepsKey) private var foldSteps = true
    @AppStorage(ChatAppearancePrefs.showThinkingKey) private var chatShowThinking = true
    @AppStorage(ChatAppearancePrefs.stampKey) private var chatShowTimestamp = true
    @AppStorage(ChatAutoScrollPrefs.key) private var chatAutoScroll = ChatAutoScrollPrefs.defaultMode
    // Customizable flavor text (CustomMessages). Empty => the built-in defaults.
    @AppStorage(CustomMessages.thinkingWordsKey) private var thinkingWords = ""
    @AppStorage(CustomMessages.replyingLabelKey) private var replyingLabel = ""
    // Chat behavior (previously reachable only from the composer bar).
    // The fleet agent's display name (default "Admiral"). Product surface only:
    // substituted into chat + notification copy, never a model persona prompt,
    // never renames engine attribution. Two-way synced with settings.toml
    // `agent_name` (adopt at launch via PrefsSync; write-through on commit).
    @AppStorage(AgentIdentityPrefs.key) private var agentName = AgentIdentityPrefs.defaultName
    @AppStorage("commandem.chatModelNudge") private var modelNudge = true
    @AppStorage("commandem.chatSuggestions") private var chatSuggestions = true
    @AppStorage("commandem.chatSmartReplies") private var smartReplies = false
    // Graceful pause/resume across app quit and relaunch (mission
    // m-1066c30f, owner decisions 2026-09-25).
    @AppStorage(ChatLifecyclePrefs.pauseOnQuitKey)
    private var pauseOnQuitRaw = ChatLifecyclePrefs.PauseOnQuit.bounded.rawValue
    @AppStorage(ChatLifecyclePrefs.resumeUnsentKey)
    private var resumeUnsentRaw = ChatLifecyclePrefs.ResumeUnsent.autoResend.rawValue
    @AppStorage(ChatLifecyclePrefs.detachUnattendedKey)
    private var detachUnattendedOnQuit = true
    @AppStorage(ChatLifecyclePrefs.sendAtResetKey)
    private var sendAtReset = true
    @AppStorage(ChatLifecyclePrefs.modelLimitFallbackKey)
    private var modelLimitFallback = true
    @AppStorage(ChatLifecyclePrefs.autoSwitchAccountOnLimitKey)
    private var autoSwitchAccountOnLimit = true
    @AppStorage("commandem.switchModelOnFlag") private var switchOnFlag = false
    @AppStorage("commandem.flagFallbackModel") private var flagFallbackModel = "opus"
    @AppStorage(RelaunchResumePrefs.key) private var resumeInterruptedAfterRelaunch = true
    @AppStorage(AdmiralLaunchReport.bubblePreference) private var showAdmiralLaunchGreeting = true
    // Layout (mirrors the sidebar/menu live controls -- same key, so no drift).
    @AppStorage("commandem.sidebarCollapsed") private var sidebarCollapsed = false
    @AppStorage("commandem.dualPaneDefault") private var dualPaneDefault = true
    // The Admiral panel's remembered size and dock side (also set from its header). A change here
    // is adopted by open panels and is where new windows start.
    @AppStorage(AdmiralPanelPrefs.lastSizeKey) private var admiralPanelSizeRaw = AdmiralPanelSize.strip.rawValue
    @AppStorage(AdmiralPanelPrefs.lastSideKey) private var admiralPanelSideRaw = AdmiralPanelSide.right.rawValue
    @AppStorage("commandem.simpleLayout") private var simpleLayout = false
    @AppStorage("commandem.defaultSecondPane") private var defaultSecondPane = SecondPanePreference.defaultMode
    @AppStorage("commandem.sidebarSingleClick") private var sidebarSingleClick = "open"
    // Default "sidebar-files": double-click turns the sidebar into the project's
    // file browser (owner request 2026-08-28). MUST match CommandemWindow.
    @AppStorage("commandem.sidebarDoubleClick") private var sidebarDoubleClick = "sidebar-files"
    @AppStorage(FileLinkOpen.prefKey) private var openFilesIn = "chat-tab"
    @AppStorage(FileLinkOpen.applicationPathKey) private var openFilesApplication = ""
    @AppStorage("commandem.paneSplitVertical") private var paneSplitVertical = false
    @AppStorage("commandem.tabBarIconsOnly") private var tabBarIconsOnly = false
    @AppStorage("commandem.chatTabIconsOnly") private var chatTabIconsOnly = false
    @AppStorage(ChatTabSearchSide.key) private var chatTabSearchSideRaw = ChatTabSearchSide.default.rawValue
    @AppStorage("commandem.tabIconSize") private var tabIconSizeRaw = "medium"
    @AppStorage(ThemePrefs.toolbarStyleKey) private var toolbarStyleRaw = ""
    @AppStorage("commandem.quitOnWindowClose") private var quitOnWindowClose = false
    @AppStorage("commandem.roadmapCompanionHidden") private var roadmapCompanionHidden = false
    // The per-project Roadmap pane's Missions/Campaigns tab (owner,
    // 2026-10-29): a project with no remembered choice (RoadmapTabPrefs'
    // per-project map lives in RoadmapView, not here) falls back to this.
    @AppStorage(RoadmapTabPrefs.defaultTabKey) private var roadmapDefaultTabRaw = RoadmapTab.missions.rawValue
    // File browsers show hidden + gitignored files by DEFAULT (power-dev
    // default: .env / dotfiles / ignored config visible). CommandemFiles +
    // SidebarFileBrowser read this same key.
    @AppStorage("commandem.files.showIgnored") private var showHiddenFiles = true
    @AppStorage("commandem.sidebarGroup") private var sidebarGroup = "status"
    @AppStorage("commandem.sidebarShowInfra") private var sidebarShowInfra = false
    @AppStorage("commandem.sortMode") private var sortMode = "name"
    // Pinned / hidden projects (user data, managed here; NOT reset by defaults).
    @AppStorage("commandem.pinnedProjects") private var pinnedRaw = ""
    @AppStorage("commandem.hiddenProjects") private var hiddenRaw = ""
    @State private var loginItemError: String?
    @State private var showKeys = false
    @State private var confirmReset = false
    @State private var showFileEditor = false
    @State private var showingImportFolder = false
    @State private var showingImportedArchive = false
    @State private var showingCursorReview = false
    @State private var desktopConnected = false
    @State private var desktopBusy = false
    @AppStorage("commandem.recipeRegistry") private var recipeRegistry = ""

    // Left-side section tabs: the sidebar SELECTS which section-group shows on
    // the right (a deterministic filter -- scrollTo-into-a-Form is flaky on
    // macOS, which is why the earlier jump version didn't work).
    // @AppStorage (not @State): persists your last section across opens AND is
    // externally settable, so the live-snapshot harness can drive it to verify
    // each tab actually filters (the class of bug that shipped unverified).
    @AppStorage("commandem.settingsTab") private var selectedTab = "agents"
    @AppStorage("commandem.trayIconSize") private var trayIconSize: Int = 20
    // Filter text (owner 2026-08-28: "no search when there's a lot of options").
    // Empty -> the selected sidebar tab; non-empty -> EVERY section whose title
    // or keyword set matches, across all tabs, so you can jump straight to an
    // option without knowing which tab it lives under.
    @State private var settingsSearch = ""

    private func showsTab(_ t: String) -> Bool {
        let q = settingsSearch.trimmingCharacters(in: .whitespaces).lowercased()
        if q.isEmpty { return selectedTab == t }
        return Self.matchesSection(t, query: q)
    }

    static func matchesSection(_ t: String, query: String) -> Bool {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return false }
        if let section = SettingsSection(rawValue: t),
           section.title.lowercased().contains(q) { return true }
        return (Self.searchKeywords[t] ?? []).contains { $0.contains(q) }
    }

    // Per-tab keywords so a search for an inner setting routes to its section.
    private static let searchKeywords: [String: [String]] = [
        "chat-defaults": ["chat", "conversation", "message", "render", "markdown", "suggestion",
                          "reply", "snippet", "prompt", "thinking words", "resume", "em",
                          "last tab", "last chat tab", "fallback", "roadmap"],
        "audio": ["audio", "voice", "microphone", "mic", "input", "dictation", "speech",
                  "playback", "text to speech", "tts", "read aloud", "auto read", "automatic",
                  "spoken conversation", "conversation", "siri", "volume", "rate"],
        "notifications": ["notification", "notifications", "alert", "alerts", "badge",
                          "dock", "menu bar", "banner", "sound", "silent", "priority",
                          "critical", "board", "message", "clear"],
        "mobile": ["mobile", "phone", "iphone", "ios", "device", "devices", "pair", "pairing",
                   "qr", "camera", "remote", "remote access", "connect", "revoke"],
        "agents": ["agent", "agents", "provider", "account", "accounts", "profile", "model",
                   "effort", "routing", "default", "fallback", "rate limit", "name", "identity",
                   "auto-continue", "unattended", "role"],
        "security": ["security", "policy", "permissions", "safety", "autonomy", "elevated",
                     "override", "power", "directive", "privacy", "secrets", "brief", "floor",
                     "guardrail", "approve", "approval", "hard floor"],
        "work-modes": ["work", "mode", "loadout", "loadouts", "mission", "profile", "persona", "focus", "context", "orchestrator",
                       "routing", "role", "account", "bundle", "plugin", "recipe", "mcp"],
        "appearance": ["appearance", "theme", "color", "accent", "dark", "light", "font",
                       "bubble", "background", "sender", "timestamp", "thinking icon", "animation",
                       "text size", "palette", "density", "colorblind", "control size",
                       "style", "preset", "vs code", "vscode", "compact", "flat",
                       "auto-scroll", "autoscroll", "scroll", "latest"],
        "layout": ["layout", "pane", "split", "sidebar", "tab", "icon", "double-click",
                   "double click", "single-click", "single click", "simple", "companion",
                   "roadmap", "files", "vertical", "overflow", "click",
                   "toolbar style", "glass", "glass capsule", "underline", "liquid glass",
                   "follow theme", "capsule", "compact"],
        "projects": ["project", "folder", "new", "parent", "directory", "scan"],
        "keyboard": ["keyboard", "shortcut", "palette", "command", "key", "hotkey",
                     "input", "gesture", "gestures", "binding", "bindings", "mouse", "trackpad"],
        "system": ["system", "settings", "file", "integration", "desktop", "mcp",
                   "statusline", "backup", "update", "diagnostics", "trace", "debug", "relaunch", "notification", "login", "tray", "quit", "close", "window"],
    ]

    /// Sidebar groups. Input and System moved under Advanced; their raw values
    /// (`keyboard`, `system`) are unchanged, so saved tabs and deep links hold.
    static let settingsGroups: [(title: String, sections: [SettingsSection])] = [
        ("Agents & Work", [.agents, .loadouts, .security, .chat, .audio]),
        ("Workspace", [.appearance, .layout, .projects]),
        ("App & Devices", [.notifications, .mobile]),
        ("Advanced", [.keyboard, .system]),
    ]

    var body: some View {
        let _ = RenderWatch.mark("settings:\(selectedTab)")
        return HStack(spacing: 0) {
            VStack(spacing: 0) {
                HStack(spacing: 4) {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary).font(.caption)
                    TextField("Search settings", text: $settingsSearch)
                        .textFieldStyle(.plain)
                        .accessibilityIdentifier("settings-search")
                    if !settingsSearch.isEmpty {
                        Button { settingsSearch = "" } label: {
                            Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                        }.buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 8).padding(.vertical, 6)
                Divider()
                List(selection: $selectedTab) {
                    ForEach(Self.settingsGroups, id: \.title) { group in
                        Section(group.title) {
                            ForEach(group.sections, id: \.rawValue) { section in
                                Label(section.title, systemImage: section.icon)
                                    .tag(section.rawValue)
                            }
                        }
                    }
                }
                .listStyle(.sidebar)
            }
            .frame(width: 190)
            Divider()
            Form {
            if showsTab("work-modes") { Section("Loadouts") {
                HStack {
                    VStack(alignment: .leading, spacing: 3) {
                        Text("Switch your whole task context")
                        Text("Bundle orchestration roles, agent/model/effort, account reference, permissions, chat behavior, appearance, audio, shortcuts, and preferred tools.")
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer()
                    Button("Manage Loadouts…") { showLoadouts = true }
                }
                Text("Account credentials remain in provider-owned accounts. Loadouts remember only the account name.")
                    .font(.caption).foregroundStyle(.secondary)
            } }
            if showsTab("agents") { Section("Agent identity") {
                HStack {
                    TextField("Agent name", text: $agentName,
                              prompt: Text(AgentIdentityPrefs.defaultName))
                        .onSubmit { syncAgentName() }
                    if agentName.trimmingCharacters(in: .whitespacesAndNewlines) != AgentIdentityPrefs.defaultName {
                        Button("Reset") {
                            agentName = AgentIdentityPrefs.defaultName
                            syncAgentName()
                        }
                    }
                }
                Text("The name your fleet orchestrator goes by across the app (chat, notifications). \"\(AgentIdentityPrefs.defaultName)\" commands the engines under it. This is a display name only; it never changes which model runs, and attribution like \"via \(ChatAgentPrefs.label(defaultAgent))\" stays honest.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            }
            if showsTab("agents") { Section("Profiles, agents & models") {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Manage providers and routing")
                        let agent = ChatAgentPrefs.all.contains(defaultAgent) ? defaultAgent : "claude"
                        let selectedModel = ChatModelPrefs.globalModel(for: agent)
                        Text("Default: \(ChatAgentPrefs.label(agent)) · \(ChatProviderModels.label(selectedModel, agent: agent, preferencesRaw: agentModelCatalog))")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Set up agent…") { presentAgentSetup() }
                    Button("Manage Accounts…") { showAgentModelManager = true }
                }
                Text("Add and sign into accounts, order or hide providers and models, and set global or per-project account, agent, model, effort, and tool defaults.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("agents") { Section("Grok") {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Grok Build")
                        Text(Self.grokSupportSummary)
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer()
                    Button("Sign in…") { showGrokSetup = true }
                        .accessibilityIdentifier("settings.agents.grok.sign-in")
                }
            }
            }
            if showsTab("agents") { Section("Routing behavior") {
                Toggle("Suggest a cheaper model for simple tasks", isOn: $modelNudge)
                Toggle("Fall back to another model when rate-limited", isOn: $switchOnFlag)
                Picker("Fallback model", selection: $flagFallbackModel) {
                    ForEach(ChatProviderModels.models(for: "claude", selected: flagFallbackModel,
                                                      preferencesRaw: agentModelCatalog), id: \.self) {
                        Text(ChatProviderModels.label($0, agent: "claude",
                                                      preferencesRaw: agentModelCatalog)).tag($0)
                    }
                }
                .disabled(!switchOnFlag)
            }
            }
            if showsTab("chat-defaults") { Section("Conversation behavior") {
                ChatTabFallbackSetting()
                Toggle("Show chat suggestion chips", isOn: $chatSuggestions)
                Toggle("Smart replies (on-device, per turn)", isOn: $smartReplies)
                Text("Generates tap-to-send replies after each turn using the on-device model. Off by default: it runs ~1-2s of neural-engine work per turn, which can stutter chat input.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                Picker("On quit, busy chats", selection: $pauseOnQuitRaw) {
                    Text("Wait up to 8s, then stop").tag(ChatLifecyclePrefs.PauseOnQuit.bounded.rawValue)
                    Text("Wait until the turn finishes").tag(ChatLifecyclePrefs.PauseOnQuit.drain.rawValue)
                    Text("Stop immediately").tag(ChatLifecyclePrefs.PauseOnQuit.never.rawValue)
                }
                Text(pauseOnQuitRaw == ChatLifecyclePrefs.PauseOnQuit.never.rawValue
                    ? "Quitting or relaunching kills every chat's process the instant you ask, even mid-turn -- the pre-mission behavior. The session's resume id still survives."
                    : (pauseOnQuitRaw == ChatLifecyclePrefs.PauseOnQuit.drain.rawValue
                        ? "Quitting or relaunching waits for EVERY busy chat's current turn to finish before the app actually exits, however long that takes."
                        : "Quitting or relaunching gives a busy chat up to 8 seconds to finish its current turn before stopping it like today. A turn that outlives the wait still stops; its session stays resumable."))
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                Picker("Unsent messages after relaunch", selection: $resumeUnsentRaw) {
                    Text("Send them automatically").tag(ChatLifecyclePrefs.ResumeUnsent.autoResend.rawValue)
                    Text("Ask me first").tag(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue)
                }
                Text(resumeUnsentRaw == ChatLifecyclePrefs.ResumeUnsent.chip.rawValue
                    ? "A message left mid-turn or held by a quota limit at quit shows as a tappable \u{201C}resume?\u{201D} banner once the chat is live again, instead of firing automatically."
                    : "A message left mid-turn or held by a quota limit at quit resends automatically once the chat's session is live again.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                ChatLimitResumeSettings(commandemPath: model.commandemPath)

                ChatCarryOverSettings(commandemPath: model.commandemPath)

                Picker("When a usage limit hits mid-chat", selection: $sendAtReset) {
                    Text("Wait, then send automatically").tag(true)
                    Text("Queue for me").tag(false)
                }
                Text(sendAtReset
                    ? "Messages sent during a limit are held and delivered automatically when the window resets -- across as many 5-hour windows as it takes. The hold banner can still change this for one episode."
                    : "Messages sent during a limit stay queued until you press Send after the reset.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                Toggle("Switch model automatically when one model's limit is reached", isOn: $modelLimitFallback)
                    .accessibilityHint("When a single model such as Fable is out of allowance, resend the turn once on the next model down.")
                Text(modelLimitFallback
                    ? "When one model hits its own limit, the same message is resent once on the next model down (Fable, Opus, Sonnet, Haiku) and the chat says so. Account-wide usage limits still hold your messages instead."
                    : "When one model hits its own limit, the chat shows a banner and you choose the model to retry on.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                Toggle("Switch accounts automatically when one hits its limit", isOn: $autoSwitchAccountOnLimit)
                    .accessibilityHint("When an account reaches its usage limit mid-chat and another account of the same provider has room, move the chat there and resend the interrupted message once.")
                Text(autoSwitchAccountOnLimit
                    ? "When an account hits its usage limit, the chat moves to another account of the same provider that has room, resends the interrupted message once, and says so. It never goes back, never uses an account you excluded, and stops after 3 switches. Unattended runs are not affected."
                    : "When an account hits its usage limit, the chat offers a switch to another account instead of making it.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)

                // Wired: RunnerDialog.startRunner reads this and starts the runner
                // detached (its own session), so it keeps going after a quit.
                Toggle("Keep the runner going after I quit", isOn: $detachUnattendedOnQuit)
                Text("When you start the runner from the app, it keeps working after you quit or relaunch Commandem.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            }
            if showsTab("security") { Section("Privacy") {
                Picker("Default privacy mode", selection: $privacyModeRaw) {
                    ForEach(PrivacyMode.allCases) { mode in
                        Label(mode.label, systemImage: mode.symbol).tag(mode.rawValue)
                    }
                }
                Text((PrivacyMode(rawValue: privacyModeRaw) ?? .standard).explanation)
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                PrivacyMessagesSettings(commandemPath: model.commandemPath,
                                        projects: model.projects.map(\.name))
                HStack {
                    Button("Account evidence…") { showAgentModelManager = true }
                    Button("Loadout presets…") { showLoadouts = true }
                    Spacer()
                    Label("\(ChatAgentPrefs.label("claude")) Incognito verified",
                          systemImage: "checkmark.shield")
                        .font(.caption).foregroundStyle(.green)
                }
                Text("Codex, Gemini, and other provider adapters remain unavailable for Incognito until their artifact inventory and purge behavior are verified. Unsupported starts are blocked, never downgraded silently. Privacy receipts retain decisions without prompt or response content.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            }
            if showsTab("security") { Section("Safety & permissions") {
                // Fleet policy: the editable never/ask-first/allowed rules the
                // Go core enforces on every agent run. The editor is a SHEET
                // (a pure view over `commandem policy --json` + add/rm).
                HStack {
                    Label("Agent policy", systemImage: "shield.lefthalf.filled")
                    Spacer()
                    Button("Edit policy…") { showPolicyEditor = true }
                }
                Text("Never / ask-first / allowed command rules, applied to every repo and agent. All tiers are editable -- including the shipped floor, via explicit lifts that are disclosed at every run start.")
                    .font(.caption).foregroundStyle(.secondary)

                Toggle("Ask before merging an agent branch",
                       isOn: Binding(get: { !skipBranchMergeConfirm }, set: { skipBranchMergeConfirm = !$0 }))
                Text("Review & Merge confirms each merge (a local git merge, never a push). Turn this off with \u{201C}Don't ask again\u{201D} in that dialog, or here.")
                    .font(.caption).foregroundStyle(.secondary)

                Toggle("Allow elevated tools (with per-tool approval)", isOn: $allowElevated)
                Text("In ASK-EACH mode: normally-blocked tools (git push, gh, curl, wget, WebFetch) PROMPT for your Allow/Deny instead of being silently denied. The rest of the deny wall stays blocked (editable via Agent policy above). Unattended agents are never affected.")
                    .font(.caption).foregroundStyle(.secondary)

                Toggle("Arm hard-floor overrides (prompt for ssh, cloud CLIs, publishers, history rewrite)", isOn: $allowOverride)
                Text("The strongest chat hatch: with the approval gate live, EVERY floor command, including the hard floor (ssh, scp, rsync, nc, aws/gcloud/az, npm/cargo/gem publish, git reset/rebase/filter), PROMPTS you Allow/Deny per call instead of being walled, and each approval is logged. Your standing \u{201C}never\u{201D} policy rules still win. UNATTENDED agents are never affected. Leave off unless you routinely run these from chat.")
                    .font(.caption).foregroundStyle(allowOverride ? .orange : .secondary)

                Picker("Custom auto behavior", selection: $chatAutonomy) {
                    Text("Standard · Block outward actions").tag("standard")
                    Text("Guarded · Ask before outward actions").tag("guarded")
                    Text("Guarded + web reads auto").tag("guarded-web")
                    Text("Custom auto · Nothing blocked").tag("full")
                }
                Text(autonomyBlurb(chatAutonomy))
                    .font(.caption).foregroundStyle(chatAutonomy == "full" ? .orange : .secondary)

                autonomyChoiceRow

                Toggle("Resume interrupted chats after relaunch", isOn: $resumeInterruptedAfterRelaunch)
                Text(resumeInterruptedAfterRelaunch
                    ? "When the app restarts during a reply, that chat gets one automatic note (\u{201C}Continue where you left off\u{201D}) after ten seconds, with an Undo. It is never sent under a usage hold, a privacy review or a pending approval, or after you send something yourself."
                    : "Chats cut off by a restart show a Continue button instead. Nothing is sent for you.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("appearance") { Section("Appearance") {
                Picker("Appearance", selection: $appearanceMode) {
                    ForEach(AppearanceMode.allCases, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Accent", selection: $accentName) {
                    ForEach(AccentChoice.allCases, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Status colors", selection: $statusStyle) {
                    ForEach(StatusPaletteStyle.allCases) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Control density", selection: $controlDensity) {
                    ForEach(ControlDensityPrefs.all, id: \.self) {
                        Text(ControlDensityPrefs.label($0)).tag($0)
                    }
                }
                Text("Size of buttons and clickable areas across the app. This is separate from the chat text size.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Picker("Menu bar icon", selection: $trayIconSize) {
                    Text("Small").tag(16)
                    Text("Medium").tag(18)
                    Text("Large").tag(20)
                    Text("Extra large").tag(22)
                }
                Text("Size of the mascot icon in the menu bar. The largest size is the tallest the menu bar can fit.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                ThemeSettingsSection(commandemPath: model.commandemPath, onKept: { model.refreshThemes() })
            }
            }
            if showsTab("appearance") { Section("Conversation appearance") {
                SettingsChatStyleDraftControls(icon: appearanceText.icon,
                    persistedValues: currentChatStyleValues, apply: appearanceText.apply)
                Toggle("Show sender name", isOn: $chatShowSender)
                Toggle("Show timestamps", isOn: $chatShowTimestamp)
                Picker("Auto-scroll to latest", selection: $chatAutoScroll) {
                    ForEach(ChatAutoScrollMode.allCases) { Text($0.title).tag($0) }
                }
                Text("Applies when new messages or updates arrive. Opening a conversation starts at the latest message; Latest and find still work in every mode.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Show thinking", isOn: $chatShowThinking)
                SettingsThinkingIconControl(controller: appearanceText.icon)
                HStack {
                    Text("Bubble corners")
                    Slider(value: $bubbleRadius, in: 0...24, step: 1)
                    Text(bubbleRadius <= 4 ? "Square" : (bubbleRadius >= 18 ? "Round" : "\(Int(bubbleRadius))"))
                        .font(.caption).foregroundStyle(.secondary)
                        .frame(width: 44, alignment: .trailing)
                        .monospacedDigit()
                }
                Text("Zero gives square corners. Applies to bubbles in the conversation; the flat style has no bubble fill.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Show actions under each message", isOn: $inlineActions)
                Text("Off: actions appear as a small bar when you hover a message (Copy, Reply, Edit\u{2026}). On: the old always-visible text row returns as well.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Condense steps into one line", isOn: $foldSteps)
                Text("On (default): runs of tool calls and thinking collapse to a single \u{201C}\u{2699} N steps\u{201D} line you can expand in place. Off: every step keeps its own row.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Text("Independent: turn either off and the other still shows. Consecutive messages from the same sender are already grouped under one header, so turning both off leaves a clean run of messages.")
                    .font(.caption).foregroundStyle(.secondary)
                Picker("Bubble color", selection: $bubbleColor) {
                    ForEach(ChatAppearancePrefs.bubbleColors, id: \.self) {
                        Text($0 == "None" ? "None (flat)" : $0).tag($0)
                    }
                }
                Picker("Long messages", selection: $longUserStyle) {
                    Text("Block").tag("block")
                    Text("Pills").tag("pills")
                    Text("Document").tag("document")
                }
                Picker("Background", selection: $chatBackground) {
                    ForEach(ChatBackgroundCatalog.all) { Text($0.name).tag($0.id) }
                }
                Picker("Font", selection: $chatFontDesign) {
                    ForEach(ChatAppearancePrefs.fontDesigns, id: \.self) { Text($0).tag($0) }
                }
                TranscriptFamilySettingsRow(familyRaw: $transcriptFamilyRaw, design: chatFontDesign)
                Picker("Line spacing", selection: Binding(
                    get: { (TranscriptLookPrefs.LineSpacing(rawValue: transcriptLineSpacingRaw) ?? .default).rawValue },
                    set: { transcriptLineSpacingRaw = $0 })) {
                    ForEach(TranscriptLookPrefs.LineSpacing.allCases, id: \.rawValue) {
                        Text($0.label + " (\(Int($0.points)) pt)").tag($0.rawValue)
                    }
                }
                Picker("Transcript density", selection: Binding(
                    get: { (TranscriptLookPrefs.Density(rawValue: transcriptDensityRaw) ?? .default).rawValue },
                    set: { transcriptDensityRaw = $0 })) {
                    ForEach(TranscriptLookPrefs.Density.allCases, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Color in chat", selection: Binding(
                    get: { ChatColourLevel.parse(transcriptColourRaw.isEmpty ? nil : transcriptColourRaw).rawValue },
                    set: { transcriptColourRaw = $0 })) {
                    ForEach(ChatColourLevel.selectable, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Text("Vivid is the default. Calm colors who is speaking, code and results. Balanced adds tool-family marks, diff colors, a sender rail and call-outs. Vivid adds status words, numbers and zebra tables. Text and accent colors are checked against the background in either appearance; bubble fills are not.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Wrap code in the conversation", isOn: $transcriptWrapCode)
                Text("Font family replaces the font design for message text; code stays monospaced. Transcript density spaces messages apart and is separate from the app-wide Control Density. Wrapping is display-only: copied and exported code is unchanged.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Picker("Text size", selection: $chatFontSize) {
                    ForEach(ChatAppearancePrefs.fontSizes, id: \.self) { Text($0 + "%").tag($0) }
                }
                Picker("Text animation", selection: $chatAnimationSpeed) {
                    ForEach(ChatAppearancePrefs.animationSpeeds, id: \.self) { Text($0).tag($0) }
                }
            }
            }
            if showsTab("chat-defaults") { Section("Prompt snippets") {
                PromptSnippetsSettingsSection()
            } }
            if showsTab("chat-defaults") { Section("Chat messages") {
                SettingsThinkingWordsControl(controller: appearanceText.thinkingWords)
                SettingsReplyingLabelControl(controller: appearanceText.replyingLabel)
            }
            }
            if showsTab("chat-defaults") { Section("Chat rendering") {
                // The default renderer. The toggle stays so a user can switch
                // back to the message-view transcript.
                Toggle("Render the transcript as a document",
                       isOn: Binding(
                        get: {
                            AppKitTranscriptView.storedPreference(TestPrefsOverride.defaults)
                                ?? AppKitTranscriptView.defaultEnabled
                        },
                        set: { TestPrefsOverride.defaults.set($0, forKey: AppKitTranscriptView.defaultsKey) }))
                Text("On by default. Draws the whole conversation as one text document instead of a stack of message views. Message views show the same Needs you pill and the same attention actions, Not for me and Should have flagged me. The turn hover bar stays on this document. Turn this off to use message views instead. Measured 229x cheaper to scroll on the same content, and the chat pane is where most freezes happen. Copy, Reply, Edit, Resend, Retry, tool expansion, open-file, share, show-earlier and find all work here. Conversation styles, bubble colors, corner radius and fonts apply to this document too. The rendering choice takes effect on the next launch; appearance changes apply without restarting.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("audio") { Section("Input & dictation") {
                DictationSettingsSection()
            }
            }
            if showsTab("audio") { Section("Speech playback") {
                SpeechPlaybackSettingsSection(catalog: speechVoiceCatalog)
            }
            }
            if showsTab("notifications") {
                NotificationSettingsSections {
                    model.notificationCenter.preferencesDidChange()
                }
            }
            if showsTab("layout") { Section("Layout") {
                Toggle("Full roadmap in the companion pane", isOn: $companionFullPane)
                Text("The full companion adds campaign rows, the health strip and the next-action banner. Turn this off for the compact glance, which draws less beside a busy chat.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Picker("Default roadmap tab", selection: Binding(
                    // A stored "overview" (the retired sub-tab) shows as Missions.
                    get: { (RoadmapTab(rawValue: roadmapDefaultTabRaw) ?? .missions).resolvedForRoadmap.rawValue },
                    set: { roadmapDefaultTabRaw = $0 })) {
                    ForEach(RoadmapTab.allCases) { tab in
                        Text(tab.label).tag(tab.rawValue)
                    }
                }
                Text("Which tab a project's full Roadmap pane opens to the first time -- a project you've already switched tabs in keeps its own remembered choice regardless of this default.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Picker("Project sidebar", selection: $sidebarCollapsed) {
                    Text("Current sidebar (names and status)").tag(false)
                    Text("Condensed sidebar (icons only)").tag(true)
                }
                Text("The current named project sidebar is the default. Condensed keeps the activity icons, project avatars, status dots, terminal state, and unread badges in a narrow rail. You can also switch between them with ⌘B or the sidebar button.")
                    .font(.caption).foregroundStyle(.secondary)

                // Custom sidebar-row template (Row status -> Custom template
                // in the sidebar options menu). Tokens substitute per row;
                // unknown tokens pass through literally so typos are visible.
                SettingsRowTemplateControl(controller: appearanceText.rowTemplate)
                Picker("Sidebar single-click", selection: $sidebarSingleClick) {
                    Text("Open project (keep last tab)").tag("open")
                    Text("Files in sidebar").tag("sidebar-files")
                    Text("Chat").tag("chat")
                    Text("Files tab").tag("files")
                    Text("Diff").tag("diff")
                    Text("Terminal").tag("shell")
                    Text("Actions").tag("actions")
                    Text("Roadmap").tag("roadmap")
                }
                Picker("Sidebar double-click", selection: $sidebarDoubleClick) {
                    Text("Open project (keep last tab)").tag("open")
                    Text("Files in sidebar").tag("sidebar-files")
                    Text("Chat").tag("chat")
                    Text("Files tab").tag("files")
                    Text("Diff").tag("diff")
                    Text("Terminal").tag("shell")
                    Text("Actions").tag("actions")
                    Text("Roadmap").tag("roadmap")
                }
                Text("What a click on a sidebar project opens. Keyboard switching (⌘[ / ⌘]) always keeps the last tab.")
                    .font(.caption).foregroundStyle(.secondary)

                Picker("Open file links in", selection: $openFilesIn) {
                    ForEach(FileLinkOpen.Destination.allCases, id: \.rawValue) { destination in
                        Text(destination.title).tag(destination.rawValue)
                    }
                }
                if openFilesIn == FileLinkOpen.Destination.application.rawValue {
                    HStack {
                        Text(FileLinkOpen.selectedApplicationName(path: openFilesApplication)
                             ?? "No application selected")
                            .foregroundStyle(openFilesApplication.isEmpty ? .secondary : .primary)
                        Spacer()
                        Button(openFilesApplication.isEmpty ? "Choose…" : "Change…") {
                            chooseFileApplication()
                        }
                    }
                }
                Text("Choose Commandem's text preview, Pathem preview or reveal, the macOS default, VS Code, or one specific application. Unsupported Commandem previews explain the fallback before opening the default application.")
                    .font(.caption).foregroundStyle(.secondary)
                LinkOpenDefaultsSettings()

                // SIMPLE LAYOUT (phase 169): the flattened detail area. Named
                // for what it DOES, with its stability purpose stated plainly
                // -- the owner is choosing it to stop freezing, and the app
                // should say so rather than dress it up as a preference.
                Toggle("Simple layout (single pane, no split)", isOn: $simpleLayout)
                Text("Shows one pane at a time instead of split and companion panes. Use this if the window freezes. Restart to apply everywhere.")
                    .font(.caption).foregroundStyle(.secondary)
                    .help("Setting the environment variable COMMANDEM_SIMPLE_LAYOUT=1 forces this on.")

                Picker("Admiral panel size", selection: Binding(
                    get: { AdmiralPanelSize.stored(admiralPanelSizeRaw) ?? .strip },
                    set: { admiralPanelSizeRaw = $0.rawValue
                           NotificationCenter.default.post(name: AdmiralPanelPrefs.defaultsChanged, object: nil) })) {
                    ForEach(AdmiralPanelSize.allCases, id: \.self) { Text($0.title).tag($0) }
                }
                Picker("Admiral panel side", selection: Binding(
                    get: { AdmiralPanelSide.stored(admiralPanelSideRaw) ?? .right },
                    set: { admiralPanelSideRaw = $0.rawValue
                           NotificationCenter.default.post(name: AdmiralPanelPrefs.defaultsChanged, object: nil) })) {
                    ForEach(AdmiralPanelSide.allCases, id: \.self) { Text($0 == .right ? "Right" : "Left").tag($0) }
                }
                Text("Where the Admiral panel opens and which edge it docks to. The Strip is the narrow side column, Pane takes about half the work area, Whole area fills it and keeps the sidebar. Choosing in the panel header remembers it too.")
                    .font(.caption).foregroundStyle(.secondary)
                AdmiralStepsPageSizeSettingsRow()
                Toggle("Open in dual-pane by default", isOn: $dualPaneDefault)
                    .disabled(simpleLayout)
                Picker("Default second pane", selection: $defaultSecondPane) {
                    Text("Project (full tabs)").tag("project")
                    Text("Roadmap (no tabs)").tag("roadmap")
                    Text("Diff (review)").tag("diff")
                    Text("None").tag("none")
                }
                Text("What the right pane shows by default. \"Roadmap\" is the tab-less roadmap companion; \"Project\" gives a full detail view WITH its own Chat/Code/…/Messages tab strip (switchable independently of the left pane).")
                    .font(.caption).foregroundStyle(.secondary)
                .disabled(!dualPaneDefault)
                Toggle("Split panes vertically", isOn: $paneSplitVertical)
                Picker("Toolbar style", selection: $toolbarStyleRaw) {
                    ForEach(ToolbarStylePrefOption.allCases) { Text($0.label).tag($0.rawValue) }
                }
                Text("How the chat-tab strip and the project toolbar render. \"Follow theme\" uses the active theme's own choice (most built-ins are Glass capsule; Commandem Carbon defaults to Underline); Glass or Underline here pins that style regardless of theme. Icons-only and icon size below are overrides on top of either style.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Toggle("Icons-only detail tabs", isOn: $tabBarIconsOnly)
                Toggle("Icons-only chat tabs", isOn: $chatTabIconsOnly)
                Picker("Tab search position", selection: $chatTabSearchSideRaw) {
                    ForEach(ChatTabSearchSide.allCases) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Tab icon size", selection: $tabIconSizeRaw) {
                    Text("Small").tag("small")
                    Text("Medium").tag("medium")
                    Text("Large").tag("large")
                }
                Text("Drops the tab labels so the strip fits (esp. in the narrow companion pane); each icon keeps a hover tooltip. The strip also scrolls if it still overflows. Right-click the tab strip for the same controls.")
                    .font(.caption).foregroundStyle(.secondary)
                Toggle("Show roadmap companion pane", isOn: Binding(
                    get: { !roadmapCompanionHidden },
                    set: { roadmapCompanionHidden = !$0 }))
                Toggle("Show hidden + ignored files", isOn: $showHiddenFiles)
                Text("Surfaces .env, dotfiles, and gitignored config in the file browsers. Heavy dirs (node_modules, .build) stay collapsed.")
                    .font(.caption).foregroundStyle(.secondary)
                Picker("Group projects by", selection: $sidebarGroup) {
                    Text("Status").tag("status")
                    Text("Tags").tag("tags")
                    Text("Groups").tag("groups")
                }
                Picker("Sort projects by", selection: $sortMode) {
                    Text("Name").tag("name")
                    Text("Recently active").tag("recent")
                }
                Toggle("Show workbenches and research fixtures", isOn: $sidebarShowInfra)
                Text("Agent workbenches and experiment projects stay hidden by default; a workbench is still in its parent project's right-click menu, and typing any hidden project's name in search finds it.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("projects") { Section("Projects") {
                Button("Import projects from a folder…") { showingImportFolder = true }
                Text("Scan a directory for git repositories and other project folders, then choose exactly which ones to register.")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Read an imported archive…") { showingImportedArchive = true }
                Text("Inspect an explicitly selected import operation and read its verified external content. No native resume or rule activation.")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Preview selected Cursor files…") { showingCursorReview = true }
                Text("Review explicitly selected Markdown and inactive rules without importing, creating an archive or scanning a profile.")
                    .font(.caption).foregroundStyle(.secondary)
                if pinnedList.isEmpty && hiddenList.isEmpty {
                    Text("No pinned or hidden projects. Pin or hide from a project's sidebar context menu; manage them here.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                ForEach(pinnedList, id: \.self) { name in
                    HStack {
                        Image(systemName: "pin.fill").foregroundStyle(.orange).font(.caption)
                        Text(name)
                        Spacer()
                        Button("Unpin") { removePinned(name) }.controlSize(.small)
                    }
                }
                ForEach(hiddenList, id: \.self) { name in
                    HStack {
                        Image(systemName: "eye.slash").foregroundStyle(.secondary).font(.caption)
                        Text(name)
                        Spacer()
                        Button("Unhide") { removeHidden(name) }.controlSize(.small)
                    }
                }
            }
            }
            if showsTab("keyboard") { Section("Custom palette commands") {
                CustomCommandsEditor()
            } }
            if showsTab("keyboard") { Section("Keyboard") {
                AdmiralShortcutSettingsRow(settings: .shared)
                Toggle("Show Admiral greeting after launch", isOn: $showAdmiralLaunchGreeting)
                Button("Configure shortcuts…") { showKeys = true }
                Text("Rebind open / ack / snooze and see the full shortcut list.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("keyboard") { Section("Mouse gestures") { DesktopGestureSettings() } }
            if showsTab("keyboard") { Section("Gesture feedback") { DesktopGestureFeedbackSettings() } }
            if showsTab("keyboard") { Section("Mouse buttons & trackpad") { DesktopExtraButtonSettings() } }
            if showsTab("keyboard") { Section("Gesture binding files") {
                GestureBindingSettings(model: gestureBindings)
            } }
            if showsTab("system") { Section("System") {
                Toggle("Launch at Login", isOn: Binding(
                    get: { LoginItem.isEnabled },
                    set: { want in
                        do { try LoginItem.setEnabled(want); loginItemError = nil }
                        catch { loginItemError = error.localizedDescription }
                    }))
                if let e = loginItemError {
                    Text(e).font(.caption).foregroundStyle(.red)
                }
                Toggle("Quit when the window is closed", isOn: $quitOnWindowClose)
                Text("Off (default): closing the window keeps Commandem running in the menu bar (⭐) + Dock so the status stream, notifications, and chats persist. Reopen from the Dock or the menu bar. On: closing the window quits the app entirely. ⌘Q always quits.")
                    .font(.caption).foregroundStyle(.secondary)
                TerminalPersistenceSettingsRow()
                Text("On-device AI: \(FoundationModelSupport.status().reason)")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("system") { Section("Settings file") {
                Button("Open Settings File…") { presentSettingsFileEditor() }
                Text("Your settings are kept in one plain text file that you can edit by hand. The command line reads the same file.")
                    .font(.caption).foregroundStyle(.secondary)
                    .help("The file is settings.toml. From a terminal: commandem prefs --edit")
            }
            }
            if showsTab("system") { Section("Backup & export") {
                BackupExportSection(model: model)
            }
            }
            if showsTab("system") { Section("Storage") {
                StorageSettingsSection()
            }
            }
            if showsTab("mobile") { Section("Connect your iPhone") {
                PairingSection(model: model)
            }
            }
            if showsTab("system") { Section("Integrations") {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Claude Desktop")
                        Text(desktopStatusCaption)
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer()
                    if desktopBusy { ProgressView().controlSize(.small) }
                    Button(desktopConnected ? "Disconnect" : "Connect") { toggleDesktop() }
                        .disabled(desktopBusy)
                }
                TextField("Recipe registry URL", text: $recipeRegistry, prompt: Text(MarketplaceDefaults.registryURL))
                Text("The registry that Discover browses and `recipe`, `plugins` and `skills` search/install use. Leave empty for the official one, or run your own with `commandem registry serve`.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            if showsTab("system") { Section("Dependencies") {
                DependenciesSettingsSection(commandemPath: model.commandemPath)
            }
            }
            if showsTab("system") { Section("Diagnostics") {
                DiagnosticsSettingsSection(commandemPath: model.commandemPath ?? "")
            }
            }
            if showsTab("system") { Section("Command-line tool") {
                CLIInstallSettingsSection()
            }
            }
            if showsTab("agents") { Section("Agent setup") {
                AgentInstallSettingsSection(commandemPath: model.commandemPath)
            }
            }
            if showsTab("agents") { Section("Probes") {
                ProbesSettingsSection()
            }
            }
            if showsTab("agents") { Section("Unattended runs") {
                AutoContinueSettingsSection()
            }
            }
			if showsTab("agents") { Section("Provider limits") {
				LimitSettingsSection(commandemPath: model.commandemPath)
			}
			}
            if showsTab("security") { Section(ProductPaneName.standingDirectives) {
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Agent rules (fleet-wide)")
                        Text("The Guardrails level (a one-pick security level) plus opt-in directives (privacy, secrets, testing, commits) propagated into every project's CLAUDE.md. Configure + push here.")
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer()
                    Button("Configure…") { showDirectivesEditor = true }
                }
            }
            }
            if showsTab("system") { Section {
                Button("Reset appearance & behavior to defaults", role: .destructive) {
                    confirmReset = true
                }
                Text("Resets the chat/appearance/layout preferences above. Pinned/hidden projects, shortcuts, and Launch at Login are left alone.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            }
            }
            .formStyle(.grouped)
        }
        // NO fixedSize(vertical:) -- it forced the whole Form to its full
        // intrinsic height with no scrolling, so in the in-window Settings pane
        // (bounded height) the lower sections were CLIPPED and unreachable. A
        // grouped Form scrolls within its bounds on its own once it's allowed to
        // fill the height. Width adapts (up to 640) so it uses the pane instead
        // of a cramped 440 gutter, with a sane min for the ⌘, Settings scene.
        .frame(minWidth: 420, idealWidth: 680, maxWidth: 720, maxHeight: .infinity)
        .sheet(isPresented: $showKeys) { KeyBindingsView() }
#if DEBUG
        .sheet(isPresented: rawFileEditorPresented, onDismiss: rawFileEditorDismissed) { rawFileEditor() }
        .background {
            if let attachment = testDriverRawAttachment {
                AppTestDriverRawRootMount(attachment: attachment,
                    presented: $showFileEditor, open: { presentSettingsFileEditor() })
                    .frame(width: 0, height: 0).allowsHitTesting(false).accessibilityHidden(true)
            }
        }
#else
        .sheet(isPresented: $showFileEditor) { SettingsFileEditor(commandemPath: model.commandemPath) }
#endif
        .sheet(isPresented: $showingImportFolder) {
            ImportProjectsSheet(commandemPath: model.commandemPath, model: model)
        }
        .sheet(isPresented: $showingImportedArchive) {
            ImportedArchiveBrowserSheet(commandemPath: model.commandemPath,
                                        close: { showingImportedArchive = false })
        }
        .sheet(isPresented: $showingCursorReview) {
            CursorImportReviewSheet(commandemPath: model.commandemPath,
                                    close: { showingCursorReview = false })
        }
        .sheet(isPresented: $showPolicyEditor) { PolicyEditorSheet(commandemPath: model.commandemPath) }
        .sheet(isPresented: $showDirectivesEditor) { DirectivesEditorSheet(commandemPath: model.commandemPath) }
        .sheet(isPresented: $showAgentModelManager) {
            AgentModelSettingsView(projects: model.projects.map(\.name),
                                   commandemPath: model.commandemPath)
        }
        .sheet(item: $agentSetupTarget) { target in
            AgentSetupView(identity: target.identity, commandemModel: model)
                .id(target.id)
        }
        .sheet(isPresented: $showGrokSetup) {
            ProviderAccountView(provider: "grok", account: "default",
                                projects: model.projects.map(\.name),
                                commandemPath: model.commandemPath)
        }
        .sheet(isPresented: $showLoadouts) {
            WorkModesManagerView(projects: model.projects.map(\.name),
                                 commandemPath: model.commandemPath)
        }
        // Scripted state entry only; no Settings button press is claimed.
        // Ordinary Settings never instantiates the native request observer.
        .background {
            if LiveSnapshot.enabled {
                SettingsLiveAgentSetupReceiver {
                    guard LiveSnapshot.enabled, selectedTab == "agents",
                          settingsSearch.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                          agentSetupTarget == nil else { return }
                    presentAgentSetup()
                }
                .frame(width: 0, height: 0)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        }
        .onAppear { refreshDesktopStatus() }
        .onDisappear { appearanceText.flush() }
        .confirmationDialog("Reset preferences to defaults?",
                            isPresented: $confirmReset, titleVisibility: .visible) {
            Button("Reset", role: .destructive) { resetPrefs() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Chat defaults, appearance, and layout return to their built-in values. Your projects, shortcuts, and login item are untouched.")
        }
    }

    // MARK: Projects management

    private var pinnedList: [String] { HiddenProjects.parse(pinnedRaw).sorted() }
    private var hiddenList: [String] { HiddenProjects.parse(hiddenRaw).sorted() }

    private func removePinned(_ name: String) {
        var s = HiddenProjects.parse(pinnedRaw); s.remove(name)
        pinnedRaw = HiddenProjects.serialize(s)
    }
    private func removeHidden(_ name: String) {
        var s = HiddenProjects.parse(hiddenRaw); s.remove(name)
        hiddenRaw = HiddenProjects.serialize(s)
    }

    // Persisted style values remain parent dependencies. Only the small
    // preset leaf observes the custom icon draft before its store write.
    private var currentChatStyleValues: ChatStylePreset.Values {
        .init(color: bubbleColor, design: chatFontDesign,
            size: chatFontSize, speed: chatAnimationSpeed,
            showSender: chatShowSender, showTimestamp: chatShowTimestamp,
            showThinking: chatShowThinking, foldSteps: foldSteps,
            radius: bubbleRadius, inlineActions: inlineActions,
            thinkingIcon: thinkingIcon, longUserStyle: longUserStyle)
    }

    // MARK: Reset

    // The appearance/behavior keys reset clears -- deliberately NOT the user's
    // pinned/hidden projects, keybindings, or login item. Internal (not
    // private) so ResetCompletenessTests can assert every live @AppStorage
    // key is CLASSIFIED -- either resettable or on the keep list below -- and
    // a future key can't be silently forgotten (the audit's completeness item
    // made a guard instead of another hand-list pass).
    static let resettableKeys: [String] = [
        ChatModelPrefs.defaultKey, "commandem.defaultChatModel.codex",
        ChatModePrefs.defaultKey, ChatEffortPrefs.defaultKey, SquadronChatUpdates.mutedTabsKey,
        "commandem.chatModelNudge", "commandem.switchModelOnFlag", "commandem.flagFallbackModel",
        "commandem.chatAllowElevated", "commandem.chatAllowOverride",
        BranchMergePrefs.skipConfirmKey,
        ThemePrefs.modeKey, ThemePrefs.accentKey, StatusPalette.styleKey,
        ControlDensityPrefs.key,
        ChatAppearancePrefs.colorKey, ChatBackgroundCatalog.key, ChatAppearancePrefs.designKey,
        ChatAppearancePrefs.sizeKey, ChatAppearancePrefs.speedKey, ChatAutoScrollPrefs.key,
        TranscriptLookPrefs.familyKey, TranscriptLookPrefs.lineSpacingKey,
        TranscriptLookPrefs.wrapCodeKey, TranscriptLookPrefs.densityKey,
        TranscriptLookPrefs.userFillKey, TranscriptLookPrefs.agentFillKey,
        TranscriptLookPrefs.measureKey, TranscriptLookPrefs.columnKey,
        TranscriptLookPrefs.colourKey,
        ChatTabFallbackPrefs.key, AgentPickerPrefs.showAllKey,
        "commandem.dualPaneDefault", "commandem.defaultSecondPane", "commandem.paneSplitVertical",
        AdmiralPanelPrefs.lastSizeKey, AdmiralPanelPrefs.lastSideKey, AdmiralStepPageSize.key,
        "commandem.tabBarIconsOnly", "commandem.chatTabIconsOnly", ChatTabSearchSide.key, "commandem.tabIconSize", ThemePrefs.toolbarStyleKey,
        "commandem.quitOnWindowClose", TerminalPersistence.key, TerminalAutoStart.key,
        "commandem.roadmapCompanionHidden", "commandem.companionExpected",
        "commandem.files.showIgnored", "commandem.sidebarCollapsed", SidebarActivityPrefs.key,
        "commandem.sidebarGroup", "commandem.sidebarShowInfra", "commandem.sortMode",
        // Audit quick-win #4: the omitted-from-reset stragglers.
        "commandem.chatSuggestions", "commandem.chatSmartReplies",
        "commandem.chatAutonomy", "commandem.fullAutoRestartMode", RelaunchResumePrefs.key,
        "commandem.sidebarSingleClick", "commandem.sidebarDoubleClick",
        FileLinkOpen.prefKey, FileLinkOpen.applicationPathKey,
        // Per-link "Always open with" defaults (LinkOpen): view/behavior
        // preferences set only from a link's context menu; reset clears them.
        LinkOpen.extensionDefaultsKey, LinkOpen.webApplicationKey, LinkOpen.alwaysSchemesKey,
        "commandem.trayIconSize", "commandem.shellMode",
        "commandem.newProjectParentDir", ChatAgentPrefs.defaultKey,
        "commandem.rowTemplate", "commandem.homeHidden", "commandem.homeOrder", "commandem.homeWidgets",
        TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey,
        // Classified by ResetCompletenessTests' first honest run (2026-09-11):
        // view/behavior prefs reset should clear.
        "commandem.chat.autoContinueCap", "commandem.companionFullPane",
        "commandem.feed.hiddenKinds", "commandem.feed.signalOnly",
        "commandem.files.sortMode", "commandem.longUserBubbleStyle",
        "commandem.paneSplit", "commandem.roadmapAlwaysExpandDone", "commandem.plan.dashboard.collapsed",
        RoadmapTabPrefs.defaultTabKey,
        ResizableSectionsStore.key, // one coalesced section-layout preference
        "commandem.sidebarStatus", "commandem.simpleLayout", "commandem.monitor.scope",
        "commandem.isolateComposer",
        // Significance-filter curation siblings of feed.hiddenKinds/signalOnly
        // above, found unclassified by a fleet-wide full swift-test run
        // (2026-10-21): home-feed project/maintenance filters + the project-news
        // region's own significance/maintenance filter (ActivityFeed.swift,
        // ProjectNewsRegion.swift). Same class -- durable view-filter taste,
        // not per-session navigation state -- so reset clears them too.
        "commandem.feed.projectFilter", "commandem.feed.showMaintenance",
        "commandem.feed.significanceFilter",
        "commandem.news.showMaintenance", "commandem.news.significanceFilter",
        // Presets expose these existing appearance keys together. The exact
        // bundle test caught their omission from the older literal-only guard.
        ChatAppearancePrefs.senderKey, ChatAppearancePrefs.stampKey,
        ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.foldStepsKey,
        ChatAppearancePrefs.bubbleRadiusKey, ChatAppearancePrefs.inlineActionsKey,
        ChatAppearancePrefs.thinkingIconKey,
        SpeechPlaybackPrefs.voiceKey, SpeechPlaybackPrefs.rateKey, SpeechPlaybackPrefs.volumeKey,
        SpeechPlaybackPrefs.autoReadKey,
        // Graceful pause/resume across quit/relaunch (mission m-1066c30f).
        ChatLifecyclePrefs.pauseOnQuitKey, ChatLifecyclePrefs.resumeUnsentKey,
        ChatLifecyclePrefs.detachUnattendedKey, ChatLifecyclePrefs.sendAtResetKey,
        ChatLifecyclePrefs.modelLimitFallbackKey,
        // Usage-limit account switch (mission m-a69a1f23): the automatic-switch
        // toggle and the per-provider "never switch to this account" map.
        ChatLifecyclePrefs.autoSwitchAccountOnLimitKey, AccountSwitchExclusion.key,
    ] + NotificationPreferences.resettableKeys

    /// Keys reset deliberately KEEPS: the user's curation (pins/hidden/home),
    /// keybindings, identity, and per-session STATE (selections, bookmarks,
    /// generations) that is not a preference. Every live @AppStorage key must
    /// appear in resettableKeys or here -- enforced by ResetCompletenessTests.
    static let resetKeepPrefixes: [String] = [
        "auto_resume_after_limit.tab.", // explicit per-tab opt-outs from automatic provider spend
        "commandem.kb.",            // keybindings (explicitly kept)
        "commandem.chatLastRead.",  // per-chat read bookmarks (state)
        "commandem.chatTabPersonaLoadout.", "commandem.chatTabPersonaLoadoutApplied.", // persona-queued tab Loadout markers (tab identity)
        "commandem.chatTabPersona.", // per-tab Persona (agent definition slug): tab identity, purged with the tab, never an appearance reset
        "commandem.newsLastRead.",  // per-project "since you last looked" news bookmarks (state)
        "commandem.chatLiveSession.", // live-session pins (state)
        "commandem.chatLiveSessionByProvider.", // provider-specific live-session pins
        "commandem.chatLiveSessionByPane.", // secondary-pane live-session pins
        "commandem.chatPickByProvider.", // provider-specific session selections
        "commandem.chatDraft.",     // unsent composer drafts (user content)
        "commandem.chatUnsent.",    // unsent/held text restored after quit (state)
        "commandem.roadmapSort.",  // per-project Roadmap pane sort mode (view state)
    ]
    static let resetKeepKeys: [String] = [
        ChatLimitResumePrefs.defaultKey, // read-only TOML mirror; reset appearance never claims to clear its canonical setting
        "commandem.pinnedProjects", "commandem.hiddenProjects", // curation
        "commandem.customCommands",               // user-authored content
        "commandem.agentName",                    // fleet identity (settings.toml mirrors)
        AgentModelPreferences.key,                 // user-curated provider/model catalog
        "commandem.recipeRegistry",               // infra endpoint (CLI mirrors)
        "commandem.settingsTab",                  // navigation state
        "commandem.lastProject", "commandem.lastSecondary", "commandem.lastTab",
        "commandem.lastSelection",
        "commandem.focusGroup",                   // active group selection (state)
        WebServerPrefs.keepAvailableKey,           // explicit network-access authorization
        WebServerPrefs.allowLANKey,                // explicit local-network authorization (off by default)
        "commandem.themeGeneration",              // cache-buster, not a pref
        "commandem.roadmapPhaseView",             // per-view mode, cheap to keep
        RoadmapTabPrefs.perProjectKey,             // per-project last-used roadmap tab (view state)
        ProjectSectionMemory.key,                  // per-project last pane in Plan/Monitor/Review (view state)
        "commandem.planSort",                     // Plan board sort mode (view state)
        "commandem.plan.view", "commandem.plan.scope", "commandem.plan.showDone", // Plan workspace state
        "commandem.projectMissions.showDone",     // project Missions tab Show Done (view state)
        "commandem.plan.theater", "commandem.plan.groupByTheater", // Plan theater filter/grouping (view state)
		"commandem.experimentsSuite",              // one-shot deep-link navigation state
        NotificationCenterStore.seenDefaultsKey,       // notification state, not a preference
    ]

    private func resetPrefs() {
        let d = TestPrefsOverride.defaults
        for key in Self.resettableKeys where key != ResizableSectionsStore.key
            && !SettingsAppearanceTextPersistence.globallyResetKeys.contains(key) {
            d.removeObject(forKey: key)
        }
        appearanceText.resetGlobal()
        // Clearing disk alone leaves mounted native splitters using cached
        // fractions. Reset also invalidates pending IO and notifies those hosts.
        ResizableSectionsStore.shared.reset()
        for key in d.dictionaryRepresentation().keys
            where key.hasPrefix(ChatModelPrefs.defaultKey + ".")
                || key.hasPrefix(ChatEffortPrefs.defaultKey + ".")
                || key.hasPrefix(ChatModePrefs.defaultKey + ".")
                || key.hasPrefix(ChatAutonomyPrefs.key + ".") {
            d.removeObject(forKey: key)
        }
    }

    private func chooseFileApplication() {
        let panel = NSOpenPanel()
        panel.title = "Choose an application for file links"
        panel.directoryURL = URL(fileURLWithPath: "/Applications", isDirectory: true)
        panel.allowedContentTypes = [.application]
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        panel.canChooseFiles = true
        guard panel.runModal() == .OK, let url = panel.url else { return }
        openFilesApplication = url.standardizedFileURL.path
    }

    // MARK: Claude Desktop integration

    private var desktopConfigPath: String {
        FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/Claude/claude_desktop_config.json")
            .path
    }

    private var desktopInstalled: Bool {
        FileManager.default.fileExists(atPath: "/Applications/Claude.app")
    }

    private var desktopStatusCaption: String {
        if desktopConnected {
            return "Connected. Restart Claude Desktop if you just changed this."
        }
        if !desktopInstalled {
            return "Claude Desktop isn't installed. Connecting still writes the config so it's ready once you install it."
        }
        return "Add commandem tools (status / search / recall / open / activity / roadmap) and your recipes to Claude Desktop over MCP."
    }

    // refreshDesktopStatus reads Claude Desktop's config and reflects whether the
    // commandem MCP server is wired. The CLI owns the merge; the app only reads to
    // show state (no TOML/JSON logic duplicated beyond this presence check).
    private func refreshDesktopStatus() {
        guard let data = FileManager.default.contents(atPath: desktopConfigPath),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let servers = root["mcpServers"] as? [String: Any] else {
            desktopConnected = false
            return
        }
        desktopConnected = servers["commandem"] != nil
    }

    private func toggleDesktop() {
        desktopBusy = true
        let flag = desktopConnected ? "--uninstall-desktop" : "--install-desktop"
        Task {
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["mcp", flag])
            desktopBusy = false
            refreshDesktopStatus()
            if r.ok {
                model.flash(desktopConnected
                    ? "Connected Claude Desktop. Restart it to load commandem."
                    : "Disconnected Claude Desktop.")
            } else {
                model.flash("Claude Desktop wiring failed.")
            }
        }
    }

    // autonomyBlurb explains the selected Guarded-auto contract tier. "full" is
    // the disclosed opt-in (orange) -- nothing is walled, so it says so plainly.
    /// The first-setup question, shown again here with the same wording (AgentAutonomyChoice).
    private var autonomyChoiceRow: some View {
        let _ = (chatAutonomy, storedDefaultChatMode) // refresh when either stored value changes
        let current = AgentAutonomyChoice.current(agent: "claude", defaults: TestPrefsOverride.defaults)
        return VStack(alignment: .leading, spacing: 4) {
            Picker("How much agents may do on their own", selection: Binding<String>(
                get: { current?.rawValue ?? "custom" },
                set: { raw in
                    guard let choice = AgentAutonomyChoice(rawValue: raw) else { return }
                    choice.apply(agent: "claude", to: TestPrefsOverride.defaults)
                })) {
                ForEach(AgentAutonomyChoice.allCases) { Text($0.title).tag($0.rawValue) }
                if current == nil { Text("Custom").tag("custom") }
            }
            Text(current?.detail ?? "Custom: your mode and Custom auto behavior settings do not match one of the three choices.")
                .font(.caption).foregroundStyle(.secondary)
            Text("Applies to new chats of \(ChatAgentPrefs.label("claude")) only. Other agents keep their own settings, or the shared Custom auto behavior above.")
                .font(.caption).foregroundStyle(.secondary)
        }
    }

    private func autonomyBlurb(_ tier: String) -> String {
        switch tier {
        case "guarded":
            return "In Custom auto (Guarded): edits, commits, and local commands run without prompts, but outward actions (git push, gh, curl, wget, WebFetch) PROMPT you. Irreversible tools (history rewrite, ssh/scp/rsync, publishers, cloud CLIs) stay blocked."
        case "guarded-web":
            return "Like Guarded, but web reads (curl, wget, WebFetch) also run without prompts. Only mutating outward actions (git push, gh) prompt. Irreversible tools stay blocked."
        case "full":
            return "Custom auto (Full): every action is auto-approved, including irreversible ones (push, publish, history rewrite, cloud CLIs). Nothing is blocked and nothing prompts. Use only where you fully trust the work; each irreversible action is still logged."
        default:
            return "Standard: in Custom auto, outward/irreversible tools are silently BLOCKED (no prompt). The most conservative tier. Switch to Guarded to be prompted instead of walled."
        }
    }

    // syncAgentName writes the chosen name through to settings.toml so the CLI
    // agrees with the app (the `commandem model`/default_mode precedent: TOML is
    // the store both the shell and the GUI can see). The @AppStorage mirror is
    // already live in-app; this is fire-and-forget on commit (Enter / Reset).
    // An empty or default value clears the key. AgentIdentityPrefs.setName also
    // normalizes the mirror so an empty field reads back as the default.
    private func syncAgentName() {
        AgentIdentityPrefs.setName(agentName)
        let trimmed = agentName.trimmingCharacters(in: .whitespacesAndNewlines)
        let path = model.commandemPath
        let args = (trimmed.isEmpty || trimmed == AgentIdentityPrefs.defaultName)
            ? ["prefs", "agent_name", "--clear"]
            : ["prefs", "agent_name", trimmed]
        Task.detached(priority: .utility) {
            _ = await CommandemExec.capture(commandemPath: path, args)
        }
    }
}

// SettingsFileEditor: coalesced validated autosave with retained failed drafts.
@MainActor
struct SettingsFileEditor: View {
#if DEBUG
    var testDriverRawAttachment: AppTestDriverRawAttachment? = nil
#endif
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss
    @StateObject private var state: SettingsFileEditorState

    init(commandemPath: String?) {
        self.init(commandemPath: commandemPath, environment: .live)
    }

    init(commandemPath: String?, environment: SettingsFileEditorEnvironment) {
        self.commandemPath = commandemPath
        _state = StateObject(wrappedValue: SettingsFileEditorState(environment: environment))
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("settings.toml", systemImage: "doc.text").font(.headline)
                Spacer()
                if let fileURL = state.session?.fileURL {
                    Button {
                        FileReveal.reveal(fileURL)
                    } label: { Label("Reveal", systemImage: "folder") }
                        .help("Reveal settings.toml in Finder")
                }
                Button("Done") { state.flush(); dismiss() }.keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("settings-file.done")
            }
            .padding()
            Divider()
            if let session = state.session {
                CommandemSourceEditor(text: Binding(get: { session.adapter.draft },
                                                    set: { session.adapter.edit($0) }),
                                      languageHint: "toml", onEditingEnded: { state.flush() })
                    .id(state.reloadGeneration) // Accepted explicit Reload only.
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if state.loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                Text("Settings could not be loaded.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            Divider()
            HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                if let session = state.session {
                    Text(session.adapter.statusMessage)
                        .foregroundStyle(session.adapter.errorMessage == nil ? Color.secondary : Color.red)
                    Spacer(minLength: 0)
                    if session.adapter.errorMessage != nil {
                        Button("Retry") { Task { await state.retry(commandemPath: commandemPath) } }.buttonStyle(.link)
                    }
                    Button("Reload saved (discard edits)") { Task { await state.reloadSaved() } }
                        .buttonStyle(.link).disabled(!session.adapter.canReload)
                } else if let issue = state.loadIssue {
                    Text(issue).foregroundStyle(.red)
                    Spacer(minLength: 0)
                    Button("Retry") { Task { await state.retry(commandemPath: commandemPath) } }.buttonStyle(.link)
                }
            }
            .font(.caption)
            .padding(.horizontal, Space.md).padding(.vertical, 6)
        }
        .frame(minWidth: 580, idealWidth: 640, minHeight: 440, idealHeight: 520)
#if DEBUG
        .background {
            if let attachment = testDriverRawAttachment {
                AppTestDriverRawLeafMount(state: state, attachment: attachment)
                    .frame(width: 0, height: 0).allowsHitTesting(false).accessibilityHidden(true)
            }
        }
#endif
        .task { await state.attach(commandemPath: commandemPath) }
        .onDisappear {
#if DEBUG
            testDriverRawAttachment?.leafDisappearEntered(state)
#endif
            state.detach()
#if DEBUG
            testDriverRawAttachment?.leafDisappeared(state)
#endif
        }
    }
}


// CustomCommandsEditor: the cmd-K extension point -- name + commandem argv
// rows ({project} substitutes the selection). Argv only, never a shell line.
struct CustomCommandsEditor: View {
    @State private var entries: [String] =
        TestPrefsOverride.defaults.stringArray(forKey: "commandem.customCommands") ?? []
    @State private var newName = ""
    @State private var newArgs = ""

    private func persist() {
        TestPrefsOverride.defaults.set(entries, forKey: "commandem.customCommands")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(entries.enumerated()), id: \.offset) { i, e in
                let parts = e.components(separatedBy: "\u{1}")
                HStack {
                    Text(parts.first ?? "").font(.callout.weight(.medium))
                    Text("commandem " + (parts.count > 1 ? parts[1] : ""))
                        .font(.caption.monospaced()).foregroundStyle(.secondary)
                        .lineLimit(1)
                    Spacer()
                    Button(role: .destructive) {
                        entries.remove(at: i); persist()
                    } label: { Image(systemName: "trash") }
                    .buttonStyle(.borderless)
                }
            }
            HStack {
                TextField("Name", text: $newName).frame(width: 140)
                TextField("commandem args, e.g. check {project}", text: $newArgs)
                Button("Add") {
                    let n = newName.trimmingCharacters(in: .whitespaces)
                    let a = newArgs.trimmingCharacters(in: .whitespaces)
                    guard !n.isEmpty, !a.isEmpty else { return }
                    entries.append(n + "\u{1}" + a)
                    newName = ""; newArgs = ""
                    persist()
                }
                .disabled(newName.trimmingCharacters(in: .whitespaces).isEmpty ||
                          newArgs.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            Text("Appear in the command palette as ⌁ entries. Argv for the commandem CLI only; {project} becomes the selected project.")
                .font(.caption2).foregroundStyle(.secondary)
        }
        .textFieldStyle(.roundedBorder)
    }
}
