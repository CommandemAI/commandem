import SwiftUI

/// Composer redesign (Mission: composer glass-dock + two-tier strip, control-
/// count reduction item 1, owner 2026-10-20): Agent and Model merge
/// into one pill opening one combined picker with
/// each as its own labeled section -- replacing three adjacent
/// `ProviderSelectionMenu` pills in the top strip. `ChatProviderPicker`
/// (ChatProviderModels.swift) is left UNTOUCHED: it still backs its other
/// callers (LocalCatalogManualRefreshTests / ChatProviderModelsTests /
/// LocalCatalogRefreshTests / LocalModelRecoveryTests, and the Settings-
/// adjacent Snapshot.swift fixtures), so this is a deliberate, disclosed
/// duplication of the same catalog-refresh + custom-model-entry + handoff
/// logic behind a single trigger, not a replacement of that type.
///
/// Same bindings, same background catalog refresh (codex/local via the Go
/// contract), same custom-model entry popover, same cross-agent handoff --
/// a visual/structural merge only; no new authority, no new state machine.
struct ComposerProviderPill: View {
    @Binding var agent: String
    @Binding var model: String
    var commandemPath: String? = nil
    var account: String = "default"
    /// Supplied by the pane so the unified Profile section uses its existing actions.
    /// Evaluated only when opening the menu, never on a streamed body update.
    var profileItems: (() -> [DeferredMenu.Item])? = nil
    var canHandoff = false
    var onHandoff: ((String) -> Void)? = nil
    var onOpenSettings: (() -> Void)? = nil
    /// Composer redesign narrow-width collapse: a smaller truncation cap at
    /// a narrow strip width. Default false preserves the normal cap.
    var compact: Bool = false
    /// Coordinator review (2026-10-20, clutter-budget item): the tool-
    /// permission mode + auto-continue loop control, formerly their OWN
    /// visible pill (`ComposerControlsCluster.modeAndAutoContinuePill`,
    /// still kept there as a reusable static items-builder), now live
    /// as a "Mode" section inside THIS pill's menu instead. Composer v2
    /// keeps reasoning with the target picker while retaining these Mode
    /// actions here. `mode`/`chat`/`onOpenSecuritySettings` stay optional
    /// for callers that need only Agent and Model.
    var mode: Binding<String>? = nil
    var chat: CommandemChat? = nil
    var commandemModel: CommandemModel? = nil
    var onOpenSecuritySettings: (() -> Void)? = nil
    /// Same pane reasoning binding, consolidated with the model selection.
    /// Nil preserves callers that expose only the agent/model picker.
    var effort: Binding<String>? = nil
    /// A deferred Profile switch stays a pending choice, never an active label.
    var pendingProfile: String? = nil
    /// Supplied by the pane for an old open menu's current account check.
    /// A snapshot-only caller keeps its existing account attribution.
    var accountSelection: Binding<String>? = nil
    var project: String? = nil

    @ObservedObject private var localRefreshAction = LocalCatalogRefreshAction.shared
    @ObservedObject private var antigravityCatalog = AntigravityCatalogState.shared
    @ObservedObject private var geminiCatalog = AntigravityCatalogState.gemini
    @ObservedObject private var acpCatalogs = ACPPresetCatalogHub.shared
    @ObservedObject private var claudeCatalog = ClaudeModelCatalog.shared
    @ObservedObject private var codexCatalogRevision = ProviderModelCatalogRevision.shared
    @State private var editingModel = false
    @State private var customModel = ""
    @AppStorage(AgentModelPreferences.key) private var preferencesRaw = ""

    private var supportsCustomModel: Bool {
        agent == "claude" || agent == "codex" || agent == "gemini" || agent == "antigravity" || agent == "acp:copilot" || agent.hasPrefix("api:")
    }

    private var showsProfiles: Bool {
        AgentAccountProfiles.supports(agent) && profileItems != nil
    }

    /// The selected agent/model and optional reasoning setting share one
    /// label. Provider default remains explicit rather than guessing a model.
    static func combinedLabel(agentLabel: String, modelLabel: String?) -> String {
        [agentLabel, modelLabel].compactMap { $0 }.joined(separator: " ")
    }

    /// Chip label tiers (owner-approved 2026-11-29). At 560 pt and up
    /// (`compact == false`) the full label: agent, model and effort, the
    /// default effort spelled "Default reasoning". Narrower, the agent name is
    /// dropped once a model is set ("Opus 5.5 · High") and the default effort
    /// drops its suffix. Unsupported providers never imply an effort knob.
    static func visibleLabel(agent: String, model: String?, effort: String,
                             compact: Bool, showReasoning: Bool = true) -> String {
        let target = ChatTargetCaption.composerLabel(agent: agent, model: model ?? "Default")
        let defaultTarget = target == ChatTargetCaption.composerLabel(agent: agent, model: "default")
        var base = defaultTarget ? target + " model" : target
        let levels = ChatEffortPrefs.all(for: agent)
        let selected = effort.isEmpty ? "default" : effort
        let supported = showReasoning && levels.count > 1 && levels.contains(selected)
        var suffix = ""
        if compact {
            let prefix = ChatTargetCaption.label(agent: agent, model: "").trimmingCharacters(in: .whitespaces) + " "
            if !defaultTarget, base.hasPrefix(prefix), base.count > prefix.count { base = String(base.dropFirst(prefix.count)) }
            if supported, selected != "default" { suffix = " · " + ComposerEffortSliderView.label(selected, agent: agent) }
        } else if supported {
            suffix = " · " + (selected == "default" ? "Default reasoning" : ComposerEffortSliderView.label(selected, agent: agent))
        }
        let cap = compact ? 40 : 56
        return ChatPaneView.compactHeaderValue(base, cap: max(1, cap - suffix.count)) + suffix
    }

    private var selectedModelCaption: String {
        model == "default" ? "Default" : ChatTabStrip.modelCaption(agent: agent, configured: model)
    }

    private var fullLabel: String {
        ChatTargetCaption.composerLabel(agent: agent, model: selectedModelCaption)
    }

    private var profileDescription: String {
        guard showsProfiles else { return "" }
        if let pendingProfile {
            return "Account \(account), switching to \(pendingProfile) after the current turn."
        }
        return "Account \(account)."
    }

    private var accessibilityDescription: String {
        let identity = showsProfiles ? "Agent, model, Account, and effort" : "Agent, model, and effort"
        let effortDescription = effort.map {
            "Effort \(ComposerEffortSliderView.label($0.wrappedValue, agent: agent))."
        } ?? ""
        return ["\(identity): \(fullLabel).", "Model: \(selectedModelCaption).", profileDescription, effortDescription]
            .filter { !$0.isEmpty }.joined(separator: " ")
    }

    var body: some View {
        // Compact panes keep their selected target readable. The header owns
        // width allocation; changing to a glyph would conceal the model/effort.
        DeferredMenu(title: Self.visibleLabel(agent: agent, model: selectedModelCaption,
                                               effort: effort?.wrappedValue ?? "default", compact: compact,
                                               showReasoning: effort != nil),
                     symbolName: nil,
                     accessibilityLabel: accessibilityDescription,
                     tint: ComposerChip.foreground,
                     density: ControlDensityPrefs.current,
                     contextItems: contextItems,
                     onOpen: { Task { await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath) } },
                     contentRevision: agent == "claude" ? claudeCatalog.revision : ((agent == "codex" || agent == "grok") ? codexCatalogRevision.value : 0)) {
            menuItems()
        }
        .fixedSize()
        .composerChip()
        .help([fullLabel + ".", "Model: \(selectedModelCaption).", profileDescription,
               effort.map { "Requested effort: " + ComposerEffortSliderView.label($0.wrappedValue, agent: agent) + "." } ?? "",
               "\nChoose model, effort, agent, account and access for this chat.\nRight-click for Agents & Models Settings."]
            .filter { !$0.isEmpty }.joined(separator: "\n"))
        .popover(isPresented: $editingModel) { customModelPopover }
        .task(id: agent + "|" + account + "|" + (commandemPath ?? "")) { await syncCatalogs() }
        .task(id: commandemPath ?? "") { await AgentInstallCache.shared.refreshIfStale(commandemPath: commandemPath) }
    }

    /// Everything the menu builder reads, as plain values plus the few live
    /// accessors the stale-menu guards need. A test can build a context and
    /// inspect the rows without mounting a view.
    struct MenuContext {
        var agent: String
        var model: String
        var account: String
        var preferencesRaw: String
        var commandemPath: String? = nil
        /// Evaluated Profile rows; nil when the agent has no accounts.
        var profileItems: [DeferredMenu.Item]? = nil
        var mode: Binding<String>? = nil
        var chat: CommandemChat? = nil
        var commandemModel: CommandemModel? = nil
        var project: String? = nil
        var effort: Binding<String>? = nil
        var accountSelection: Binding<String>? = nil
        var pendingProfile: String? = nil
        var canHandoff = false
        var onHandoff: ((String) -> Void)? = nil
        var supportsCustomModel = false
        var showAllAgents = AgentPickerPrefs.showAll
        var installed: (String) -> Bool? = { AgentInstallCache.shared.isInstalled($0) }
        /// Live reads for the stale-menu guards: an old open menu must not
        /// mutate a target that changed after it was built.
        var liveAgent: () -> String = { "" }
        var liveModel: () -> String = { "" }
        var liveAccount: () -> String = { "" }
        var setAgent: (String) -> Void = { _ in }
        var setModel: (String) -> Void = { _ in }
        var beginCustomModel: () -> Void = {}
    }

    private func menuContext() -> MenuContext {
        let agentBinding = $agent, modelBinding = $model
        let accountBinding = accountSelection, currentAccount = account
        return MenuContext(
            agent: agent, model: model, account: account, preferencesRaw: preferencesRaw,
            commandemPath: commandemPath,
            profileItems: showsProfiles ? profileItems?() : nil,
            mode: mode, chat: chat, commandemModel: commandemModel, project: project,
            effort: effort, accountSelection: accountSelection, pendingProfile: pendingProfile,
            canHandoff: canHandoff, onHandoff: onHandoff,
            supportsCustomModel: supportsCustomModel,
            liveAgent: { agentBinding.wrappedValue },
            liveModel: { modelBinding.wrappedValue },
            liveAccount: { accountBinding?.wrappedValue ?? currentAccount },
            setAgent: { agentBinding.wrappedValue = $0 },
            setModel: { modelBinding.wrappedValue = $0 },
            beginCustomModel: { beginEditingCustomModel() })
    }

    private func menuItems() -> [DeferredMenu.Item] { Self.menuItems(menuContext()) }

    private static func modelLabel(_ value: String, _ c: MenuContext) -> String {
        ChatProviderModels.label(value, agent: c.agent, preferencesRaw: c.preferencesRaw,
                                 discoveredLabel: ChatProviderModels.discoveredCatalog(for: c.agent)?.labels(for: c.account)[value],
                                 account: c.account)
    }

    /// Flat model rows an agent other than Claude shows before "More models".
    static let flatModelCap = 8

    static func menuItems(_ c: MenuContext) -> [DeferredMenu.Item] {
        let agent = c.agent, model = c.model, account = c.account
        let chat = c.chat, effort = c.effort
        let claudeCatalog = ClaudeModelCatalog.shared
        let choices = ChatProviderModels.models(for: agent, selected: model,
                                                 preferencesRaw: c.preferencesRaw, account: account)
        let crossModels = ChatProviderModels.crossAccountModels(for: agent, account: account,
                                                                 preferencesRaw: c.preferencesRaw)
        let crossByModel = Dictionary(uniqueKeysWithValues: crossModels.map { ($0.model.lowercased(), $0) })
        func modelItem(_ value: String, title: String, crossAccount: String? = nil) -> DeferredMenu.Item {
            let openedAgent = agent
            let openedAccount = account
            var item = DeferredMenu.Item(title: title, checked: value == model) {
                guard c.liveAgent() == openedAgent, c.liveAccount() == openedAccount else {
                    ChatTrace.note("MENU-DROPPED model choice \(value): agent or account changed since the menu opened")
                    return
                }
                c.setModel(value)
                if let crossAccount {
                    chat?.offerAccountSwitchForUnavailableModel(
                        value, availableOn: crossAccount, currentAccount: openedAccount, agent: openedAgent)
                }
            }
            if agent == "local", value != "default" {
                item.symbolName = LocalModelBadge.symbolName
                item.symbolAccessibilityLabel = LocalModelBadge.accessibilityLabel
                item.toolTip = LocalModelBadge.tooltip
            }
            return item
        }
        func crossRows(excluding shown: Set<String>) -> [DeferredMenu.Item] {
            crossModels.filter { !shown.contains($0.model.lowercased()) }
                .map { modelItem($0.model, title: $0.menuTitle, crossAccount: $0.account) }
        }
        /// Rows that follow the model choices: catalog status, custom ID, refresh.
        func catalogTail(existingTitles: Set<String>) -> [DeferredMenu.Item] {
            var tail: [DeferredMenu.Item] = []
            if agent == "claude", let status = claudeCatalog.status(account: account) {
                tail.append(.init(title: status, disabled: true))
            }
            if c.supportsCustomModel {
                var entryTitle = "Other model…"
                // Literal provider IDs stay unchanged; qualify only the command.
                // Each suffix is distinct, so a finite set of rows cannot trap it.
                while existingTitles.contains(entryTitle) { entryTitle += " (enter ID)" }
                tail.append(.init(title: entryTitle) { c.beginCustomModel() })
            }
            if agent == "local" {
                let localRefreshAction = LocalCatalogRefreshAction.shared
                let commandemPath = c.commandemPath
                tail.append(.init(title: "Refresh models",
                                  disabled: !localRefreshAction.canRefresh(commandemPath: commandemPath)) {
                    _ = localRefreshAction.refresh(commandemPath: commandemPath)
                })
            } else if let catalog = ChatProviderModels.discoveredCatalog(for: agent) {
                let commandemPath = c.commandemPath
                tail.append(.init(title: catalog.statusText(for: account), disabled: true))
                tail.append(.init(title: "Refresh models", disabled: catalog.isRefreshing(for: account) || commandemPath == nil) {
                    Task { await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath, force: true) }
                })
            }
            return tail
        }

        var items: [DeferredMenu.Item] = [.init(title: "Model (this chat)", isHeader: true)]
        if agent == "claude" {
            var labels: [String: String] = [:]
            for alias in ClaudeModelMenu.latestAliases {
                labels[alias] = ClaudeModelCatalog.label(alias, account: account)
            }
            let layout = ClaudeModelMenu.layout(choices: choices, selected: model, aliasLabels: labels)
            func prefixedClaudeRow(_ choice: ClaudeModelMenu.Choice, prefix: String) -> DeferredMenu.Item {
                if let cross = crossByModel[choice.id.lowercased()] {
                    return modelItem(choice.id, title: prefix + cross.menuTitle, crossAccount: cross.account)
                }
                return modelItem(choice.id, title: prefix + choice.title)
            }
            func claudeRow(_ choice: ClaudeModelMenu.Choice) -> DeferredMenu.Item { prefixedClaudeRow(choice, prefix: "") }
            items += layout.latest.map(claudeRow)
            // A selected pinned or custom model stays visible and checked here.
            let later = layout.pinned.flatMap(\.rows) + layout.unknown
            // The shortcut row gets its own label so it never repeats the row
            // of the same model inside "Pinned versions".
            if let current = later.first(where: { $0.checked }) {
                items.append(prefixedClaudeRow(current, prefix: "Current: "))
            }
            var pinned: [DeferredMenu.Item] = []
            for group in layout.pinned {
                pinned.append(.init(title: group.family.capitalized, isHeader: true))
                pinned += group.rows.map(claudeRow)
            }
            if !layout.unknown.isEmpty {
                if !layout.pinned.isEmpty { pinned.append(.init(title: "Other IDs", isHeader: true)) }
                pinned += layout.unknown.map(claudeRow)
            }
            let shownLower = Set(choices.map { $0.lowercased() })
            let cross = crossRows(excluding: shownLower)
            if !cross.isEmpty {
                pinned.append(.init(title: "Other accounts", isHeader: true))
                pinned += cross
            }
            let used = Set((items + pinned).filter { $0.action != nil && !$0.disabled }.map(\.title))
            pinned += catalogTail(existingTitles: used)
            if !pinned.isEmpty { items.append(.init(title: "Pinned versions", submenu: pinned)) }
        } else {
            let baseSet = Set(ChatProviderModels.baseModels(for: agent, account: account).map { $0.lowercased() })
            var rows: [(value: String, item: DeferredMenu.Item)] = choices.map { choice in
                if !baseSet.contains(choice.lowercased()), let cross = crossByModel[choice.lowercased()] {
                    return (choice, modelItem(choice, title: cross.menuTitle, crossAccount: cross.account))
                }
                return (choice, modelItem(choice, title: modelLabel(choice, c)))
            }
            let shownLower = Set(choices.map { $0.lowercased() })
            rows += crossRows(excluding: shownLower).map { ($0.title, $0) }
            var flat = Array(rows.prefix(flatModelCap))
            var rest = Array(rows.dropFirst(flatModelCap))
            // The current choice never hides behind "More models".
            if let current = rest.firstIndex(where: { $0.item.checked }) { flat.append(rest.remove(at: current)) }
            items += flat.map(\.item)
            var more = rest.map(\.item)
            more += catalogTail(existingTitles: Set(rows.map { $0.item.title }))
            if !more.isEmpty { items.append(.init(title: "More models", submenu: more)) }
        }

        items.append(.separator)
        if let effort {
            let admitted = ChatProviderModels.efforts(for: agent, model: model, account: account)
            if ComposerEffortSliderView.supports(agent: agent, levels: admitted) {
                let selectedAgent = agent
                let selectedModel = model
                let selectedAccount = account
                /// Native menus can outlive an external target change. Their old
                /// vocabulary must not mutate another target.
                func commit(_ value: String) {
                    guard c.liveAgent() == selectedAgent, c.liveModel() == selectedModel,
                          c.liveAccount() == selectedAccount,
                          ChatProviderModels.efforts(for: selectedAgent, model: selectedModel,
                                                    account: selectedAccount).contains(value) else { return }
                    effort.wrappedValue = value
                }
                // The slider is a pointer control: a menu item that hosts a view
                // is not reachable by arrow keys. The radio rows below are the
                // keyboard path to the same setting.
                var rows: [DeferredMenu.Item] = [.custom(title: "Effort", builder: {
                    ComposerEffortSliderView(agent: selectedAgent, selected: effort.wrappedValue,
                                             readCurrentValue: { effort.wrappedValue }, levels: admitted, onCommit: commit)
                })]
                rows.append(.separator)
                let current = effort.wrappedValue
                for value in ComposerEffortSliderView.admittedLevels(agent: agent, levels: admitted) {
                    var row = DeferredMenu.Item(title: ComposerEffortSliderView.label(value, agent: agent),
                                                checked: value == (current.isEmpty ? "default" : current)) { commit(value) }
                    row.identifier = ComposerEffortSliderView.rowIdentifierPrefix + value
                    rows.append(row)
                }
                let shown = current.isEmpty ? "default" : current
                items.append(.init(title: "Effort: " + (shown == "default" ? "Default" : ComposerEffortSliderView.label(shown, agent: agent)),
                                   submenu: rows))
            }
        }
        let agentRows = AgentPickerMenu.items(preferencesRaw: c.preferencesRaw, selected: agent,
                                              showAll: c.showAllAgents, installed: c.installed,
                                              grouped: true) { c.setAgent($0) }
        items.append(.init(title: "Agent: " + ChatAgentPrefs.label(agent), submenu: agentRows))
        if let profileRows = c.profileItems {
            items.append(.init(title: "Account: " + account, submenu: profileRows))
        }
        if c.mode != nil || chat != nil {
            let access = Self.accessMenuItems(agent: agent, mode: c.mode, chat: chat, project: c.project)
            if let head = access.first {
                items.append(.init(title: head.title, submenu: Array(access.dropFirst())))
            }
        }

        var tail: [DeferredMenu.Item] = []
        if c.canHandoff, let onHandoff = c.onHandoff {
            let others = choices.filter { $0 != model }
            if !others.isEmpty {
                tail.append(.init(title: "Continue this conversation with…",
                                  submenu: others.map { value in
                    .init(title: modelLabel(value, c)) {
                        onHandoff(value)
                    }
                }))
            }
        }
        if let chat, UltracodeKeyword.appliesTo(agent: agent) {
            tail.append(UltracodeKeyword.menuItem(chat: chat))
        }
        if let project = c.project, chat != nil {
            tail.append(.init(title: ReviewAction.menuTitle) { ReviewAction.open(project: project) })
        }
        if let chat {
            tail += ComposerControlsCluster.autoContinueItems(chat: chat, model: c.commandemModel)
        }
        if !tail.isEmpty {
            items.append(.separator)
            items += tail
        }
        return items
    }

    static func accessMenuItems(agent: String, mode: Binding<String>?, chat: CommandemChat?,
                                project: String? = nil,
                                onApplied: ((String) -> Void)? = nil) -> [DeferredMenu.Item] {
        let fallback = mode?.wrappedValue ?? ChatModePrefs.globalMode(for: agent)
        let effective = chat?.effectiveAccessMode(fallback: fallback, agent: agent)
            ?? ChatModePrefs.effective(fallback, agent: agent)
        // A removed mode is Legacy: name it and tick no current row.
        let legacy = ChatModePrefs.legacyModes.contains(fallback) || ChatModePrefs.legacyModes.contains(effective)
        let currentLabel = legacy ? ChatModePrefs.legacyLabel : ChatModePrefs.providerLabel(effective, agent: agent)
        var items: [DeferredMenu.Item] = [
            .init(title: "Access: \(currentLabel)", isHeader: true),
        ]
        for m in ChatModePrefs.modes(for: agent) {
            if let reason = ChatModePrefs.unavailableReason(for: m, agent: agent) {
                items.append(.init(title: "\(ChatModePrefs.providerLabel(m, agent: agent)) unavailable", disabled: true, toolTip: reason))
                items.append(.init(title: reason, disabled: true))
                continue
            }
            let label = ChatModePrefs.providerLabel(m, agent: agent)
            items.append(.init(
                title: label,
                checked: !legacy && m == effective,
                action: {
                    if let chat {
                        _ = chat.requestAccessModeSwitch(
                            to: m,
                            agent: agent,
                            project: project,
                            preferenceKey: chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey,
                            onApply: { applied in
                                mode?.wrappedValue = applied
                                onApplied?(applied)
                            }
                        )
                    } else {
                        guard !CommandemChat.isUnattendedAgentRun else { return }
                        if let mode {
                            // The binding's owner persists the pick under ITS OWN preference
                            // key (a pane's ProjectViewState.chatMode writes through its
                            // prefKey). Also writing the PROJECT key here changed the primary
                            // pane's mode whenever a secondary pane picked one.
                            mode.wrappedValue = m
                        } else if let project, !project.isEmpty {
                            ChatModePrefs.setMode(m, for: project, agent: agent)
                        }
                        onApplied?(m)
                    }
                },
                toolTip: ChatModePrefs.providerDescription(m, agent: agent)
            ))
            // Keep the warning available without a policy read on menu open.
            if let caption = ProviderPermissionDisclosure.geminiAccessCaption(agent: agent, mode: m) {
                var row = DeferredMenu.Item.custom(title: caption) {
                    let host = NSHostingView(rootView: GeminiAccessCaption(text: caption))
                    host.frame.size = host.fittingSize
                    return host
                }
                row.disabled = true
                items.append(row)
            }
        }
        // YOLO is a toggle on Claude's Custom auto, never a mode (m-9f0d252a).
        if let chat, ChatYOLO.available(agent: agent, mode: effective,
                                         autonomy: CommandemChat.launchAutonomy(agent: agent, defaults: TestPrefsOverride.defaults),
                                         unattended: CommandemChat.isUnattendedAgentRun) {
            items.append(.separator)
            items.append(.init(title: ChatYOLO.labels["toggle"] ?? "", checked: chat.yoloActive,
                               action: { chat.toggleYOLO() }))
        }
        return items
    }

    private func contextItems() -> [DeferredMenu.Item] {
        var items: [DeferredMenu.Item] = []
        if let onOpenSettings { items.append(.init(title: "Agents & Models Settings…", action: onOpenSettings)) }
        if let onOpenSecuritySettings { items.append(.init(title: "Security Settings…", action: onOpenSecuritySettings)) }
        return items
    }

    private var customModelPopover: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("\(ChatAgentPrefs.label(agent)) model ID").font(.headline)
            TextField("Model ID", text: $customModel)
                .onSubmit { applyCustomModel() }
            Text("Use a model ID available to your \(ChatAgentPrefs.label(agent)) account, or choose the provider default.")
                .font(.caption).foregroundStyle(.secondary)
            Button("Use model") { applyCustomModel() }
                .disabled(customModel.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .padding().frame(width: 300)
    }

    private func beginEditingCustomModel() {
        customModel = model == "default" ? "" : model
        editingModel = true
    }

    private func applyCustomModel() {
        let value = customModel
        guard !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        var config = AgentModelPreferences.decode(preferencesRaw)
        var provider = config.providers[agent] ?? .init()
        if !provider.customModels.contains(value) { provider.customModels.append(value) }
        provider.hiddenModels.removeAll { $0 == value }
        if !provider.modelOrder.contains(value) { provider.modelOrder.append(value) }
        config.providers[agent] = provider
        preferencesRaw = AgentModelPreferences.encode(config)
        model = value
        editingModel = false
    }

    @MainActor private func syncCatalogs() async {
        if let profiles = await loadAPIProfiles() {
            let updated = AgentModelPreferences.syncingAPIProfiles(profiles, raw: preferencesRaw)
            if updated != preferencesRaw { preferencesRaw = updated }
            if agent.hasPrefix("api:"), !AgentModelPreferences.apiAgentIDs(raw: updated).contains(agent) {
                agent = "claude"
                model = "default"
            }
        }
        await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath)
    }

    private func modelLabel(_ value: String) -> String {
        ChatProviderModels.label(value, agent: agent, preferencesRaw: preferencesRaw,
                                 discoveredLabel: ChatProviderModels.discoveredCatalog(for: agent)?.labels(for: account)[value], account: account)
    }

    @MainActor private func loadAPIProfiles() async -> [ProviderProfileWire]? {
        let result = await CommandemExec.capture(commandemPath: commandemPath, ["provider", "ls", "--json"])
        guard result.ok,
              let envelope = try? JSONDecoder().decode(ProviderProfilesEnvelope.self, from: Data(result.output.utf8))
        else { return nil }
        return envelope.profiles
    }
}
