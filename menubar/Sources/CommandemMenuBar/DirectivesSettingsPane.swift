import SwiftUI

// DirectivesEditorSheet: the visual onboarding menu for the STANDARD directive
// modules (privacy / secrets / finish-honestly / commit-hygiene) that
// `commandem brief` propagates into every project's CLAUDE.md. A pure VIEW per
// the shell doctrine: it renders `commandem onboard --json` and mutates via
// `commandem onboard --enable|--disable|--set` + `commandem brief --apply`; no
// directive logic lives Swift-side. The CLI (`commandem onboard`) is the same
// config; this is its GUI.

// --- wire model (decodes `commandem onboard --json`) -------------------------

struct DirectiveModule: Decodable, Identifiable, Equatable {
    let id: String
    let title: String
    let enabled: Bool
    let params: [String: String]?
    func param(_ k: String) -> String { params?[k] ?? "" }
}

struct DirectiveModulesEnvelope: Decodable {
    let modules: [DirectiveModule]
    let path: String?
}

struct DirectivesEditorSheet: View {
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss

    @State private var modules: [DirectiveModule] = []
    @State private var loading = true
    @State private var status = ""
    @State private var statusIsError = false
    @State private var preview = ""
    @State private var showPreview = false
    @State private var confirmPropagate = false
    @State private var pseudonymDraft = ""
    @FocusState private var pseudonymFocused: Bool

    private let fixture: Bool
    init(commandemPath: String?) { self.commandemPath = commandemPath; self.fixture = false }
    init(fixtureModules: [DirectiveModule]) {
        self.commandemPath = nil; self.fixture = true
        _modules = State(initialValue: fixtureModules); _loading = State(initialValue: false)
    }

    private func module(_ id: String) -> DirectiveModule? { modules.first { $0.id == id } }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Standing directives", systemImage: "doc.text.magnifyingglass").font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Opt-in rules that propagate into every project's CLAUDE.md. Toggle what your fleet should follow, then push them to your projects. Your own CLAUDE.md prose is preserved.")
                .font(.caption).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal).padding(.bottom, 8)
            Divider()

            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List {
                    Section {
                        ForEach(modules) { m in moduleRow(m) }
                    } footer: {
                        Text("Enabled modules render above your directives.md prose. Configure the same set from the CLI with `commandem onboard`.")
                            .font(.caption2)
                    }
                    if showPreview {
                        Section("Preview (rendered into CLAUDE.md)") {
                            Text(preview.isEmpty ? "(no modules enabled)" : preview)
                                .font(.system(.caption, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                }
                .listStyle(.inset)

                Divider()
                HStack {
                    Button(showPreview ? "Hide preview" : "Show preview") {
                        showPreview.toggle()
                        if showPreview { loadPreview() }
                    }
                    Spacer()
                    Button("Propagate to all projects…") { confirmPropagate = true }
                        .help("Runs `commandem brief --apply`: writes the enabled directives into every project's CLAUDE.md (your prose preserved).")
                }
                .padding(Space.md)
            }

            if !status.isEmpty {
                Divider()
                Text(status).font(.caption)
                    .foregroundStyle(statusIsError ? StatusPalette.bad : .secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Space.md).padding(.vertical, 6)
            }
        }
        .frame(minWidth: 560, idealWidth: 620, minHeight: 480, idealHeight: 580)
        .task { if !fixture { await load() } }
        .confirmationDialog("Propagate directives to all projects?",
                            isPresented: $confirmPropagate, titleVisibility: .visible) {
            Button("Write to every project's CLAUDE.md") { propagate() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Runs `commandem brief --apply`. Only the managed directives block changes; your own prose in each CLAUDE.md is preserved byte-for-byte.")
        }
    }

    @ViewBuilder private func moduleRow(_ m: DirectiveModule) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Toggle(isOn: Binding(get: { m.enabled }, set: { setEnabled(m.id, $0) })) {
                Text(m.title)
            }
            if m.enabled {
                switch m.id {
                case "privacy":
                    Toggle("Hide commit email (use a GitHub noreply address)", isOn: Binding(
                        get: { m.param("hide_email") == "true" },
                        set: { setParam("privacy.hide_email", $0 ? "true" : "false") }))
                        .font(.caption)
                    HStack(spacing: 6) {
                        Text("Pseudonym").font(.caption).foregroundStyle(.secondary)
                        TextField("optional — blank = use your real name", text: $pseudonymDraft)
                            .textFieldStyle(.roundedBorder)
                            .font(.caption)
                            .focused($pseudonymFocused)
                            // Commit on Enter AND on focus loss (clicking any
                            // other control blurs the field first), so an edit
                            // isn't lost when the next reload resets the draft.
                            .onSubmit { commitPseudonym() }
                            .onChange(of: pseudonymFocused) { _, focused in
                                if !focused { commitPseudonym() }
                            }
                    }
                case "finish":
                    Picker("Tests", selection: Binding(
                        get: { m.param("tests").isEmpty ? "local" : m.param("tests") },
                        set: { setParam("finish.tests", $0) })) {
                        Text("Run locally").tag("local")
                        Text("Run on CI (remote)").tag("remote")
                    }
                    .pickerStyle(.segmented).labelsHidden()
                default:
                    EmptyView()
                }
            }
        }
        .padding(.vertical, 2)
    }

    // --- mutations (all through the CLI; reload after) -----------------------

    private func setEnabled(_ id: String, _ on: Bool) { run([on ? "--enable" : "--disable", id]) }
    private func setParam(_ kv: String, _ val: String) { run(["--set", "\(kv)=\(val)"]) }

    // commitPseudonym persists the draft only when it actually differs from the
    // saved value (so a blur with no change doesn't fire a needless subprocess).
    private func commitPseudonym() {
        let saved = module("privacy")?.param("pseudonym") ?? ""
        if pseudonymDraft != saved { setParam("privacy.pseudonym", pseudonymDraft) }
    }

    private func run(_ flags: [String]) {
        Task {
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["onboard"] + flags)
            if !r.ok { status = r.stderr.isEmpty ? r.output : r.stderr; statusIsError = true }
            else { status = "Saved. Push to your projects when ready."; statusIsError = false }
            await load()
            if showPreview { loadPreview() }
        }
    }

    private func propagate() {
        Task {
            // Commit a pending pseudonym edit FIRST (focus-loss usually handles
            // it, but be robust if Propagate is clicked with the field dirty),
            // else brief would propagate the stale pseudonym.
            let saved = module("privacy")?.param("pseudonym") ?? ""
            if pseudonymDraft != saved {
                _ = await CommandemExec.capture(commandemPath: commandemPath,
                    ["onboard", "--set", "privacy.pseudonym=\(pseudonymDraft)"])
            }
            status = "Propagating to your projects…"; statusIsError = false
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["brief", "--apply"])
            status = r.ok ? "Propagated to every project's CLAUDE.md." : (r.stderr.isEmpty ? r.output : r.stderr)
            statusIsError = !r.ok
        }
    }

    private func load() async {
        guard !fixture else { return }
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["onboard", "--json"])
        loading = false
        guard r.ok, let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(DirectiveModulesEnvelope.self, from: d) else {
            status = "Could not load directives (\(r.stderr.isEmpty ? "bad JSON" : r.stderr))."
            statusIsError = true
            return
        }
        modules = env.modules
        // Don't clobber an in-progress edit: only sync the draft from disk when
        // the field isn't focused (a reload fired by another control's mutation
        // must not wipe what the user is typing).
        if !pseudonymFocused {
            pseudonymDraft = module("privacy")?.param("pseudonym") ?? ""
        }
    }

    private func loadPreview() {
        Task {
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["onboard", "--preview"])
            preview = r.ok ? r.output.trimmingCharacters(in: .whitespacesAndNewlines) : ""
        }
    }
}
