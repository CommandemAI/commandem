import SwiftUI

// Fleet-level Bots page: squadron templates and Loadouts are shared by every
// project, so they live on one page of their own, not inside a project's Design
// tab. Personas are still per project (their files live in that project), so the
// page says so and has a project picker for them and for "Apply to project".
// Renders and dispatches only; BotsModel and the swarm verbs do the work.

/// The page body, injectable so a snapshot can draw it without a scroll view.
struct BotsFleetContent<Personas: View>: View {
    @ObservedObject var model: BotsModel
    let projects: [String]
    @Binding var project: String
    var modes: [WorkMode] = WorkModeStore.all()
    var profiles: AgentProfilesModel? = nil
    @ViewBuilder var personas: (String) -> Personas

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Text("Project for personas").font(.caption).foregroundStyle(.secondary)
                Picker("Project", selection: $project) {
                    ForEach(projects, id: \.self) { Text($0).tag($0) }
                }
                .labelsHidden()
                .frame(maxWidth: 240)
                .accessibilityIdentifier("botsFleet.project")
                Spacer()
            }
            BotsSectionContent(model: model, project: project, projects: projects, modes: modes,
                               profiles: profiles, explicitApplyTarget: true) {
                personas(project)
            }
        }
    }
}

/// The work pane: owns the models and the chosen project.
struct BotsFleetPane: View {
    let commandemPath: String?
    let projects: [String]
    var contextProject: String?
    @State private var project: String = ""
    @StateObject private var model: BotsModel
    @StateObject private var profiles: AgentProfilesModel

    init(commandemPath: String?, projects: [String], contextProject: String? = nil) {
        self.commandemPath = commandemPath
        self.projects = projects
        self.contextProject = contextProject
        _model = StateObject(wrappedValue: BotsModel { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 60)
        })
        _profiles = StateObject(wrappedValue: AgentProfilesModel(run: { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 60)
        }, generateRun: { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 180)
        }))
    }

    private var chosen: String {
        if !project.isEmpty, projects.contains(project) { return project }
        if let c = contextProject, projects.contains(c) { return c }
        return projects.first ?? ""
    }

    var body: some View {
        ScrollView {
            BotsFleetContent(model: model, projects: projects,
                             project: Binding(get: { chosen }, set: { project = $0 }),
                             profiles: profiles) { p in
                AgentPersonaSettingsPane(project: p, commandemPath: commandemPath).id(p)
            }
            .padding(Space.lg)
        }
        .task {
            await model.loadList()
            await model.loadDefault(project: chosen)
        }
        .onChange(of: chosen) { _, p in Task { await model.loadDefault(project: p) } }
        .accessibilityIdentifier("botsFleet.pane")
    }
}

/// What Design > Bots shows for one release: the section moved to its own page.
struct BotsMovedNotice: View {
    var open: () -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Bots moved").font(.headline)
            Text("Squadron templates, Loadouts and personas now have their own page, because templates and Loadouts are shared by every project.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Button("Open Bots", action: open)
                .accessibilityIdentifier("design.bots.open")
        }
        .padding(Space.lg)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
