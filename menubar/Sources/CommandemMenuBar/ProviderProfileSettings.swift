import Security
import SwiftUI

struct ProviderProfileWire: Codable, Identifiable, Equatable {
    struct Capabilities: Codable, Equatable {
        var streaming = false
        var tools = false
    }
    var name: String
    var family: String
    var baseURL: String
    var credentialRef: String
    var headers: [String: String]
    var models: [String]
    var defaultModel: String
    var capabilities: Capabilities
    var id: String { name }

    enum CodingKeys: String, CodingKey {
        case name, family, headers, models, capabilities
        case baseURL = "base_url"
        case credentialRef = "credential_ref"
        case defaultModel = "default_model"
    }
}

struct ProviderProfilesEnvelope: Codable {
    var profiles: [ProviderProfileWire]
}

struct ProviderProfileDraft: Equatable {
    enum CredentialMode: String, CaseIterable { case none, environment, keychain }
    var name = ""
    var family = "openai-compatible"
    var baseURL = ""
    var credentialMode: CredentialMode = .none
    var credentialName = ""
    var secret = ""
    var defaultModel = ""
    var headersText = ""
	var streaming = true
	var tools = false

    init() {}
    init(_ profile: ProviderProfileWire) {
        name = profile.name
        family = profile.family
        baseURL = profile.baseURL
        defaultModel = profile.defaultModel
		streaming = profile.capabilities.streaming
		tools = profile.capabilities.tools
        headersText = profile.headers.sorted { $0.key < $1.key }
            .map { "\($0.key)=\($0.value)" }.joined(separator: "\n")
        if profile.credentialRef.hasPrefix("keychain:") {
            credentialMode = .keychain
            credentialName = String(profile.credentialRef.dropFirst("keychain:".count))
        } else if !profile.credentialRef.isEmpty {
            credentialMode = .environment
            credentialName = profile.credentialRef
        }
    }

    var credentialReference: String {
        let value = credentialName.trimmingCharacters(in: .whitespacesAndNewlines)
        switch credentialMode {
        case .none: return ""
        case .environment: return value
        case .keychain: return value.isEmpty ? "" : "keychain:\(value)"
        }
    }

    func cliArguments() -> [String] {
        var args = ["provider", "add", name.trimmingCharacters(in: .whitespacesAndNewlines),
                    "--family", family,
                    "--url", baseURL.trimmingCharacters(in: .whitespacesAndNewlines),
                    "--credential-ref", credentialReference,
                    "--default-model", defaultModel.trimmingCharacters(in: .whitespacesAndNewlines),
					"--streaming=\(streaming)",
					"--tools=\(tools)",
                    "--json"]
        for line in headersText.split(whereSeparator: \.isNewline) {
            let header = line.trimmingCharacters(in: .whitespacesAndNewlines)
            if !header.isEmpty { args += ["--header", header] }
        }
        return args
    }
}

enum ProviderProfileKeychain {
    static let service = "com.commandem.provider"

    /// Store through Security.framework so the value never enters argv,
    /// UserDefaults, providers.toml, or a subprocess log.
    static func store(_ value: String, item: String) -> String? {
        guard !value.isEmpty, !item.isEmpty, let data = value.data(using: .utf8) else {
            return "The Keychain item and secret must be non-empty."
        }
        let identity: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: item,
        ]
        let update = [kSecValueData as String: data]
        var status = SecItemUpdate(identity as CFDictionary, update as CFDictionary)
        if status == errSecItemNotFound {
            var add = identity
            add[kSecValueData as String] = data
            add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
            status = SecItemAdd(add as CFDictionary, nil)
        }
        return status == errSecSuccess ? nil : "Keychain rejected the credential (OSStatus \(status))."
    }
}

struct ProviderProfilesSettingsPane: View {
    let commandemPath: String?

    @State private var profiles: [ProviderProfileWire] = []
    @State private var selectedName = ""
    @State private var draft = ProviderProfileDraft()
    @State private var busy = false
    @State private var status = ""
    @State private var pendingDelete: ProviderProfileWire?
    @AppStorage(AgentModelPreferences.key) private var preferencesRaw = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            GroupBox("Named API providers") {
                VStack(alignment: .leading, spacing: 10) {
                    if profiles.isEmpty {
                        ContentUnavailableView("No API profiles", systemImage: "network",
                                               description: Text("Add an OpenAI-compatible endpoint. Credentials stay in an environment variable or Keychain."))
                            .frame(maxWidth: .infinity, minHeight: 120)
                    } else {
                        ForEach(profiles) { profile in
                            Button { select(profile) } label: {
                                HStack {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(profile.name).fontWeight(.semibold)
                                        Text("\(profile.family) · \(profile.defaultModel.isEmpty ? "model not set" : profile.defaultModel)")
                                            .font(.caption).foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                    if selectedName == profile.name { Image(systemName: "checkmark.circle.fill") }
                                }
                                .padding(8)
                                .background(selectedName == profile.name ? Color.accentColor.opacity(0.12) : .clear,
                                            in: RoundedRectangle(cornerRadius: 7))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    HStack {
                        Button("New profile") { newProfile() }
                        Spacer()
                        if let selected = profiles.first(where: { $0.name == selectedName }) {
                            Button("Remove", role: .destructive) { pendingDelete = selected }
                        }
                    }
                }
                .padding(10)
            }

            GroupBox(selectedName.isEmpty ? "New profile" : "Edit \(selectedName)") {
                VStack(alignment: .leading, spacing: 10) {
                    LabeledContent("Name") {
                        TextField("team-openai", text: $draft.name).textFieldStyle(.roundedBorder)
                            .disabled(!selectedName.isEmpty)
                    }
                    Picker("Protocol", selection: $draft.family) {
                        Text("OpenAI-compatible").tag("openai-compatible")
						Text("Anthropic").tag("anthropic")
						Text("Gemini").tag("gemini")
                    }
                    LabeledContent("Endpoint") {
                        TextField("https://api.example.com/v1", text: $draft.baseURL)
                            .textFieldStyle(.roundedBorder)
                    }
                    Picker("Credential", selection: $draft.credentialMode) {
                        Text("None").tag(ProviderProfileDraft.CredentialMode.none)
                        Text("Environment variable").tag(ProviderProfileDraft.CredentialMode.environment)
                        Text("macOS Keychain").tag(ProviderProfileDraft.CredentialMode.keychain)
                    }
                    if draft.credentialMode != .none {
                        LabeledContent(draft.credentialMode == .keychain ? "Keychain item" : "Variable") {
                            TextField(draft.credentialMode == .keychain ? draft.name : "PROVIDER_API_KEY",
                                      text: $draft.credentialName)
                                .textFieldStyle(.roundedBorder)
                        }
                    }
                    if draft.credentialMode == .keychain {
                        LabeledContent("Secret") {
                            SecureField(selectedName.isEmpty ? "API key" : "Leave blank to keep current value",
                                        text: $draft.secret)
                                .textFieldStyle(.roundedBorder)
                        }
                    }
                    LabeledContent("Default model") {
                        if let profile = profiles.first(where: { $0.name == selectedName }),
                           !profile.models.isEmpty {
                            Picker("Default model", selection: $draft.defaultModel) {
                                if draft.defaultModel.isEmpty { Text("Choose a model").tag("") }
                                ForEach(profile.models, id: \.self) { Text($0).tag($0) }
                            }
                            .labelsHidden()
                        } else {
                            TextField("model-id", text: $draft.defaultModel).textFieldStyle(.roundedBorder)
                        }
                    }
                    LabeledContent("Headers") {
                        TextEditor(text: $draft.headersText)
                            .font(.system(.body, design: .monospaced))
                            .frame(height: 64)
                            .overlay(RoundedRectangle(cornerRadius: 5).stroke(.separator))
                    }
                    Text("One non-secret Header=Value per line. Authentication headers are refused; use the credential field.")
                        .font(.caption).foregroundStyle(.secondary)
					Toggle("Streaming responses", isOn: $draft.streaming)
					Toggle("Advertise Commandem tools", isOn: $draft.tools)
					if draft.family != "openai-compatible" && draft.tools {
						Text("Anthropic and Gemini native tool loops are not enabled yet; chat remains text-only.")
							.font(.caption).foregroundStyle(.orange)
					}
                    HStack {
                        Button(busy ? "Saving…" : "Save") { Task { await save() } }
                            .buttonStyle(.borderedProminent).disabled(busy || !canSave)
                        Button("Discover models") { Task { await runAction("discover") } }
                            .disabled(busy || selectedName.isEmpty)
                        Button("Test connection") { Task { await runAction("test") } }
                            .disabled(busy || selectedName.isEmpty)
                        if !status.isEmpty { Text(status).font(.caption).foregroundStyle(.secondary) }
                    }
                }
                .padding(10)
            }

			Text("API profiles add a transport; they do not inherit CLI sessions or ambient authority. OpenAI-compatible profiles that advertise tools use Commandem's project policy and shared approval scopes.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .task { await load() }
        .confirmationDialog("Remove \(pendingDelete?.name ?? "profile")?",
                            isPresented: Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } })) {
            Button("Remove profile", role: .destructive) { Task { await removePending() } }
            Button("Cancel", role: .cancel) { pendingDelete = nil }
        } message: {
            Text("The Keychain item is preserved because another profile may reference it.")
        }
    }

    private var canSave: Bool {
        !draft.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
        !draft.baseURL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
        (draft.credentialMode == .none || !draft.credentialName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
    }

    private func newProfile() {
        selectedName = ""
        draft = ProviderProfileDraft()
        status = ""
    }

    private func select(_ profile: ProviderProfileWire, clearStatus: Bool = true) {
        selectedName = profile.name
        draft = ProviderProfileDraft(profile)
        if clearStatus { status = "" }
    }

    @MainActor private func load(selecting name: String? = nil) async {
        guard commandemPath != nil else {
            profiles = [.fixture]
            if selectedName.isEmpty { select(profiles[0]) }
            return
        }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["provider", "ls", "--json"])
        guard result.ok,
              let data = result.output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(ProviderProfilesEnvelope.self, from: data)
        else { status = result.combined.isEmpty ? "Could not load profiles." : result.combined; return }
        profiles = envelope.profiles.sorted { $0.name < $1.name }
        let updated = AgentModelPreferences.syncingAPIProfiles(profiles, raw: preferencesRaw)
        if updated != preferencesRaw { preferencesRaw = updated }
        if let name, let profile = profiles.first(where: { $0.name == name }) { select(profile, clearStatus: false) }
        else if let profile = profiles.first(where: { $0.name == selectedName }) { select(profile, clearStatus: false) }
        else if let first = profiles.first { select(first, clearStatus: false) }
        else { selectedName = ""; draft = ProviderProfileDraft() }
    }

    @MainActor private func save() async {
        busy = true; status = ""
        let savedName = draft.name.trimmingCharacters(in: .whitespacesAndNewlines)
        let result = await CommandemExec.capture(commandemPath: commandemPath, draft.cliArguments())
        guard result.ok else { status = result.combined; busy = false; return }
        if draft.credentialMode == .keychain, !draft.secret.isEmpty {
            let item = draft.credentialName.trimmingCharacters(in: .whitespacesAndNewlines)
            if let error = ProviderProfileKeychain.store(draft.secret, item: item) {
                status = "Profile saved. \(error)"
                busy = false
                await load(selecting: savedName)
                return
            }
        }
        draft.secret = ""
        status = "Saved \(savedName)."
        busy = false
        await load(selecting: savedName)
    }

    @MainActor private func runAction(_ action: String) async {
        guard !selectedName.isEmpty else { return }
        busy = true; status = action == "test" ? "Testing…" : "Discovering…"
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["provider", action, selectedName, "--json"],
                                                  timeout: action == "test" ? 40 : 25)
        status = result.ok ? (action == "test" ? "Connection succeeded." : "Models updated.") : result.combined
        busy = false
        if result.ok { await load(selecting: selectedName) }
    }

    @MainActor private func removePending() async {
        guard let profile = pendingDelete else { return }
        pendingDelete = nil; busy = true
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["provider", "rm", profile.name, "--json"])
        status = result.ok ? "Removed \(profile.name)." : result.combined
        selectedName = ""; busy = false
        await load()
    }
}

extension ProviderProfileWire {
    static let fixture = ProviderProfileWire(
        name: "team-api", family: "openai-compatible",
        baseURL: "https://api.example.invalid/v1",
        credentialRef: "keychain:team-api", headers: ["X-Project": "demo"],
        models: ["reasoning-large", "fast-small"], defaultModel: "reasoning-large",
        capabilities: .init(streaming: true, tools: false))
}
