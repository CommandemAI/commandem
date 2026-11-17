import SwiftUI

/// The fleet-wide quota policy editor. The Go core remains the only owner of
/// precedence, validation, and TOML writes; this view renders its JSON contract.
struct LimitSettingsSection: View {
    struct Rule: Codable, Equatable {
        var on_exhausted = "stop"
        var wait_max = "6h"
        var failover: [String] = []
        var then = "stop"
        var notify = true
        var windows: [String: String] = [:]
        var sources: [String: String] = [:]
        var revision = ""
    }
    private struct Envelope: Decodable { let rule: Rule }

    let commandemPath: String?
    /// Tests and snapshots supply a loaded rule and fixed menu data; production
    /// leaves these nil and reads the Go contract.
    var fixtureRule: Rule? = nil
    var fixtureChoices: FallbackChoices? = nil
    var fixtureWindows: [String]? = nil
    /// Save goes through this seam so tests never invoke the real CLI.
    var writer: ((String?, [String], String) async -> CommandemExec.Result)? = nil
    @State private var limits = ManifestFields.Limits(on_exhausted: "stop", wait_max: "6h")
    @State private var loading = true
    @State private var saving = false
    @State private var status: String?
    @State private var saveError: String?

    var body: some View {
        Group {
            if loading {
                ProgressView().controlSize(.small)
            } else {
                LimitRuleEditor(limits: $limits, allowInherit: false, commandemPath: commandemPath,
                                saveError: saveError, choicesOverride: fixtureChoices,
                                knownWindowsOverride: fixtureWindows) {
                    Toggle("Notify when a limit rule activates",
                           isOn: Binding(get: { limits.notify ?? true }, set: { limits.notify = $0 }))
                }
                HStack {
                    if saving { ProgressView().controlSize(.small) }
                    if let status { Text(status).font(.caption).foregroundStyle(.secondary) }
                    if let saveError, LimitRuleModel.errorField(saveError) == .general {
                        Text(saveError).font(.caption).foregroundStyle(.red)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer()
                    Button("Save for All Projects") { Task { await save() } }
                        .buttonStyle(.borderedProminent)
                        .disabled(saving)
                }
                Text("Project Config may override these defaults, and a chat or one dispatch may override that project. The effective rule is pinned before launch and shown by `commandem limits`.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .task { await load() }
    }

    private func load() async {
        if let fixtureRule {
            limits = Self.limits(from: fixtureRule)
            loading = false
            return
        }
        let result = await CommandemExec.capture(commandemPath: commandemPath, ["limits", "--json"])
        if result.ok, let data = result.output.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(Envelope.self, from: data) {
            limits = Self.limits(from: decoded.rule)
            status = nil
        } else {
            status = result.combined.isEmpty ? "Couldn't load limit settings." : result.combined
        }
        loading = false
    }

    static func limits(from rule: Rule) -> ManifestFields.Limits {
        ManifestFields.Limits(on_exhausted: rule.on_exhausted, wait_max: rule.wait_max,
                              failover: rule.failover, then: rule.then, notify: rule.notify,
                              windows: rule.windows)
    }

    private func save() async {
        saving = true
        status = nil
        saveError = nil
        guard let data = try? JSONEncoder().encode(limits),
              let json = String(data: data, encoding: .utf8) else {
            saveError = "Couldn't encode the rule."
            saving = false
            return
        }
        let args = ["limits", "set", "--json"]
        let result: CommandemExec.Result
        if let writer { result = await writer(commandemPath, args, json) }
        else { result = await CommandemExec.capture(commandemPath: commandemPath, args, stdin: json) }
        if result.ok { status = "Saved." }
        else { saveError = result.combined.isEmpty ? "Save failed." : result.combined }
        saving = false
        if result.ok { await load() }
    }
}
