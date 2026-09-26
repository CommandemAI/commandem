import SwiftUI

// CommandemManifestForm is the STRUCTURED editor for a project's polaris.toml
// conventions -- the friendly counterpart to the raw-TOML editor in the Config
// tab. It never parses or writes TOML itself: it loads typed fields via
// `commandem manifest <project> --json` and saves them via `--write` (a JSON
// patch on stdin), so the comment-preserving Go writer
// (registry.WriteManifestFields) owns the file. The app stays a renderer; the
// contract logic lives in the core.

// ManifestFields mirrors registry.ManifestFields (snake_case JSON keys). Only
// the fields the form exposes; name/working_dir are read-only.
struct ManifestFields: Codable, Equatable {
    struct Privacy: Codable, Equatable {
        var classification = ""
        var minimum_posture = ""
        var restricted_paths: [String] = []
        var categories: [String] = []
        var sensitive_patterns: [String] = []
    }

    struct Limits: Codable, Equatable {
        var on_exhausted = ""
        var wait_max = ""
        var failover: [String] = []
        var then = ""
        var notify: Bool? = nil
        var windows: [String: String] = [:]
    }

    var name = ""
    var working_dir = ""
    var icon_emoji = ""
    var check_command = ""
    var check_interval_minutes = 0
    var process_pattern = ""
    var log_glob = ""
    var completion_marker = ""
    var run_command = ""
    var deploy_command = ""
    var links_check_command = ""
    var health_url = ""
    var agent = ""
    var tags: [String] = []
    var mem_limit_mb = 0
    var budget_tokens_week: Int64 = 0
    var privacy = Privacy()
	var limits = Limits()

    enum CodingKeys: String, CodingKey {
        case name, working_dir, icon_emoji, check_command, check_interval_minutes
        case process_pattern, log_glob, completion_marker, run_command, deploy_command
        case links_check_command, health_url, agent, tags, mem_limit_mb, budget_tokens_week, privacy, limits
    }

    init() {}

    init(from decoder: Decoder) throws {
        let box = try decoder.container(keyedBy: CodingKeys.self)
        name = try box.decodeIfPresent(String.self, forKey: .name) ?? ""
        working_dir = try box.decodeIfPresent(String.self, forKey: .working_dir) ?? ""
        icon_emoji = try box.decodeIfPresent(String.self, forKey: .icon_emoji) ?? ""
        check_command = try box.decodeIfPresent(String.self, forKey: .check_command) ?? ""
        check_interval_minutes = try box.decodeIfPresent(Int.self, forKey: .check_interval_minutes) ?? 0
        process_pattern = try box.decodeIfPresent(String.self, forKey: .process_pattern) ?? ""
        log_glob = try box.decodeIfPresent(String.self, forKey: .log_glob) ?? ""
        completion_marker = try box.decodeIfPresent(String.self, forKey: .completion_marker) ?? ""
        run_command = try box.decodeIfPresent(String.self, forKey: .run_command) ?? ""
        deploy_command = try box.decodeIfPresent(String.self, forKey: .deploy_command) ?? ""
        links_check_command = try box.decodeIfPresent(String.self, forKey: .links_check_command) ?? ""
        health_url = try box.decodeIfPresent(String.self, forKey: .health_url) ?? ""
        agent = try box.decodeIfPresent(String.self, forKey: .agent) ?? ""
        tags = try box.decodeIfPresent([String].self, forKey: .tags) ?? []
        mem_limit_mb = try box.decodeIfPresent(Int.self, forKey: .mem_limit_mb) ?? 0
        budget_tokens_week = try box.decodeIfPresent(Int64.self, forKey: .budget_tokens_week) ?? 0
        privacy = try box.decodeIfPresent(Privacy.self, forKey: .privacy) ?? Privacy()
		limits = try box.decodeIfPresent(Limits.self, forKey: .limits) ?? Limits()
    }

    struct Envelope: Codable { let manifest: ManifestFields }
}

struct CommandemManifestForm: View {
    let project: String
    let model: CommandemModel
    private let fixtureFields: ManifestFields?

    @State private var fields: ManifestFields
    @State private var original: ManifestFields
    @State private var loading: Bool
    @State private var saving = false
    @State private var error: String?
    @State private var newTag = ""
    @State private var mode: Mode = .observe
    @State private var scanningPrivacy = false
    @State private var privacyScanSummary: String?

    // The two run modes are mutually exclusive (the Go writer refuses both);
    // the picker enforces that. Mode is explicit state so picking "Periodic"
    // sticks even before you type the command.
    private enum Mode: String, CaseIterable, Identifiable {
        case observe = "Observe-only", periodic = "Periodic checks", longRunning = "Long-running"
        var id: String { rawValue }
    }
    private var dirty: Bool { fields != original }

    init(project: String, model: CommandemModel, fixtureFields: ManifestFields? = nil) {
        self.project = project
        self.model = model
        self.fixtureFields = fixtureFields
        _fields = State(initialValue: fixtureFields ?? ManifestFields())
        _original = State(initialValue: fixtureFields ?? ManifestFields())
        _loading = State(initialValue: fixtureFields == nil)
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                if saving { ProgressView().controlSize(.small) }
                Spacer()
                Button("Revert") { fields = original }
                    .disabled(!dirty || saving)
                Button("Save") { Task { await save() } }
                    .keyboardShortcut("s", modifiers: .command)
                    .disabled(!dirty || saving)
                    .buttonStyle(.borderedProminent)
            }
            .padding(Space.sm)
            if let error {
                Text(error).font(.caption).foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 10)
            }
            Divider()
            if loading {
                ProgressView().padding(); Spacer()
            } else {
                Form {
                    Section("Identity") {
                        LabeledContent("Name", value: fields.name)
                        LabeledContent("Working dir", value: fields.working_dir)
                        TextField("Icon emoji", text: $fields.icon_emoji)
                    }
                    Section("Mode") {
                        Picker("Mode", selection: $mode) {
                            ForEach(Mode.allCases) { Text($0.rawValue).tag($0) }
                        }
                        .pickerStyle(.segmented)
                        .onChange(of: mode) { m in applyMode(m) }
                        if mode == .periodic {
                            TextField("Check command", text: $fields.check_command)
                            intField("Check interval (min)", $fields.check_interval_minutes)
                        } else if mode == .longRunning {
                            TextField("Process pattern (pgrep)", text: $fields.process_pattern)
                            TextField("Log glob", text: $fields.log_glob)
                            TextField("Completion marker", text: $fields.completion_marker)
                        } else {
                            Text("Tracked via git / PRs / \(ChatAgentPrefs.label(fields.agent.isEmpty ? ChatAgentPrefs.globalAgent : fields.agent)) only; no checks or long-run.")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    Section("Commands") {
                        TextField("Run command", text: $fields.run_command)
                        TextField("Deploy command", text: $fields.deploy_command)
                        TextField("Links-check command", text: $fields.links_check_command)
                    }
                    Section("Monitoring") {
                        TextField("Health URL", text: $fields.health_url)
                    }
                    Section("Agent & limits") {
                        Picker("Preferred agent", selection: $fields.agent) {
                            Text("default").tag("")
                            ForEach(["claude", "codex", "gemini", "copilot", "aider"], id: \.self) {
                                Text($0).tag($0)
                            }
                        }
                        intField("Memory limit (MB)", $fields.mem_limit_mb)
						TextField("Tracked weekly token budget", value: $fields.budget_tokens_week,
						          format: .number)
						Text("Alerts at 80% and 100%. Counts Claude transcripts plus token-reporting agent runs; the status bar discloses missing provider telemetry.")
							.font(.caption).foregroundStyle(.secondary)
						Picker("When provider quota is exhausted", selection: $fields.limits.on_exhausted) {
							Text("Inherit").tag("")
							Text("Wait for reset").tag("wait")
							Text("Try fallback chain").tag("failover")
							Text("Return to queue").tag("queue")
							Text("Stop").tag("stop")
						}
						TextField("Maximum wait (for example 6h)", text: $fields.limits.wait_max)
						TextField("Fallback chain (one account:, model:, or agent: link per line)",
								  text: linesBinding($fields.limits.failover), axis: .vertical)
							.lineLimit(2...5)
						Picker("After fallbacks", selection: $fields.limits.then) {
							Text("Inherit").tag("")
							Text("Return to queue").tag("queue")
							Text("Stop").tag("stop")
						}
						TextField("Window overrides (one five_hour=wait entry per line)",
								  text: stringMapBinding($fields.limits.windows), axis: .vertical)
							.lineLimit(2...5)
						Picker("Limit notifications", selection: optionalBoolBinding($fields.limits.notify)) {
							Text("Inherit").tag("inherit")
							Text("On").tag("true")
							Text("Off").tag("false")
						}
						Text("Precedence is chat/session > project > all projects > built-in. The resolved rule is frozen before a provider starts; identity switches are receipted.")
							.font(.caption).foregroundStyle(.secondary)
                    }
                    Section("Privacy") {
                        Picker("Classification", selection: $fields.privacy.classification) {
                            Text("Internal (default)").tag("")
                            Text("Public").tag("public")
                            Text("Internal").tag("internal")
                            Text("Confidential").tag("confidential")
                            Text("Restricted").tag("restricted")
                        }
                        Picker("Minimum provider posture", selection: $fields.privacy.minimum_posture) {
                            Text("Use classification default").tag("")
                            Text("Unknown allowed").tag("unknown")
                            Text("Attested no training").tag("attested_no_training")
                            Text("Verified no training").tag("verified_no_training")
                            Text("Local only").tag("local")
                        }
                        TextField("Restricted paths (one per line)", text: linesBinding($fields.privacy.restricted_paths), axis: .vertical)
                            .lineLimit(2...5)
                        TextField("Data categories (one per line)", text: linesBinding($fields.privacy.categories), axis: .vertical)
                            .lineLimit(2...4)
                        TextField("Sensitive patterns (one regex per line)", text: linesBinding($fields.privacy.sensitive_patterns), axis: .vertical)
                            .lineLimit(2...5)
                        HStack {
                            Button {
                                Task { await scanPrivacy() }
                            } label: {
                                if scanningPrivacy {
                                    ProgressView().controlSize(.small)
                                } else {
                                    Label("Run local scan", systemImage: "checkmark.shield")
                                }
                            }
                            .disabled(scanningPrivacy || dirty)
                            if dirty {
                                Text("Save policy before scanning.")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        if let privacyScanSummary {
                            Text(privacyScanSummary)
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    Section("Tags") { tagsEditor }
                }
                .formStyle(.grouped)
            }
        }
        .task(id: project) { await load() }
    }

    // applyMode clears the command field that doesn't belong to the chosen
    // mode, so a save never sends both (the Go writer refuses that anyway).
    private func applyMode(_ m: Mode) {
        switch m {
        case .observe:
            fields.check_command = ""; fields.process_pattern = ""
        case .periodic:
            fields.process_pattern = ""
        case .longRunning:
            fields.check_command = ""
        }
    }

    @ViewBuilder private func intField(_ label: String, _ value: Binding<Int>) -> some View {
        TextField(label, value: value, format: .number)
    }

    private func linesBinding(_ values: Binding<[String]>) -> Binding<String> {
        Binding(
            get: { values.wrappedValue.joined(separator: "\n") },
            set: { raw in
                values.wrappedValue = raw.split(whereSeparator: \.isNewline)
                    .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                    .filter { !$0.isEmpty }
            }
        )
    }

	private func stringMapBinding(_ values: Binding<[String: String]>) -> Binding<String> {
		Binding(
			get: { values.wrappedValue.keys.sorted().map { "\($0)=\(values.wrappedValue[$0]!)" }.joined(separator: "\n") },
			set: { raw in
				var parsed: [String: String] = [:]
				for line in raw.split(whereSeparator: \.isNewline) {
					let parts = line.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
					if parts.count == 2, !parts[0].isEmpty, !parts[1].isEmpty { parsed[parts[0]] = parts[1] }
				}
				values.wrappedValue = parsed
			}
		)
	}

	private func optionalBoolBinding(_ value: Binding<Bool?>) -> Binding<String> {
		Binding(
			get: { value.wrappedValue.map { $0 ? "true" : "false" } ?? "inherit" },
			set: { value.wrappedValue = $0 == "inherit" ? nil : ($0 == "true") }
		)
	}

    private var tagsEditor: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !fields.tags.isEmpty {
                WrapChips(tags: fields.tags) { tag in
                    fields.tags.removeAll { $0 == tag }
                }
            }
            HStack {
                TextField("Add tag", text: $newTag)
                    .onSubmit { addTag() }
                Button("Add") { addTag() }
                    .disabled(newTag.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
    }

    private func addTag() {
        let t = newTag.trimmingCharacters(in: .whitespaces)
        guard !t.isEmpty, !fields.tags.contains(t) else { newTag = ""; return }
        fields.tags.append(t)
        newTag = ""
    }

    private func load() async {
        if fixtureFields != nil { return }
        loading = true; error = nil
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["manifest", project, "--json"])
        if r.ok, let data = r.output.data(using: .utf8),
           let env = try? JSONDecoder().decode(ManifestFields.Envelope.self, from: data) {
            fields = env.manifest
            original = env.manifest
            mode = !fields.check_command.isEmpty ? .periodic
                : (!fields.process_pattern.isEmpty ? .longRunning : .observe)
        } else {
            error = r.combined.isEmpty ? "Couldn't load the manifest." : r.combined
        }
        loading = false
    }

    private func save() async {
        saving = true; error = nil
        guard let data = try? JSONEncoder().encode(fields),
              let json = String(data: data, encoding: .utf8) else {
            error = "Couldn't encode the fields."; saving = false; return
        }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["manifest", project, "--write", "--json"],
                                          stdin: json)
        if r.ok, let out = r.output.data(using: .utf8),
           let env = try? JSONDecoder().decode(ManifestFields.Envelope.self, from: out) {
            fields = env.manifest
            original = env.manifest
            model.flash("Saved conventions for \(project)")
        } else {
            // The Go writer prints its refusal (two modes / invalid) to stderr.
            error = r.combined.isEmpty ? "Save failed." : r.combined
        }
        saving = false
    }

    private struct PrivacyScanOutput: Decodable {
        struct Scan: Decodable {
            let files_scanned: Int
            let findings: [Finding]
            let truncated: Bool
            let restricted_context: Bool
        }
        struct Finding: Decodable { let category: String }
        let scan: Scan
    }

    private func scanPrivacy() async {
        scanningPrivacy = true
        privacyScanSummary = nil
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                 ["privacy", "scan", project, "--json"])
        if result.ok, let data = result.output.data(using: .utf8),
           let output = try? JSONDecoder().decode(PrivacyScanOutput.self, from: data) {
            var categories: [String: Int] = [:]
            for finding in output.scan.findings { categories[finding.category, default: 0] += 1 }
            let detail = categories.keys.sorted().map { "\($0): \(categories[$0]!)" }.joined(separator: ", ")
            privacyScanSummary = "Scanned \(output.scan.files_scanned) files · \(output.scan.findings.count) findings" +
                (detail.isEmpty ? "" : " (\(detail))") +
                (output.scan.truncated ? " · capped" : "")
        } else {
            privacyScanSummary = result.combined.isEmpty ? "Local scan failed." : result.combined
        }
        scanningPrivacy = false
    }
}

// WrapChips lays out removable tag chips in a simple wrapping flow.
private struct WrapChips: View {
    let tags: [String]
    let onRemove: (String) -> Void

    var body: some View {
        FlowLayout(spacing: 6) {
            ForEach(tags, id: \.self) { tag in
                HStack(spacing: Space.xs) {
                    Text(tag).font(.caption)
                    Button {
                        onRemove(tag)
                    } label: {
                        Image(systemName: "xmark.circle.fill").font(.caption2)
                    }
                    .buttonStyle(.borderless)
                }
                .padding(.horizontal, Space.sm).padding(.vertical, 3)
                .background(Color.accentColor.opacity(0.18), in: Capsule())
            }
        }
    }
}

// FlowLayout is a minimal wrapping HStack (macOS 14 Layout protocol).
private struct FlowLayout: Layout {
    var spacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxWidth = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0
        for v in subviews {
            let s = v.sizeThatFits(.unspecified)
            if x + s.width > maxWidth, x > 0 { x = 0; y += rowH + spacing; rowH = 0 }
            x += s.width + spacing
            rowH = max(rowH, s.height)
        }
        return CGSize(width: maxWidth == .infinity ? x : maxWidth, height: y + rowH)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowH: CGFloat = 0
        for v in subviews {
            let s = v.sizeThatFits(.unspecified)
            if x + s.width > bounds.maxX, x > bounds.minX { x = bounds.minX; y += rowH + spacing; rowH = 0 }
            v.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(s))
            x += s.width + spacing
            rowH = max(rowH, s.height)
        }
    }
}
