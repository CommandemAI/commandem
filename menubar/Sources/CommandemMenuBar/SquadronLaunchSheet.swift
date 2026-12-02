import SwiftUI

// "Launch squadron..." sheet. Steps in one scroll: template, project, Loadouts,
// Preview, then Launch. All CLI work goes through SquadronLaunchModel's injected
// runner (off the main actor). The sheet only renders and dispatches.

struct SquadronLaunchSheet: View {
    @ObservedObject var model: SquadronLaunchModel
    let projects: [String]
    var modes: [WorkMode] = WorkModeStore.all()
    var openBridge: () -> Void = {}
    var close: () -> Void = {}
    /// Opens the fleet Bots page (nil hides the link).
    var manageTemplates: (() -> Void)?
    /// The project the owner is looking at; its default template prefills.
    var contextProject: String?
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            VStack(spacing: 0) {
                header
                Divider()
                ScrollView {
                    VStack(alignment: .leading, spacing: Space.md) {
                        if let e = model.loadError { SquadronLaunchNote(text: e, bad: true) }
                        templateCard
                        projectCard
                        loadoutCard
                        previewCard
                    }
                    .padding(Space.lg)
                }
                Divider()
                footer
            }
            .frame(minWidth: 620, idealWidth: 680, minHeight: 560, idealHeight: 720)
            .background(Color(nsColor: .windowBackgroundColor))
        }
        .task { if model.templates.isEmpty { await model.loadTemplates(contextProject: contextProject) } }
    }

    private var header: some View {
        HStack {
            Label("Launch squadron", systemImage: "person.3.fill").font(.headline)
            Text("Preview a template, then dispatch its workers")
                .font(.caption).foregroundStyle(.secondary)
            Spacer()
            Button("Close", action: close).keyboardShortcut(.cancelAction)
        }
        .padding()
    }

    private func step(_ n: Int, _ title: String) -> some View {
        Text("\(n). \(title)").font(.subheadline.weight(.semibold))
    }

    private var templateCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                step(1, "Template")
                Spacer()
                if let manageTemplates {
                    Button("Manage templates", action: manageTemplates)
                        .buttonStyle(.link).controlSize(.small)
                        .accessibilityIdentifier("squadronLaunch.manageTemplates")
                }
            }
            if let note = model.prefillNote { SquadronLaunchNote(text: note) }
            if model.templates.isEmpty {
                SquadronLaunchNote(text: "No saved templates yet. Save one with commandem swarm template save.")
            } else {
                Picker("Template", selection: Binding(
                    get: { model.selection.template },
                    set: { name in
                        if let row = model.templates.first(where: { $0.name == name }) {
                            Task { await model.chooseTemplate(row) }
                        }
                    })) {
                    ForEach(model.templates) { Text($0.name).tag($0.name) }
                }
                .accessibilityIdentifier("squadronLaunch.template")
                if let d = model.templates.first(where: { $0.name == model.selection.template })?.description, !d.isEmpty {
                    Text(d).font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
    }

    private var projectCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            step(2, "Project")
            if model.shape.projectParam != nil {
                Picker("Project", selection: Binding(
                    get: { model.selection.project },
                    set: { model.selection.project = $0 })) {
                    Text("Choose a project").tag(String?.none)
                    ForEach(projects, id: \.self) { Text($0).tag(String?.some($0)) }
                }
                .accessibilityIdentifier("squadronLaunch.project")
            } else {
                Text("This template names its own projects.").font(.caption).foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
    }

    private var loadoutCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            step(3, "Loadouts")
            if let why = model.shape.noPickerReason {
                SquadronLaunchNote(text: why)
            }
            if model.shape.routingLoadoutParam != nil {
                SquadronLoadoutPickerRow(
                    title: "Whole squadron",
                    selection: Binding(get: { model.selection.loadouts.squadronWide },
                                       set: { model.selection.loadouts.squadronWide = $0 }),
                    modes: modes)
            } else if let fixed = model.shape.routingFixedLoadout {
                Text("Whole squadron: Loadout \"\(fixed)\" is fixed by the template.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(model.shape.workers, id: \.index) { w in
                let label = "Worker \(w.index)" + (w.taskHint.map { ": " + String($0.prefix(48)) } ?? "")
                if w.loadoutParam != nil {
                    SquadronLoadoutPickerRow(
                        title: label,
                        selection: Binding(get: { model.selection.loadouts.perWorker[w.index] },
                                           set: { model.selection.loadouts.perWorker[w.index] = $0 }),
                        modes: modes)
                } else if let fixed = w.fixedLoadout {
                    Text("\(label): Loadout \"\(fixed)\" is fixed by the template.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Text("A worker's own Loadout beats the squadron-wide one. A Loadout never lifts the tool floor.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
    }

    private var previewCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                step(4, "Preview")
                Spacer()
                if model.preview == .running { ProgressView().controlSize(.small) }
                Button("Preview") { Task { await model.runPreview() } }
                    .disabled(!model.canPreview)
                    .accessibilityIdentifier("squadronLaunch.preview")
            }
            if let why = model.previewProblem, model.currentPreview == nil, model.preview == .idle {
                Text(why).font(.caption).foregroundStyle(.secondary)
            }
            switch model.preview {
            case .failed(let why): SquadronLaunchNote(text: why, bad: true)
            default: EmptyView()
            }
            if let p = model.currentPreview { SquadronPreviewBody(preview: p) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
    }

    private var footer: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            if case .done(let r) = model.launch {
                HStack {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(appearance.tone(.good))
                    Text(r.swarmID.map { "Launched squadron \($0)" } ?? "Launched").font(.callout.weight(.medium))
                    Spacer()
                    Button("Show in Bridge") { openBridge(); close() }
                }
                ForEach(r.lines, id: \.self) { Text($0).font(.caption).foregroundStyle(.secondary) }
            }
            if case .failed(let why) = model.launch { SquadronLaunchNote(text: why, bad: true) }
            HStack {
                if let why = model.launchBlockReason, model.launch != .running {
                    Text(why).font(.caption).foregroundStyle(.secondary).lineLimit(3)
                }
                Spacer()
                if model.launch == .running { ProgressView().controlSize(.small) }
                Button("Launch") { Task { await model.runLaunch() } }
                    .buttonStyle(.borderedProminent)
                    .disabled(!model.canLaunch)
                    .accessibilityIdentifier("squadronLaunch.launch")
            }
        }
        .padding()
    }
}

private struct SquadronLaunchNote: View {
    let text: String
    var bad = false
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        Text(text).font(.caption)
            .foregroundStyle(bad ? appearance.tone(.failed) : appearance.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

/// The resolved plan: per worker agent/model/mode, where each field came from,
/// not-applied settings, blockers, and the CLI's spawn effects text verbatim.
struct SquadronPreviewBody: View {
    let preview: SquadronPreview
    @Environment(\.overviewAppearance) private var appearance

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            ForEach(Array(preview.workers.enumerated()), id: \.offset) { i, w in
                VStack(alignment: .leading, spacing: 2) {
                    Text("Worker \(i + 1): \(w.project)").font(.callout.weight(.medium))
                    Text(String(w.task.prefix(120))).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    Text(Self.resolved(w)).font(.caption.monospaced())
                    if let v = w.loadout_applied {
                        let from = (v.from_loadout ?? []).isEmpty ? "no fields" : v.from_loadout!.joined(separator: ", ")
                        Text("Loadout \"\(v.name)\" (\(v.source == "worker" ? "this worker's own" : "squadron-wide")) set: \(from)")
                            .font(.caption).foregroundStyle(.secondary)
                        ForEach(v.not_applied ?? [], id: \.self) {
                            Text("Not applied: \($0)").font(.caption).foregroundStyle(appearance.tone(.needsYou))
                        }
                    }
                }
            }
            ForEach(preview.loadout_blockers ?? [], id: \.self) {
                Label($0, systemImage: "xmark.octagon.fill").font(.caption).foregroundStyle(appearance.tone(.failed))
            }
            ForEach(preview.execution_blockers ?? [], id: \.self) {
                Label($0, systemImage: "xmark.octagon.fill").font(.caption).foregroundStyle(appearance.tone(.failed))
            }
            if !preview.effectLines.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    Text("What launching does").font(.caption.weight(.semibold))
                    ForEach(preview.effectLines, id: \.self) { Text($0).font(.caption).textSelection(.enabled) }
                    if let b = preview.execution_boundary { Text(b).font(.caption).foregroundStyle(.secondary) }
                }
                .padding(Space.sm)
                .background(appearance.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
    }

    static func resolved(_ w: SquadronPreview.Worker) -> String {
        let r = w.routing
        let parts = [("agent", r?.agent), ("model", r?.model), ("effort", r?.effort), ("account", r?.account)]
            .compactMap { k, v in (v ?? "").isEmpty ? nil : "\(k) \(v!)" }
        var line = parts.isEmpty ? "routing resolves at dispatch" : parts.joined(separator: " · ")
        if let m = w.loadout_applied?.mode, !m.isEmpty { line += " · mode \(m)" }
        return line
    }
}

/// Owns the model for one presentation so the window adds a single sheet.
struct SquadronLaunchSheetHost: View {
    let commandemPath: String?
    let projects: [String]
    var openBridge: () -> Void = {}
    var contextProject: String?
    @Environment(\.dismiss) private var dismiss
    @StateObject private var model: SquadronLaunchModel

    var manageTemplates: (() -> Void)?

    init(commandemPath: String?, projects: [String], contextProject: String? = nil, openBridge: @escaping () -> Void = {},
         manageTemplates: (() -> Void)? = nil) {
        self.manageTemplates = manageTemplates
        self.commandemPath = commandemPath
        self.projects = projects
        self.contextProject = contextProject
        self.openBridge = openBridge
        _model = StateObject(wrappedValue: SquadronLaunchModel { args in
            // Off the main actor. Launch runs the workers in the foreground, so no short cap.
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 3600)
        })
    }

    var body: some View {
        SquadronLaunchSheet(model: model, projects: projects, openBridge: openBridge, close: { dismiss() },
                            manageTemplates: manageTemplates, contextProject: contextProject)
    }
}
