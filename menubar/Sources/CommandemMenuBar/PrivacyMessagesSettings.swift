import SwiftUI

/// Settings > Security > Privacy: what Commandem does when a message contains
/// personal data. Two rules, each Label and send / Ask first / Block, global
/// with a per-project override. Read and written through the `prefs` verb and
/// read back through `privacy show`, always off the render path: the view only
/// ever reads published values.
@MainActor
final class PrivacyMessagesSettingsModel: ObservableObject {
    typealias Capture = @MainActor (String?, [String], TimeInterval) async -> CommandemExec.Result

    /// Which text a rule covers. The raw value is the `prefs` key.
    enum Scope: String, CaseIterable, Identifiable {
        case owner = "privacy_owner_messages"
        case other = "privacy_other_messages"

        var id: String { rawValue }
        var title: String {
            switch self {
            case .owner: return "Personal data in my messages"
            case .other: return "Messages from agents and unattended runs"
            }
        }
        var detail: String {
            switch self {
            case .owner: return "What you type or send from the composer."
            case .other: return "Notes from other chats, automatic turns and runs nobody is watching. Ask first refuses an unattended run, because no one is there to answer."
            }
        }
        /// The key under `privacy show --json` effective that states this rule.
        var effectiveKey: String { self == .owner ? "owner_messages" : "non_owner_content" }
    }

    struct Effective: Equatable {
        let rule: PrivacyMessagesRule
        let source: PrivacyRuleSource
    }

    struct State: Equatable {
        var global: [Scope: PrivacyMessagesRule] = [:]
        /// Per project name: only the projects that have an override.
        var projects: [Scope: [String: PrivacyMessagesRule]] = [:]
        var effective: [Scope: Effective] = [:]
    }

    @Published private(set) var state = State()
    @Published private(set) var loaded = false
    @Published private(set) var failure: String?
    /// The project whose override is being viewed; "" means all projects.
    @Published var project = ""

    private var commandemPath: String?
    private let capture: Capture
    private var generation = 0

    init(commandemPath: String?, capture: Capture? = nil) {
        self.commandemPath = commandemPath
        self.capture = capture ?? { path, arguments, timeout in
            await CommandemExec.capture(commandemPath: path, arguments, timeout: timeout)
        }
    }

    /// A fixed state for a snapshot or a test: no CLI is ever called.
    init(preloaded: State, project: String = "") {
        commandemPath = nil
        capture = { _, _, _ in CommandemExec.Result(ok: false, output: "", stderr: "", exitCode: 1) }
        state = preloaded
        self.project = project
        loaded = true
    }

    func updateCommandemPath(_ path: String?) { commandemPath = path }

    func globalRule(_ scope: Scope) -> PrivacyMessagesRule { state.global[scope] ?? .label }

    /// Nil means the project follows the rule for all projects.
    func projectRule(_ scope: Scope) -> PrivacyMessagesRule? {
        project.isEmpty ? nil : state.projects[scope]?[project]
    }

    /// The rule in force for the selected project (or for all projects), and
    /// where it comes from. Uses the gate's own answer when it has one.
    func effective(_ scope: Scope) -> Effective {
        if !project.isEmpty, let reported = state.effective[scope] { return reported }
        if let rule = projectRule(scope) { return Effective(rule: rule, source: .projectSetting) }
        if let rule = state.global[scope] { return Effective(rule: rule, source: .globalSetting) }
        return Effective(rule: .label, source: .default)
    }

    func effectiveSummary(_ scope: Scope) -> String {
        let value = effective(scope)
        let place = project.isEmpty ? "In every project" : "In \(project)"
        return "\(place): \(value.rule.title), from \(value.source.explanation)."
    }

    func load() async {
        generation += 1
        let mine = generation
        let prefs = await capture(commandemPath, ["prefs", "--json"], 12)
        guard mine == generation else { return }
        guard prefs.ok, let parsed = Self.parsePrefs(prefs.output) else {
            failure = "Could not read these settings. They are unchanged."
            loaded = true
            return
        }
        var next = parsed
        if !project.isEmpty {
            let shown = await capture(commandemPath, ["privacy", "show", project, "--json"], 12)
            guard mine == generation else { return }
            if shown.ok { next.effective = Self.parseEffective(shown.output) }
        }
        state = next
        failure = nil
        loaded = true
    }

    /// Set the rule for all projects.
    func setGlobal(_ scope: Scope, _ rule: PrivacyMessagesRule) async {
        guard globalRule(scope) != rule else { return }
        await write([scope.rawValue, rule.rawValue])
    }

    /// Set or clear (nil) the selected project's override.
    func setProject(_ scope: Scope, _ rule: PrivacyMessagesRule?) async {
        guard !project.isEmpty, projectRule(scope) != rule else { return }
        if let rule {
            await write([scope.rawValue, rule.rawValue, project])
        } else {
            await write([scope.rawValue, "--clear", project])
        }
    }

    private func write(_ arguments: [String]) async {
        let result = await capture(commandemPath, ["prefs"] + arguments, 12)
        if !result.ok {
            failure = "Could not save that choice. Nothing changed."
        }
        // Always read back: the control shows what is stored, never a guess.
        let failed = result.ok ? nil : failure
        await load()
        if let failed { failure = failed }
    }

    static func parsePrefs(_ output: String) -> State? {
        guard let data = output.data(using: .utf8),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let settings = root["settings"] as? [String: Any] else { return nil }
        var state = State()
        for scope in Scope.allCases {
            if let raw = settings[scope.rawValue] as? String, let rule = PrivacyMessagesRule(rawValue: raw) {
                state.global[scope] = rule
            }
            if let map = settings[scope.rawValue + "_projects"] as? [String: String] {
                state.projects[scope] = map.compactMapValues(PrivacyMessagesRule.init(rawValue:))
            }
        }
        return state
    }

    static func parseEffective(_ output: String) -> [Scope: Effective] {
        guard let data = output.data(using: .utf8),
              let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let effective = root["effective"] as? [String: Any] else { return [:] }
        var out: [Scope: Effective] = [:]
        for scope in Scope.allCases {
            guard let line = effective[scope.effectiveKey] as? [String: Any],
                  let rule = (line["rule"] as? String).flatMap(PrivacyMessagesRule.init(rawValue:)),
                  let source = (line["source"] as? String).flatMap(PrivacyRuleSource.init(rawValue:)) else { continue }
            out[scope] = Effective(rule: rule, source: source)
        }
        return out
    }
}

/// Hosts the control inside the Privacy section and owns its model.
struct PrivacyMessagesSettings: View {
    let commandemPath: String?
    let projects: [String]
    @StateObject private var model: PrivacyMessagesSettingsModel

    init(commandemPath: String?, projects: [String]) {
        self.commandemPath = commandemPath
        self.projects = projects
        _model = StateObject(wrappedValue: PrivacyMessagesSettingsModel(commandemPath: commandemPath))
    }

    var body: some View {
        PrivacyMessagesSettingsControl(model: model, projects: projects)
            .task { await model.load() }
            .onChange(of: commandemPath) { _, path in
                model.updateCommandemPath(path)
                Task { await model.load() }
            }
    }
}

struct PrivacyMessagesSettingsControl: View {
    @ObservedObject var model: PrivacyMessagesSettingsModel
    let projects: [String]

    private static let followDefault = "follow"

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Personal data")
                .font(.headline)
            Text("An email address, a card number or a Social Security number in a message. Label and send records that it was there, never the value. Credentials are always blocked. In a project you marked confidential or restricted these settings do not apply: its provider requirement decides, and personal data that is sent there is still labelled.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(PrivacyMessagesSettingsModel.Scope.allCases) { scope in
                Picker(scope.title, selection: Binding(
                    get: { model.globalRule(scope) },
                    set: { rule in Task { await model.setGlobal(scope, rule) } })) {
                    ForEach(PrivacyMessagesRule.allCases, id: \.self) { rule in
                        Text(rule.title).tag(rule)
                    }
                }
                .disabled(!model.loaded)
                .accessibilityIdentifier("settings.privacy.\(scope.rawValue)")
                Text(scope.detail)
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Divider()
            Picker("For one project", selection: Binding(
                get: { model.project },
                set: { name in
                    model.project = name
                    Task { await model.load() }
                })) {
                Text("No project chosen").tag("")
                ForEach(projects, id: \.self) { Text($0).tag($0) }
            }
            .accessibilityIdentifier("settings.privacy.project")
            if !model.project.isEmpty {
                ForEach(PrivacyMessagesSettingsModel.Scope.allCases) { scope in
                    Picker(scope.title, selection: Binding(
                        get: { model.projectRule(scope)?.rawValue ?? Self.followDefault },
                        set: { raw in Task { await model.setProject(scope, PrivacyMessagesRule(rawValue: raw)) } })) {
                        Text("Same as all projects").tag(Self.followDefault)
                        ForEach(PrivacyMessagesRule.allCases, id: \.self) { rule in
                            Text(rule.title).tag(rule.rawValue)
                        }
                    }
                    .accessibilityIdentifier("settings.privacy.project.\(scope.rawValue)")
                }
            }
            ForEach(PrivacyMessagesSettingsModel.Scope.allCases) { scope in
                Text((scope == .owner ? "My messages. " : "Agents and unattended runs. ") + model.effectiveSummary(scope))
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("settings.privacy.effective.\(scope.rawValue)")
            }
            if let failure = model.failure {
                Text(failure)
                    .font(.caption).foregroundStyle(StatusPalette.warn)
                    .accessibilityIdentifier("settings.privacy.failure")
            }
        }
    }
}
