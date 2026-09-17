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

    struct Envelope: Codable { let manifest: ManifestFields }
}

struct CommandemManifestForm: View {
    let project: String
    let model: CommandemModel

    @State private var fields = ManifestFields()
    @State private var original = ManifestFields()
    @State private var loading = true
    @State private var saving = false
    @State private var error: String?
    @State private var newTag = ""
    @State private var mode: Mode = .observe

    // The two run modes are mutually exclusive (the Go writer refuses both);
    // the picker enforces that. Mode is explicit state so picking "Periodic"
    // sticks even before you type the command.
    private enum Mode: String, CaseIterable, Identifiable {
        case observe = "Observe-only", periodic = "Periodic checks", longRunning = "Long-running"
        var id: String { rawValue }
    }
    private var dirty: Bool { fields != original }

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
