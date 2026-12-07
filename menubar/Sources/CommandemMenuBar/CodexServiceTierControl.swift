import SwiftUI

/// A Codex account's service tier override. The Go verb owns every rule
/// (`commandem account --agent codex tier`); this type only names the three
/// choices and builds that verb's arguments.
enum CodexServiceTier: String, CaseIterable, Identifiable {
    /// No override: the global codex_service_tier preference applies.
    case followGlobal = "clear"
    case standard = "default"
    case priority = "priority"

    var id: String { rawValue }

    var label: String {
        switch self {
        case .followGlobal: return "Follow global setting"
        case .standard: return "Default"
        case .priority: return "Priority"
        }
    }

    static func readArguments(account: String) -> [String] {
        ["account", "--agent", "codex", "--json", "tier", account]
    }

    func writeArguments(account: String) -> [String] {
        ["account", "--agent", "codex", "tier", account, "--tier", rawValue]
    }

    /// Reads the verb's `{"tier": "default|priority|unset"}` answer.
    static func parse(_ output: String) -> CodexServiceTier? {
        struct Reply: Decodable { let tier: String }
        guard let data = output.data(using: .utf8),
              let reply = try? JSONDecoder().decode(Reply.self, from: data) else { return nil }
        switch reply.tier {
        case "default": return .standard
        case "priority": return .priority
        case "unset": return .followGlobal
        default: return nil
        }
    }

    /// Reads one account's tier through the CLI. Returns the tier, or why it could not be read.
    @MainActor static func fetch(account: String, commandemPath: String?) async -> (CodexServiceTier?, String) {
        let result = await AgentAccountProfiles.runner(commandemPath, readArguments(account: account))
        if result.ok, let parsed = parse(result.output) { return (parsed, "") }
        return (nil, "Could not read the service tier: " + result.combined.trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// Writes this tier through the CLI. Returns nil on success, else the CLI's reason.
    @MainActor func store(account: String, commandemPath: String?) async -> String? {
        let result = await AgentAccountProfiles.runner(commandemPath, writeArguments(account: account))
        return result.ok ? nil : result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// One picker for the selected Codex account. Load and save run the CLI off
/// the main thread through `AgentAccountProfiles.runner`; body reads state only.
struct CodexServiceTierControl: View {
    let account: String
    let commandemPath: String?
    /// Snapshot states. A fixture never runs the CLI; it stands in for a CLI
    /// that has (or has not yet) answered, so the enabled rule is the real one.
    enum Fixture { case loaded(CodexServiceTier), loading }
    var fixture: Fixture?

    @State private var tier: CodexServiceTier?
    @State private var saving = false
    @State private var error = ""

    init(account: String, commandemPath: String?, fixture: Fixture? = nil) {
        self.account = account
        self.commandemPath = commandemPath
        self.fixture = fixture
        if case .loaded(let t) = fixture { _tier = State(initialValue: t) }
    }

    /// The picker is usable only once the CLI has answered, while no save is in
    /// flight, and when there is a CLI to call.
    static func isEnabled(tier: CodexServiceTier?, saving: Bool, hasCLI: Bool) -> Bool {
        tier != nil && !saving && hasCLI
    }

    var body: some View {
        GroupBox("Service tier") {
            VStack(alignment: .leading, spacing: 8) {
                // Optional selection: while the CLI has not answered, no tier looks chosen.
                Picker("Service tier", selection: Binding<CodexServiceTier?>(
                    get: { tier },
                    set: { new in if let new { Task { await save(new) } } })) {
                    ForEach(CodexServiceTier.allCases) { Text($0.label).tag(Optional($0)) }
                }
                .labelsHidden()
                .pickerStyle(.segmented)
                .disabled(!Self.isEnabled(tier: tier, saving: saving, hasCLI: commandemPath != nil || fixture != nil))
                .accessibilityIdentifier("provider.account.codex-tier")
                Text("Priority is faster and costs more. Follow global setting uses the Codex service tier preference.")
                    .font(.caption).foregroundStyle(.secondary)
                if !error.isEmpty {
                    Text(error).font(.caption).foregroundStyle(.red)
                        .accessibilityIdentifier("provider.account.codex-tier.error")
                }
            }
            .padding(6)
        }
        .task(id: account) { await load() }
    }

    @MainActor private func load() async {
        guard fixture == nil else { return }
        tier = nil
        error = ""
        (tier, error) = await CodexServiceTier.fetch(account: account, commandemPath: commandemPath)
    }

    @MainActor private func save(_ new: CodexServiceTier) async {
        guard fixture == nil, new != tier else { return }
        saving = true
        defer { saving = false }
        if let why = await new.store(account: account, commandemPath: commandemPath) { error = why } else {
            tier = new
            error = ""
        }
    }
}
