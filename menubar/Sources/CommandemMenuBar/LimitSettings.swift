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
    @State private var rule = Rule()
    @State private var loading = true
    @State private var saving = false
    @State private var status: String?

    var body: some View {
        Group {
            if loading {
                ProgressView().controlSize(.small)
            } else {
                Picker("When provider quota is exhausted", selection: $rule.on_exhausted) {
                    Text("Wait for reset").tag("wait")
                    Text("Try fallback chain").tag("failover")
                    Text("Return to queue").tag("queue")
                    Text("Stop").tag("stop")
                }
                TextField("Maximum wait", text: $rule.wait_max, prompt: Text("6h"))
                TextField("Fallback chain (one account:, model:, or agent: link per line)",
                          text: Binding(get: { rule.failover.joined(separator: "\n") },
                                        set: { rule.failover = Self.lines($0) }), axis: .vertical)
                    .lineLimit(2...5)
                Picker("After the fallback chain", selection: $rule.then) {
                    Text("Return to queue").tag("queue")
                    Text("Stop").tag("stop")
                }
				TextField("Window overrides (one five_hour=wait entry per line)",
				          text: Binding(get: { Self.mapLines(rule.windows) },
				                        set: { rule.windows = Self.parseMap($0) }), axis: .vertical)
					.lineLimit(2...5)
                Toggle("Notify when a limit rule activates", isOn: $rule.notify)
                HStack {
                    if saving { ProgressView().controlSize(.small) }
                    if let status { Text(status).font(.caption).foregroundStyle(.secondary) }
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

    private static func lines(_ raw: String) -> [String] {
        raw.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
    }

	private static func mapLines(_ values: [String: String]) -> String {
		values.keys.sorted().map { "\($0)=\(values[$0]!)" }.joined(separator: "\n")
	}

	private static func parseMap(_ raw: String) -> [String: String] {
		var parsed: [String: String] = [:]
		for line in raw.split(whereSeparator: \.isNewline) {
			let parts = line.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
			if parts.count == 2, !parts[0].isEmpty, !parts[1].isEmpty { parsed[parts[0]] = parts[1] }
		}
		return parsed
	}

    private func load() async {
        let result = await CommandemExec.capture(commandemPath: commandemPath, ["limits", "--json"])
        if result.ok, let data = result.output.data(using: .utf8),
           let decoded = try? JSONDecoder().decode(Envelope.self, from: data) {
            rule = decoded.rule
            status = nil
        } else {
            status = result.combined.isEmpty ? "Couldn't load limit settings." : result.combined
        }
        loading = false
    }

    private func save() async {
        saving = true
        status = nil
        let config = ManifestFields.Limits(on_exhausted: rule.on_exhausted,
                                           wait_max: rule.wait_max,
                                           failover: rule.failover,
                                           then: rule.then,
                                           notify: rule.notify,
                                           windows: rule.windows)
        guard let data = try? JSONEncoder().encode(config),
              let json = String(data: data, encoding: .utf8) else {
            status = "Couldn't encode the rule."
            saving = false
            return
        }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                  ["limits", "set", "--json"], stdin: json)
        status = result.ok ? "Saved." : (result.combined.isEmpty ? "Save failed." : result.combined)
        saving = false
        if result.ok { await load() }
    }
}
