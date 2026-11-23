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

    /// Keep requested reasoning explicit in the input area, independently of
    /// the clean tab caption. Unsupported providers never imply an effort knob.
    static func visibleLabel(agent: String, model: String?, effort: String,
                             compact: Bool, showReasoning: Bool = true) -> String {
        let target = ChatTargetCaption.composerLabel(agent: agent, model: model ?? "Default")
        let base = target == ChatTargetCaption.composerLabel(agent: agent, model: "default") ? target + " model" : target
        let levels = ChatEffortPrefs.all(for: agent)
        let selected = effort.isEmpty ? "default" : effort
        let suffix = showReasoning && levels.count > 1 && levels.contains(selected)
            ? " · " + (selected == "default" ? "Default reasoning" : ComposerEffortSliderView.label(selected, agent: agent)) : ""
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
            return "Profile \(account), switching to \(pendingProfile) after the current turn."
        }
        return "Profile \(account)."
    }

    private var accessibilityDescription: String {
        let identity = showsProfiles ? "Agent, model, Profile, and effort" : "Agent, model, and effort"
        let effortDescription = effort.map {
            "Reasoning effort \(ComposerEffortSliderView.label($0.wrappedValue, agent: agent))."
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
               effort.map { "Requested reasoning: " + ComposerEffortSliderView.label($0.wrappedValue, agent: agent) + "." } ?? "",
               "\nChoose agent, Profile, model, reasoning effort and thinking visibility.\nRight-click for Agents & Models Settings."]
            .filter { !$0.isEmpty }.joined(separator: "\n"))
        .popover(isPresented: $editingModel) { customModelPopover }
        .task(id: agent + "|" + account + "|" + (commandemPath ?? "")) { await syncCatalogs() }
        .task(id: commandemPath ?? "") { await AgentInstallCache.shared.refreshIfStale(commandemPath: commandemPath) }
    }

    private func menuItems() -> [DeferredMenu.Item] {
        var items: [DeferredMenu.Item] = [.init(title: "Agent", isHeader: true)]
        items.append(contentsOf: AgentPickerMenu.items(preferencesRaw: preferencesRaw, selected: agent) { agent = $0 })
        if showsProfiles, let profileItems {
            items.append(.separator)
            items.append(.init(title: "Profile", isHeader: true))
            items.append(contentsOf: profileItems())
        }
        if mode != nil || chat != nil {
            items.append(.separator)
            items.append(contentsOf: Self.accessMenuItems(
                agent: agent, mode: mode, chat: chat, project: project))
        }
        items.append(.separator)
        items.append(.init(title: "Model", isHeader: true))
        let choices = ChatProviderModels.models(for: agent, selected: model,
                                                 preferencesRaw: preferencesRaw, account: account)
        let crossModels = ChatProviderModels.crossAccountModels(for: agent, account: account,
                                                                 preferencesRaw: preferencesRaw)
        let crossByModel = Dictionary(uniqueKeysWithValues: crossModels.map { ($0.model.lowercased(), $0) })
        func modelItem(_ value: String, title: String, crossAccount: String? = nil) -> DeferredMenu.Item {
            let openedAgent = agent
            let openedAccount = account
            var item = DeferredMenu.Item(title: title, checked: value == model) {
                guard agent == openedAgent, (accountSelection?.wrappedValue ?? account) == openedAccount else {
                    ChatTrace.note("MENU-DROPPED model choice \(value): agent or account changed since the menu opened")
                    return
                }
                model = value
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
        if agent == "claude" {
            var labels: [String: String] = [:]
            for alias in ClaudeModelMenu.latestAliases {
                labels[alias] = ClaudeModelCatalog.label(alias, account: account)
            }
            for row in ClaudeModelMenu.rows(choices: choices, selected: model, aliasLabels: labels) {
                switch row {
                case let .heading(title): items.append(.init(title: title, isHeader: true))
                case .separator: items.append(.separator)
                case let .model(id, title, _):
                    if let cross = crossByModel[id.lowercased()] {
                        items.append(modelItem(id, title: cross.menuTitle, crossAccount: cross.account))
                    } else {
                        items.append(modelItem(id, title: title))
                    }
                }
            }
            let shownLower = Set(choices.map { $0.lowercased() })
            for cross in crossModels where !shownLower.contains(cross.model.lowercased()) {
                items.append(modelItem(cross.model, title: cross.menuTitle, crossAccount: cross.account))
            }
        } else {
            let baseSet = Set(ChatProviderModels.baseModels(for: agent, account: account).map { $0.lowercased() })
            for choice in choices {
                if !baseSet.contains(choice.lowercased()),
                   let cross = crossByModel[choice.lowercased()] {
                    items.append(modelItem(choice, title: cross.menuTitle, crossAccount: cross.account))
                } else {
                    items.append(modelItem(choice, title: modelLabel(choice)))
                }
            }
            let shownLower = Set(choices.map { $0.lowercased() })
            for cross in crossModels where !shownLower.contains(cross.model.lowercased()) {
                items.append(modelItem(cross.model, title: cross.menuTitle, crossAccount: cross.account))
            }
        }
        if agent == "claude", let status = claudeCatalog.status(account: account) {
            items.append(.init(title: status, disabled: true))
        }
        if agent == "claude", supportsCustomModel {
            let modelItems = items.drop(while: { !($0.isHeader && $0.title == "Model") })
            let usedTitles = Set(modelItems.filter { $0.action != nil && !$0.disabled }.map(\.title))
            var entryTitle = "Other model…"
            // Literal provider IDs stay unchanged; qualify only the command.
            // Each suffix is distinct, so a finite set of rows cannot trap it.
            while usedTitles.contains(entryTitle) { entryTitle += " (enter ID)" }
            items.append(.init(title: entryTitle) { beginEditingCustomModel() })
        }
        if let effort {
            let admitted = ChatProviderModels.efforts(for: agent, model: model, account: account)
            if ComposerEffortSliderView.supports(agent: agent, levels: admitted) {
                items.append(.separator)
                items.append(.init(title: "Effort", isHeader: true))
                let selectedAgent = agent
                let selectedModel = model
                let selectedAccount = account
                items.append(.custom(title: "Reasoning effort", builder: {
                    ComposerEffortSliderView(agent: selectedAgent, selected: effort.wrappedValue,
                                             readCurrentValue: { effort.wrappedValue }, levels: admitted) { value in
                        // Native menus can outlive an external target change.
                        // Their old vocabulary must not mutate another target.
                        guard agent == selectedAgent, model == selectedModel,
                              (accountSelection?.wrappedValue ?? account) == selectedAccount,
                              ChatProviderModels.efforts(for: selectedAgent, model: selectedModel,
                                                        account: selectedAccount).contains(value) else { return }
                        effort.wrappedValue = value
                    }
                }))
            }
        }
        items.append(.separator)
        items.append(.init(title: "Thinking", isHeader: true))
        items.append(.init(title: "Show thinking updates", checked: ChatAppearancePrefs.showThinking,
                           action: {
            TestPrefsOverride.defaults.set(!ChatAppearancePrefs.showThinking,
                                           forKey: ChatAppearancePrefs.showThinkingKey)
        }, toolTip: "Show or hide available thinking updates in all chats. This does not turn model reasoning on or off."))
        if supportsCustomModel, agent != "claude" {
            items.append(.init(title: "Other model…") {
                beginEditingCustomModel()
            })
        }
        if agent == "local" {
            items.append(.init(title: "Refresh models",
                                disabled: !localRefreshAction.canRefresh(commandemPath: commandemPath)) {
                _ = localRefreshAction.refresh(commandemPath: commandemPath)
            })
        } else if let catalog = ChatProviderModels.discoveredCatalog(for: agent) {
            items.append(.init(title: catalog.statusText(for: account), disabled: true))
            items.append(.init(title: "Refresh models", disabled: catalog.isRefreshing(for: account) || commandemPath == nil) {
                Task { await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath, force: true) }
            })
        }
        if canHandoff, let onHandoff {
            let others = choices.filter { $0 != model }
            if !others.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Continue this conversation with…",
                                    submenu: others.map { value in
                    .init(title: modelLabel(value)) {
                        onHandoff(value)
                    }
                }))
            }
        }
        if let chat {
            items.append(.separator)
            items.append(contentsOf: ComposerControlsCluster.autoContinueItems(chat: chat, model: commandemModel))
        }
        return items
    }

    static func accessMenuItems(agent: String, mode: Binding<String>?, chat: CommandemChat?,
                                project: String? = nil,
                                onApplied: ((String) -> Void)? = nil) -> [DeferredMenu.Item] {
        let fallback = mode?.wrappedValue ?? ChatModePrefs.globalMode(for: agent)
        let effective = chat?.effectiveAccessMode(fallback: fallback, agent: agent)
            ?? ChatModePrefs.effective(fallback, agent: agent)
        let currentLabel = ChatModePrefs.providerLabel(effective, agent: agent)
        var items: [DeferredMenu.Item] = [
            .init(title: "Access: \(currentLabel)", isHeader: true),
        ]
        for m in ChatModePrefs.modes(for: agent) {
            if let reason = ChatModePrefs.unavailableReason(for: m, agent: agent) {
                items.append(.init(title: "Plan unavailable", disabled: true, toolTip: reason))
                items.append(.init(title: reason, disabled: true))
                continue
            }
            let label = ChatModePrefs.providerLabel(m, agent: agent)
            items.append(.init(
                title: label,
                checked: m == effective,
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
