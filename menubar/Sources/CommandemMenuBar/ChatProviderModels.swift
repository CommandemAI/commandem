import Foundation
import SwiftUI

private struct ChatAgentNameKey: EnvironmentKey {
    static let defaultValue = "Assistant"
}

extension EnvironmentValues {
    var chatAgentName: String {
        get { self[ChatAgentNameKey.self] }
        set { self[ChatAgentNameKey.self] = newValue }
    }
}

/// Codex owns model availability. Read its local discovery cache instead of
/// shipping a second catalog that drifts from the signed-in account.
enum ChatProviderModels {
    struct Catalog: Decodable {
        struct Model: Decodable {
            let slug: String
            let visibility: String?
            struct Reasoning: Decodable { let effort: String }
            let supported_reasoning_levels: [Reasoning]?
        }
        let models: [Model]
    }

    static func decode(_ data: Data) -> [String] {
        guard let catalog = try? JSONDecoder().decode(Catalog.self, from: data) else { return [] }
        var seen = Set<String>()
        return catalog.models.filter {
            $0.visibility != "hide" && !$0.slug.isEmpty && seen.insert($0.slug).inserted
        }.map(\.slug)
    }

    // Seeded synchronously from the local cache at launch (cheap, keeps the
    // first paint populated), then REFRESHED through the Go contract
    // (`commandem model --agent codex --json`, phase 395.4) whenever the
    // provider picker shows codex -- so the list is no longer frozen at
    // whatever the file held at process start (provider-audit finding 7),
    // and every client shares the CLI's catalog read. Main-actor: readers
    // are SwiftUI bodies; never perform file IO at token-render rate.
    @MainActor private(set) static var codexModels: [String] = {
        let home = ProcessInfo.processInfo.environment["CODEX_HOME"].map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex")
        guard let data = try? Data(contentsOf: home.appendingPathComponent("models_cache.json")) else { return [] }
        return decode(data)
    }()

    static func decodeEfforts(_ data: Data) -> [String: [String]] {
        guard let catalog = try? JSONDecoder().decode(Catalog.self, from: data) else { return [:] }
        var result: [String: [String]] = [:]
        for model in catalog.models where model.visibility != "hide" && !model.slug.isEmpty {
            result[model.slug] = model.supported_reasoning_levels?.map(\.effort).filter { !$0.isEmpty }
        }
        return result
    }
    @MainActor private(set) static var codexEfforts: [String: [String]] = {
        let home = ProcessInfo.processInfo.environment["CODEX_HOME"].map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex")
        guard let data = try? Data(contentsOf: home.appendingPathComponent("models_cache.json")) else { return [:] }
        return decodeEfforts(data)
    }()
    @MainActor static func efforts(for agent: String, model: String) -> [String] {
        guard agent == "codex" else { return ChatEffortPrefs.all(for: agent) }
        guard let values = codexEfforts[model], !values.isEmpty else {
            let common = codexEfforts.values.reduce(Set(ChatEffortPrefs.codexAll)) { $0.intersection($1) }
            return ["default"] + ChatEffortPrefs.codexAll.filter { $0 != "default" && common.contains($0) }
        }
        return ["default"] + values
    }

    /// The CLI wire shape ({"agent","models","fetched_at"}); pure for tests.
    static func decodeWire(_ data: Data) -> [String]? {
        struct Wire: Decodable { let models: [String] }
        return (try? JSONDecoder().decode(Wire.self, from: data))?.models
    }

    /// The LOCAL server's live catalog (phase 412). Nothing to seed from disk
    /// -- the server is the source of truth and refreshLocal fills it when
    /// the picker shows the agent.
    @MainActor private(set) static var localModels: [String] = []

    @MainActor private static var lastCodexRefresh: Date?
    @MainActor private static var codexRefreshInFlight = false
    @MainActor private static var lastLocalRefresh: Date?
    @MainActor private static var localRefreshInFlight = false

    /// The local twin of refreshCodex, through the same Go contract
    /// (`model --agent local --json`). Same discipline: one in flight, one
    /// per minute, a failed shell keeps the current list.
    @MainActor static func refreshLocal(commandemPath: String?) async {
        guard let commandemPath, !localRefreshInFlight else { return }
        if let last = lastLocalRefresh, Date().timeIntervalSince(last) < 60 { return }
        localRefreshInFlight = true
        defer { localRefreshInFlight = false }
        lastLocalRefresh = Date()
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["model", "--agent", "local", "--json"])
        guard result.ok, let fresh = decodeWire(Data(result.output.utf8)),
              !fresh.isEmpty, fresh != localModels else { return }
        localModels = fresh
    }

    /// Refresh the codex catalog through the Go-owned contract. At most one
    /// in flight; at most one per minute (the vendor cache itself changes
    /// rarely -- this exists so a list fetched after launch is SEEN without
    /// an app restart, not to poll). A failed shell keeps the current list.
    @MainActor static func refreshCodex(commandemPath: String?, force: Bool = false) async {
        guard let commandemPath, !codexRefreshInFlight else { return }
        if !force, let last = lastCodexRefresh, Date().timeIntervalSince(last) < 60 { return }
        codexRefreshInFlight = true
        defer { codexRefreshInFlight = false }
        lastCodexRefresh = Date()
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["model", "--agent", "codex", "--json"])
        guard result.ok, let fresh = decodeWire(Data(result.output.utf8)), !fresh.isEmpty else { return }
        struct Wire: Decodable { let efforts: [String: [String]]? }
        if let wire = try? JSONDecoder().decode(Wire.self, from: Data(result.output.utf8)), let efforts = wire.efforts { codexEfforts = efforts }
        codexModels = fresh
    }

    @MainActor
    static func models(for agent: String, selected: String = "default") -> [String] {
        var result: [String]
        switch agent {
        case "claude": result = ChatModelPrefs.all
        case "codex": result = ["default"] + codexModels
        case "local": result = ["default"] + localModels
        default: result = ["default"]
        }
        if !selected.isEmpty && !result.contains(selected) { result.append(selected) }
        return result
    }

    static func label(_ model: String, agent: String) -> String {
        if agent == "claude" { return ChatModelPrefs.label(model) }
        return model == "default" ? "\(ChatAgentPrefs.label(agent))'s default" : model
    }
}

/// Keep provider selection visible instead of hiding it in the slash menu.
struct ChatProviderPicker: View {
    @Binding var agent: String
    @Binding var model: String
    // For the codex catalog refresh through the Go contract; nil skips
    // (CommandemExec.capture refuses a nil path cleanly).
    var commandemPath: String? = nil
    var effort: Binding<String>? = nil
    @State private var editingModel = false
    @State private var customModel = ""

    // Native menu-style Pickers can retain their AppKit title color across a
    // nested hosting boundary. Pin the imported palette foreground directly;
    // the visual light-theme audit caught white titles on a pale control.
    private var pickerForeground: Color {
        ThemeStore.current.map { Color(hex: $0.foreground) } ?? .primary
    }

    var body: some View {
        HStack {
            ProviderSelectionMenu(title: "Agent", selection: $agent,
                                  choices: ChatAgentPrefs.all,
                                  label: ChatAgentPrefs.label, maxWidth: 120,
                                  foreground: pickerForeground)
            ProviderSelectionMenu(title: "Model", selection: $model,
                                  choices: ChatProviderModels.models(for: agent, selected: model),
                                  label: { ChatProviderModels.label($0, agent: agent) },
                                  maxWidth: 190, foreground: pickerForeground)
            if agent == "codex" || agent == "gemini" || agent == "antigravity" {
                Button {
                    customModel = model == "default" ? "" : model
                    editingModel = true
                } label: {
                    Image(systemName: "pencil")
                }
                .buttonStyle(.borderless)
                .help("Enter a \(ChatAgentPrefs.label(agent)) model ID")
                .accessibilityLabel("Enter a \(ChatAgentPrefs.label(agent)) model ID")
                .popover(isPresented: $editingModel) {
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
            }
            if let effort, agent == "codex" || agent == "antigravity" {
                DeferredMenu(title: "Effort: \(effort.wrappedValue)", accessibilityLabel: "Reasoning effort") {
                    ChatProviderModels.efforts(for: agent, model: model).map { value in
                        DeferredMenu.Item(title: value == "default" ? "Provider default" : value.capitalized,
                                          checked: value == effort.wrappedValue) { effort.wrappedValue = value }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .font(.caption)
        .padding(8)
        // Refresh the codex catalog when the picker shows codex (appear or a
        // provider change) -- an event path, not a render path; .task dies
        // with the view and refreshCodex self-limits to one shell per minute.
        .task(id: agent) {
            if agent == "codex" {
                await ChatProviderModels.refreshCodex(commandemPath: commandemPath)
            } else if agent == "local" {
                await ChatProviderModels.refreshLocal(commandemPath: commandemPath)
            }
        }
    }

    private func applyCustomModel() {
        let value = customModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return }
        model = value
        editingModel = false
    }
}

/// Compact menu-backed selector with an explicit label. SwiftUI's native
/// menu-style Picker can preserve a dark title color inside nested
/// NSHostingViews even when its surrounding palette is light; drawing the
/// label here keeps the two provider controls legible in either appearance.
private struct ProviderSelectionMenu: View {
    let title: String
    @Binding var selection: String
    let choices: [String]
    let label: (String) -> String
    let maxWidth: CGFloat
    let foreground: Color

    var body: some View {
        HStack(spacing: 5) {
            Text(title)
            Menu {
                ForEach(choices, id: \.self) { value in
                    Button {
                        selection = value
                    } label: {
                        if selection == value {
                            Text("✓  " + label(value))
                        } else {
                            Text(label(value))
                        }
                    }
                }
            } label: {
                HStack(spacing: 5) {
                    Text(label(selection)).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(.system(size: 8, weight: .semibold))
                }
                .foregroundStyle(foreground)
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .background(Surface.elevated.color ?? Color(nsColor: .controlBackgroundColor),
                            in: RoundedRectangle(cornerRadius: 6))
            }
            .menuStyle(.borderlessButton)
            .accessibilityLabel(title)
        }
        .frame(maxWidth: maxWidth)
    }
}
