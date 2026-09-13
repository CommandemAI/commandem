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

    // One disk read per app launch; never perform file IO at token-render rate.
    static let codexModels: [String] = {
        let home = ProcessInfo.processInfo.environment["CODEX_HOME"].map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex")
        guard let data = try? Data(contentsOf: home.appendingPathComponent("models_cache.json")) else { return [] }
        return decode(data)
    }()

    static func models(for agent: String, selected: String = "default") -> [String] {
        var result = agent == "claude" ? ChatModelPrefs.all
            : ["default"] + (agent == "codex" ? codexModels : [])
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
    @State private var editingModel = false
    @State private var customModel = ""

    var body: some View {
        HStack {
            Picker("Agent", selection: $agent) {
                ForEach(ChatAgentPrefs.all, id: \.self) { Text(ChatAgentPrefs.label($0)).tag($0) }
            }
            .frame(maxWidth: 150)
            Picker("Model", selection: $model) {
                ForEach(ChatProviderModels.models(for: agent, selected: model), id: \.self) {
                    Text(ChatProviderModels.label($0, agent: agent)).tag($0)
                }
            }
            .frame(maxWidth: 240)
            if agent == "codex" || agent == "gemini" {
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
            Spacer(minLength: 0)
        }
        .font(.caption)
        .padding(8)
    }

    private func applyCustomModel() {
        let value = customModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return }
        model = value
        editingModel = false
    }
}
