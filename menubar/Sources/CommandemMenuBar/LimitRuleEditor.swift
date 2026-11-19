import SwiftUI

/// The one quota-rule editor, shared by Settings (all projects) and the
/// per-project Config form. It renders the Go rule's JSON strings through
/// `LimitRuleModel`; it owns no validation, precedence or persistence.
struct LimitRuleEditor<Trailing: View>: View {
    @Binding var limits: ManifestFields.Limits
    /// Project Config can inherit every field; the global editor cannot.
    let allowInherit: Bool
    let commandemPath: String?
    /// Go's message from the last save, routed to the control it names.
    var saveError: String? = nil
    var choicesOverride: FallbackChoices? = nil
    var knownWindowsOverride: [String]? = nil
    @ViewBuilder var trailing: () -> Trailing

    @State private var chain: [FallbackRow]
    @State private var windows: [WindowRow]
    @State private var customWait: Bool
    @State private var loadedChoices = FallbackChoices()
    @State private var loadedWindows: [String] = []

    init(limits: Binding<ManifestFields.Limits>, allowInherit: Bool, commandemPath: String?,
         saveError: String? = nil, choicesOverride: FallbackChoices? = nil,
         knownWindowsOverride: [String]? = nil,
         @ViewBuilder trailing: @escaping () -> Trailing) {
        _limits = limits
        self.allowInherit = allowInherit
        self.commandemPath = commandemPath
        self.saveError = saveError
        self.choicesOverride = choicesOverride
        self.knownWindowsOverride = knownWindowsOverride
        self.trailing = trailing
        let value = limits.wrappedValue
        _chain = State(initialValue: FallbackRow.rows(from: value.failover))
        _windows = State(initialValue: WindowRow.rows(from: value.windows,
                                                       known: knownWindowsOverride ?? []))
        _customWait = State(initialValue: LimitRuleModel.waitSelection(
            value.wait_max, allowInherit: allowInherit, customRequested: false) == .custom)
    }

    private var choices: FallbackChoices { choicesOverride ?? loadedChoices }
    private var knownWindows: [String] { knownWindowsOverride ?? loadedWindows }
    private var errorField: LimitRuleModel.ErrorField? {
        guard let saveError, !saveError.isEmpty else { return nil }
        return LimitRuleModel.errorField(saveError)
    }
    private var showsChain: Bool {
        limits.on_exhausted == "failover" || windows.contains { $0.action == "failover" }
    }

    var body: some View {
        Group {
            Picker("When provider quota is exhausted", selection: $limits.on_exhausted) {
                if allowInherit { Text("Inherit").tag("") }
                ForEach(LimitRuleModel.actions, id: \.value) { Text($0.label).tag($0.value) }
                if !isKnownAction(limits.on_exhausted), !limits.on_exhausted.isEmpty {
                    Text("Other: \(limits.on_exhausted)").tag(limits.on_exhausted)
                }
            }
            .accessibilityLabel("When provider quota is exhausted")

            waitControls

            if showsChain {
                chainSection
                Picker("After the fallback chain", selection: $limits.then) {
                    if allowInherit { Text("Inherit").tag("") }
                    ForEach(LimitRuleModel.thenActions, id: \.value) { Text($0.label).tag($0.value) }
                    if !["", "queue", "stop"].contains(limits.then) {
                        Text("Other: \(limits.then)").tag(limits.then)
                    }
                }
                .accessibilityLabel("After the fallback chain")
                fieldError(.then)
            }

            windowsSection
            trailing()
            Text(previewText)
                .font(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel("Rule summary: \(previewText)")
                .accessibilityIdentifier("limit-rule-preview")
        }
        .task(id: commandemPath ?? "") { await loadVocabulary() }
        .onChange(of: chain) { _, rows in
            let links = FallbackRow.links(from: rows)
            if links != limits.failover { limits.failover = links }
        }
        .onChange(of: limits.failover) { _, links in
            if links != FallbackRow.links(from: chain) { chain = FallbackRow.rows(from: links) }
        }
        .onChange(of: windows) { _, rows in
            let map = WindowRow.map(from: rows)
            if map != limits.windows { limits.windows = map }
        }
        .onChange(of: limits.windows) { _, map in
            if map != WindowRow.map(from: windows) {
                windows = WindowRow.rows(from: map, known: knownWindows)
            }
        }
        .onChange(of: loadedWindows) { _, known in
            windows = WindowRow.rows(from: limits.windows, known: known)
        }
    }

    private func isKnownAction(_ value: String) -> Bool {
        LimitRuleModel.actions.contains { $0.value == value }
    }

    // MARK: Preview

    private var previewText: String {
        var labels = LimitRuleModel.Labels()
        let catalogue = choices
        labels.link = { row in
            if let name = catalogue.label(kind: row.kind, value: row.value) {
                let short = name.replacingOccurrences(of: " (latest)", with: "")
                return row.kind == .account ? "the \(short) account" : short
            }
            return row.kind == .account ? "the \(row.value) account" : row.value
        }
        return LimitRuleModel.preview(onExhausted: limits.on_exhausted, waitMax: limits.wait_max,
                                      then: limits.then, links: chain, windows: windows, labels: labels)
    }

    // MARK: Maximum wait

    private var waitSelection: LimitRuleModel.WaitSelection {
        LimitRuleModel.waitSelection(limits.wait_max, allowInherit: allowInherit, customRequested: customWait)
    }

    private var waitTag: Binding<String> {
        Binding(
            get: {
                switch waitSelection {
                case .inherit: return "inherit"
                case .preset(let value): return "preset:\(value)"
                case .custom: return "custom"
                }
            },
            set: { tag in
                if tag == "inherit" { customWait = false; limits.wait_max = "" }
                else if tag == "custom" { customWait = true }
                else if tag.hasPrefix("preset:") {
                    customWait = false
                    limits.wait_max = String(tag.dropFirst("preset:".count))
                }
            })
    }

    @ViewBuilder private var waitControls: some View {
        Picker("Maximum wait", selection: waitTag) {
            if allowInherit { Text("Inherit").tag("inherit") }
            ForEach(LimitRuleModel.waitPresets, id: \.value) { Text($0.label).tag("preset:\($0.value)") }
            Text("Custom\u{2026}").tag("custom")
        }
        .accessibilityLabel("Maximum wait")
        if waitSelection == .custom {
            TextField("Custom maximum wait", text: $limits.wait_max, prompt: Text("for example 90m or 36h"))
                .accessibilityLabel("Custom maximum wait")
        }
        fieldError(.waitMax)
    }

    // MARK: Fallback chain

    @ViewBuilder private var chainSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Fallback chain").font(.subheadline.weight(.medium))
            Text(LimitRuleModel.chatNote)
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if chain.isEmpty {
                Text("No fallbacks yet. Each one is tried in order when the provider runs out.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(chain.enumerated()), id: \.element.id) { index, row in
                chainRow(index: index, row: row)
            }
            Menu {
                Button("Model") { addFallback(.model) }
                Button("Account") { addFallback(.account) }
                Button("Agent") { addFallback(.agent) }
            } label: {
                Label("Add fallback", systemImage: "plus.circle")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .accessibilityLabel("Add fallback")
            fieldError(.failover)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Fallback chain")
    }

    private func chainRow(index: Int, row: FallbackRow) -> some View {
        let ordinal = index + 1
        return HStack(spacing: 6) {
            if row.kind == .other {
                Text("Other").foregroundStyle(.secondary)
                    .frame(width: 100, alignment: .leading)
                TextField("Link", text: valueBinding(row.id), prompt: Text("kind:value"))
                    .labelsHidden()
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityLabel("Fallback \(ordinal) link text")
            } else {
                Picker("Kind", selection: kindBinding(row.id)) {
                    Text("Model").tag(FallbackRow.Kind.model)
                    Text("Account").tag(FallbackRow.Kind.account)
                    Text("Agent").tag(FallbackRow.Kind.agent)
                }
                .labelsHidden()
                .frame(width: 100, alignment: .leading)
                .accessibilityLabel("Fallback \(ordinal) kind")
                valueMenu(row: row, ordinal: ordinal)
            }
            Button { chain = row.moved(in: chain, by: -1) } label: { Image(systemName: "chevron.up") }
                .disabled(index == 0)
                .help("Move up")
                .accessibilityLabel("Move fallback \(ordinal) up")
            Button { chain = row.moved(in: chain, by: 1) } label: { Image(systemName: "chevron.down") }
                .disabled(index == chain.count - 1)
                .help("Move down")
                .accessibilityLabel("Move fallback \(ordinal) down")
            Button { chain.removeAll { $0.id == row.id } } label: { Image(systemName: "minus.circle") }
                .help("Remove")
                .accessibilityLabel("Remove fallback \(ordinal)")
        }
        .buttonStyle(.borderless)
    }

    @ViewBuilder private func valueMenu(row: FallbackRow, ordinal: Int) -> some View {
        let binding = valueBinding(row.id)
        switch row.kind {
        case .model:
            Picker("Model", selection: binding) {
                if row.value.isEmpty { Text("Choose\u{2026}").tag("") }
                ForEach(choices.models) { group in
                    Section(group.title) {
                        ForEach(group.models) { Text($0.label).tag($0.value) }
                    }
                }
                if !row.value.isEmpty, choices.label(kind: .model, value: row.value) == nil {
                    Text(row.value).tag(row.value)
                }
            }
            .labelsHidden().frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityLabel("Fallback \(ordinal) model")
        case .account:
            Picker("Account", selection: binding) {
                if row.value.isEmpty { Text("Choose\u{2026}").tag("") }
                ForEach(choices.accounts) { Text($0.label).tag($0.value) }
                if !row.value.isEmpty, choices.label(kind: .account, value: row.value) == nil {
                    Text(row.value).tag(row.value)
                }
            }
            .labelsHidden().frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityLabel("Fallback \(ordinal) account")
        case .agent:
            Picker("Agent", selection: binding) {
                if row.value.isEmpty { Text("Choose\u{2026}").tag("") }
                ForEach(choices.agents) { Text($0.label).tag($0.value) }
                if !row.value.isEmpty, choices.label(kind: .agent, value: row.value) == nil {
                    Text(row.value).tag(row.value)
                }
            }
            .labelsHidden().frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityLabel("Fallback \(ordinal) agent")
        case .other:
            EmptyView()
        }
    }

    private func valueBinding(_ id: UUID) -> Binding<String> {
        Binding(
            get: { chain.first { $0.id == id }?.value ?? "" },
            set: { new in
                if let i = chain.firstIndex(where: { $0.id == id }) { chain[i].value = new }
            })
    }

    private func kindBinding(_ id: UUID) -> Binding<FallbackRow.Kind> {
        Binding(
            get: { chain.first { $0.id == id }?.kind ?? .model },
            set: { new in
                guard let i = chain.firstIndex(where: { $0.id == id }), chain[i].kind != new else { return }
                chain[i].kind = new
                chain[i].value = firstValue(for: new)
            })
    }

    private func firstValue(for kind: FallbackRow.Kind) -> String {
        switch kind {
        case .model: return choices.models.first?.models.first?.value ?? ""
        case .account: return choices.accounts.first?.value ?? ""
        case .agent: return choices.agents.first?.value ?? ""
        case .other: return ""
        }
    }

    private func addFallback(_ kind: FallbackRow.Kind) {
        chain.append(FallbackRow(kind: kind, value: firstValue(for: kind)))
    }

    // MARK: Window overrides

    @ViewBuilder private var windowsSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Window overrides").font(.subheadline.weight(.medium))
            if windows.isEmpty {
                Text("None. Every limit window follows the rule above.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(Array(windows.enumerated()), id: \.element.id) { index, row in
                windowRow(index: index, row: row)
            }
            Menu {
                ForEach(unusedWindows, id: \.self) { key in
                    Button(LimitRuleModel.windowLabel(key)) {
                        windows.append(WindowRow(key: key, action: "wait"))
                    }
                }
            } label: {
                Label("Add window override", systemImage: "plus.circle")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .disabled(unusedWindows.isEmpty)
            .accessibilityLabel("Add window override")
            fieldError(.windows)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Window overrides")
    }

    private var unusedWindows: [String] {
        knownWindows.filter { key in !windows.contains { $0.key == key } }
    }

    private func windowRow(index: Int, row: WindowRow) -> some View {
        let ordinal = index + 1
        let isKnown = knownWindows.contains(row.key)
        return HStack(spacing: 6) {
            if isKnown {
                Picker("Window", selection: windowKeyBinding(row.id)) {
                    ForEach(windowChoices(for: row), id: \.self) { key in
                        Text(LimitRuleModel.windowLabel(key)).tag(key)
                    }
                }
                .labelsHidden()
                .frame(width: 150, alignment: .leading)
                .accessibilityLabel("Override \(ordinal) window")
            } else {
                Text("Other: \(row.key)").foregroundStyle(.secondary).lineLimit(1)
                    .frame(width: 150, alignment: .leading)
                    .accessibilityLabel("Override \(ordinal) window, other: \(row.key)")
            }
            Picker("Action", selection: windowActionBinding(row.id)) {
                ForEach(LimitRuleModel.actions, id: \.value) { Text($0.label).tag($0.value) }
                if !isKnownAction(row.action) { Text("Other: \(row.action)").tag(row.action) }
            }
            .labelsHidden()
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityLabel("Override \(ordinal) action")
            Button { windows.removeAll { $0.id == row.id } } label: { Image(systemName: "minus.circle") }
                .buttonStyle(.borderless)
                .help("Remove")
                .accessibilityLabel("Remove override \(ordinal)")
        }
    }

    private func windowChoices(for row: WindowRow) -> [String] {
        knownWindows.filter { key in key == row.key || !windows.contains { $0.key == key } }
    }

    private func windowKeyBinding(_ id: UUID) -> Binding<String> {
        Binding(
            get: { windows.first { $0.id == id }?.key ?? "" },
            set: { new in if let i = windows.firstIndex(where: { $0.id == id }) { windows[i].key = new } })
    }

    private func windowActionBinding(_ id: UUID) -> Binding<String> {
        Binding(
            get: { windows.first { $0.id == id }?.action ?? "" },
            set: { new in if let i = windows.firstIndex(where: { $0.id == id }) { windows[i].action = new } })
    }

    // MARK: Errors and data

    @ViewBuilder private func fieldError(_ field: LimitRuleModel.ErrorField) -> some View {
        if errorField == field, let saveError {
            Text(saveError)
                .font(.caption).foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel("Error: \(saveError)")
        }
    }

    private struct VocabularyEnvelope: Decodable { let known_windows: [String]? }

    private func loadVocabulary() async {
        if choicesOverride == nil {
            await FallbackChoicesSource.refreshProfiles(commandemPath: commandemPath)
            loadedChoices = FallbackChoicesSource.current()
        }
        if knownWindowsOverride == nil {
            let result = await CommandemExec.capture(commandemPath: commandemPath, ["limits", "--json"])
            if result.ok, let data = result.output.data(using: .utf8),
               let decoded = try? JSONDecoder().decode(VocabularyEnvelope.self, from: data) {
                loadedWindows = decoded.known_windows ?? []
            }
        }
    }
}

/// Collects the value-menu data from stores the app already keeps. Reads only
/// in-memory caches; the account refresh runs from a `.task`, never a render.
enum FallbackChoicesSource {
    private static let modelProviders = ["claude", "codex", "gemini"]

    @MainActor static func refreshProfiles(commandemPath: String?) async {
        for provider in AgentAccountProfiles.supportedProviders {
            await AgentAccountProfiles.refresh(provider, commandemPath: commandemPath)
        }
        await ChatProviderModels.refreshCatalogue(agent: "codex", commandemPath: commandemPath)
    }

    @MainActor static func current() -> FallbackChoices {
        var result = FallbackChoices()
        for provider in modelProviders {
            let models = ChatProviderModels.models(for: provider).filter { $0 != "default" }
            guard !models.isEmpty else { continue }
            result.models.append(.init(
                agent: provider, title: ChatAgentPrefs.label(provider),
                models: models.map { .init(value: $0, label: ChatProviderModels.label($0, agent: provider)) }))
        }
        var seen = Set<String>()
        for provider in AgentAccountProfiles.supportedProviders {
            for account in AgentAccountProfiles.accounts(for: provider) where seen.insert(account.name).inserted {
                result.accounts.append(.init(value: account.name, label: account.name))
            }
        }
        let accountsFor = { (agent: String) in
            AgentAccountProfiles.supports(agent)
                ? AgentAccountProfiles.accounts(for: agent).map(\.name).filter { $0 != "default" } : []
        }
        for agent in AgentModelPreferences.orderedAgents() where ChatAgentPrefs.builtIn.contains(agent) {
            guard AgentInstallCache.shared.isInstalled(agent) != false else { continue }
            let name = ChatAgentPrefs.label(agent)
            result.agents.append(.init(value: agent, label: name))
            for account in accountsFor(agent) {
                result.agents.append(.init(value: FallbackRow.agentValue(agent: agent, account: account),
                                           label: "\(name) (\(account))"))
            }
        }
        return result
    }
}
