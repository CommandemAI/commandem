import SwiftUI

/// Composer redesign (Mission: composer glass-dock + two-tier strip, control-
/// count reduction item 1, owner 2026-10-20): Agent, Model, and Effort merge
/// into ONE pill ("Claude · Opus · High") opening ONE combined picker with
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
    var effort: Binding<String>? = nil
    var account: String = "default"
    /// Supplied by the pane so both Profile triggers share its existing actions.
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
    /// as a "Mode" section inside THIS pill's menu instead -- agent/model/
    /// effort/mode/auto-continue are all "how this turn executes," one
    /// control to open. `mode`/`chat`/`onOpenSecuritySettings` are all
    /// optional so a caller that only wants agent/model/effort (none
    /// exist today, but the type stays usable that way) can omit them.
    var mode: Binding<String>? = nil
    var chat: CommandemChat? = nil
    var commandemModel: CommandemModel? = nil
    var onOpenSecuritySettings: (() -> Void)? = nil

    @ObservedObject private var localRefreshAction = LocalCatalogRefreshAction.shared
    @State private var editingModel = false
    @State private var customModel = ""
    @AppStorage(AgentModelPreferences.key) private var preferencesRaw = ""

    private var supportsCustomModel: Bool {
        agent == "codex" || agent == "gemini" || agent == "antigravity" || agent.hasPrefix("api:")
    }

    private var showsProfiles: Bool {
        AgentAccountProfiles.supports(agent) && profileItems != nil
    }

    private var showsEffort: Bool {
        effort != nil && (agent == "codex" || agent == "antigravity" || agent == "claude" || agent.isEmpty)
    }

    /// Pure, so the three-part merge is testable without rendering.
    /// Coordinator review round 4 (2026-10-21, live-capture evidence): a
    /// default value spelled its own long name ("Claude · Claude's
    /// default · Provider default"), which truncated to an unreadable
    /// "Claude · Claude's default · Provi…" in the real app against real
    /// (mostly-default) data -- the off-screen fixtures never exercised a
    /// default model/effort, so round 1-3 review never saw it. The chip
    /// now shows ONLY the parts that differ from a default: a default
    /// model or effort is OMITTED here (nil), not spelled out -- the full
    /// detail (including "Provider default") still lives in the tooltip
    /// (`.help`) and the menu's own checked rows, so nothing is lost, just
    /// not duplicated onto the idle chip.
    static func combinedLabel(agentLabel: String, modelLabel: String?, effortLabel: String?) -> String {
        var parts = [agentLabel]
        if let modelLabel { parts.append(modelLabel) }
        if let effortLabel { parts.append(effortLabel) }
        return parts.joined(separator: " · ")
    }

    /// The VISIBLE chip label: default parts collapse away (round 4 fix).
    private var combinedLabel: String {
        let modelLabel: String? = model == "default"
            ? nil
            : ChatProviderModels.label(model, agent: agent, preferencesRaw: preferencesRaw)
        let effortLabel: String? = (showsEffort && effort!.wrappedValue != "default")
            ? ChatEffortPrefs.label(effort!.wrappedValue)
            : nil
        return Self.combinedLabel(agentLabel: ChatAgentPrefs.label(agent), modelLabel: modelLabel,
                                   effortLabel: effortLabel)
    }

    /// The FULL label, defaults spelled out -- used only for the tooltip
    /// and accessibility label, never the on-screen chip text, so a
    /// VoiceOver user or a hover still gets the complete picture the
    /// collapsed chip intentionally omits.
    private var fullLabel: String {
        let modelLabel = ChatProviderModels.label(model, agent: agent, preferencesRaw: preferencesRaw)
        let effortLabel: String? = showsEffort
            ? (effort!.wrappedValue == "default" ? "Provider default" : ChatEffortPrefs.label(effort!.wrappedValue))
            : nil
        return Self.combinedLabel(agentLabel: ChatAgentPrefs.label(agent), modelLabel: modelLabel,
                                   effortLabel: effortLabel)
    }

    var body: some View {
        DeferredMenu(title: compact ? "" : ChatPaneView.compactHeaderValue(combinedLabel, cap: 34),
                     symbolName: "sparkles",
                     accessibilityLabel: showsProfiles
                         ? "Agent, model, effort, and Profile: \(fullLabel)"
                         : "Agent, model, and effort: \(fullLabel)",
                     tint: ComposerChip.foreground,
                     density: ControlDensityPrefs.current,
                     contextItems: contextItems) {
            menuItems()
        }
        .fixedSize()
        .composerChip()
        .help("\(fullLabel). Right-click for Agents & Models Settings.")
        .popover(isPresented: $editingModel) { customModelPopover }
        .task(id: agent + "|" + account) { await syncCatalogs() }
    }

    private func menuItems() -> [DeferredMenu.Item] {
        var items: [DeferredMenu.Item] = [.init(title: "Agent", isHeader: true)]
        for a in AgentModelPreferences.visibleAgents(raw: preferencesRaw, selected: agent) {
            items.append(.init(title: ChatAgentPrefs.label(a), checked: a == agent) { agent = a })
        }
        if showsProfiles, let profileItems {
            items.append(.separator)
            items.append(.init(title: "Profile", isHeader: true))
            items.append(contentsOf: profileItems())
        }
        items.append(.separator)
        items.append(.init(title: "Model", isHeader: true))
        let choices = ChatProviderModels.models(for: agent, selected: model,
                                                 preferencesRaw: preferencesRaw, account: account)
        for value in choices {
            var item = DeferredMenu.Item(
                title: ChatProviderModels.label(value, agent: agent, preferencesRaw: preferencesRaw),
                checked: value == model) { model = value }
            if agent == "local", value != "default" {
                item.symbolName = LocalModelBadge.symbolName
                item.symbolAccessibilityLabel = LocalModelBadge.accessibilityLabel
                item.toolTip = LocalModelBadge.tooltip
            }
            items.append(item)
        }
        if supportsCustomModel {
            items.append(.init(title: "Enter Custom \(ChatAgentPrefs.label(agent)) Model…") {
                beginEditingCustomModel()
            })
        }
        if agent == "local" {
            items.append(.init(title: "Refresh models",
                                disabled: !localRefreshAction.canRefresh(commandemPath: commandemPath)) {
                _ = localRefreshAction.refresh(commandemPath: commandemPath)
            })
        }
        if canHandoff, let onHandoff {
            let others = choices.filter { $0 != model }
            if !others.isEmpty {
                items.append(.separator)
                items.append(.init(title: "Continue this conversation with…",
                                    submenu: others.map { value in
                    .init(title: ChatProviderModels.label(value, agent: agent, preferencesRaw: preferencesRaw)) {
                        onHandoff(value)
                    }
                }))
            }
        }
        if showsEffort, let effort {
            items.append(.separator)
            items.append(.init(title: "Effort", isHeader: true))
            for e in ChatProviderModels.efforts(for: agent, model: model, account: account) {
                items.append(.init(title: e == "default" ? "Provider default" : ChatEffortPrefs.label(e),
                                    checked: e == effort.wrappedValue) { effort.wrappedValue = e })
            }
        }
        if let mode, let chat {
            items.append(.separator)
            items.append(.init(title: "Mode", isHeader: true))
            for m in ChatModePrefs.modes(for: agent) {
                items.append(.init(
                    title: "\(ChatModePrefs.providerLabel(m, agent: agent)) — \(ChatModePrefs.providerDescription(m, agent: agent))",
                    checked: m == ChatModePrefs.effective(mode.wrappedValue, agent: agent)) { mode.wrappedValue = m })
            }
            items.append(.separator)
            items.append(contentsOf: ComposerControlsCluster.autoContinueItems(chat: chat, model: commandemModel))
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
        let value = customModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return }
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
        if agent == "codex" {
            await ChatProviderModels.refreshCodex(commandemPath: commandemPath, account: account)
        } else if agent == "local" {
            await ChatProviderModels.refreshLocal(commandemPath: commandemPath)
        }
    }

    @MainActor private func loadAPIProfiles() async -> [ProviderProfileWire]? {
        let result = await CommandemExec.capture(commandemPath: commandemPath, ["provider", "ls", "--json"])
        guard result.ok,
              let envelope = try? JSONDecoder().decode(ProviderProfilesEnvelope.self, from: Data(result.output.utf8))
        else { return nil }
        return envelope.profiles
    }
}
