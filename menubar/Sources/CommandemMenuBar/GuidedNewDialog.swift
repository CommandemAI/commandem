import AppKit
import SwiftUI
import UniformTypeIdentifiers

// GuidedNewView is the guided "New project" wizard (roadmap #26): a
// three-step convenience flow: pick a starter, name it, then review creation.
// Workspace starters create only; coding starters can stage a build task.
// PURE SHELL over existing CLI verbs: `recipe ls`
// (the gallery), `new` (scaffold + register), `health --apply` (quality
// tooling), `recipe run` (render the blueprint prompt), and `design` /
// `enqueue` (stage ONE task). The Go core owns scaffolding, registration,
// health fixes, template rendering, and the staging doctrine. Coding build
// tasks remain plan-only until approved; workspace creation queues nothing.
//
// Storm-safety (the RenderWatch lesson): no shared hover state, no
// cross-row .animation; step transitions are plain state swaps.
struct GuidedNewView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    private let onCreated: ((CreatedProjectOpenTarget) -> Void)?
    @Environment(\.dismiss) private var dismiss

    enum Step: Int { case type = 1, describe = 2, review = 3 }
    @State private var step: Step = .type

    // Step 1: blueprint gallery (loaded from `commandem recipe ls --json`).
    @State private var blueprints: [GuidedBlueprint] = []
    @State private var blueprintsError = ""
    @State private var blueprintsNotice = ""
    @State private var loadingBlueprints = false
    @State private var selected: String?

    // Step 2: describe it.
    @State private var name = ""
    @State private var brief = ""
    @State private var designURL = ""
    @State private var designFile: String?
    @State private var showFilePicker = false

    // Where new projects are created. A small persisted pref (defaults to
    // ~/Code, the long-standing convention) surfaced as a compact
    // "Create in:" row on the describe step; NSOpenPanel picks a folder.
    @State private var parentDir: String
    private let parentDefaults: UserDefaults?
    private let privateCreation: GuidedPrivateCreationContext?
    private static let parentDirectoryKey = "commandem.newProjectParentDir"

    // Step 3: sequential creation checklist.
    @State private var creating = false
    @State private var finished = false
    @State private var progress: [GuidedStepItem] = []

    // Fixture mode (the snapshot harness): pre-seeded gallery, no polling,
    // no subprocess -- the same pattern as MissionControlFixture.
    private let isFixture: Bool
    private let fixtureRegistrationReady: Bool
#if DEBUG
    private var fixtureCreationProbe: GuidedCreationFixtureProbe? = nil
    private var fixtureParentDirectory: String? = nil
#endif

    init(model: CommandemModel, fixtureBlueprints: [GuidedBlueprint]? = nil,
         fixtureStep: Step = .type, fixtureSelection: String? = nil,
         fixtureName: String = "", fixtureFinished: Bool = false,
         fixtureError: String = "", fixtureRegistrationReady: Bool = true,
         fixtureProgress: [GuidedStepItem] = [],
         privateDemoParentDirectory: String? = nil,
         onCreated: ((CreatedProjectOpenTarget) -> Void)? = nil) {
        self.model = model
        self.onCreated = onCreated
        if let directory = privateDemoParentDirectory {
            privateCreation = GuidedPrivateCreationContext(directory: directory)
            parentDefaults = nil
            _parentDir = State(initialValue: directory)
        } else {
            privateCreation = nil
            let defaults = UserDefaults.standard
            parentDefaults = defaults
            _parentDir = State(initialValue: defaults.string(forKey: Self.parentDirectoryKey)
                               ?? NSHomeDirectory() + "/Code")
        }
        isFixture = fixtureBlueprints != nil
        self.fixtureRegistrationReady = fixtureRegistrationReady
        if let f = fixtureBlueprints {
            _blueprints = State(initialValue: f)
            // Pre-select the first card so the snapshot shows the accent state.
            _selected = State(initialValue: fixtureSelection ?? f.first?.name)
            _step = State(initialValue: fixtureStep)
            _name = State(initialValue: fixtureName)
            _finished = State(initialValue: fixtureFinished)
            _progress = State(initialValue: fixtureProgress)
            _blueprintsError = State(initialValue: fixtureError)
        }
    }

#if DEBUG
    /// Fixture-only setup; production initializer retains only its callback.
    init(fixtureCreationProbe: GuidedCreationFixtureProbe,
         model: CommandemModel, fixtureBlueprints: [GuidedBlueprint],
         fixtureStep: Step, fixtureSelection: String?, fixtureName: String,
         fixtureBrief: String = "", privateDemoParentDirectory: String? = nil,
         fixtureParentDirectory: String? = nil,
         onCreated: ((CreatedProjectOpenTarget) -> Void)? = nil) {
        self.init(model: model, fixtureBlueprints: fixtureBlueprints,
                  fixtureStep: fixtureStep, fixtureSelection: fixtureSelection,
                  fixtureName: fixtureName,
                  privateDemoParentDirectory: privateDemoParentDirectory,
                  onCreated: onCreated)
        self.fixtureCreationProbe = fixtureCreationProbe
        self.fixtureParentDirectory = fixtureParentDirectory
        _brief = State(initialValue: fixtureBrief)
    }
#endif

    @ViewBuilder var body: some View {
        if let defaults = parentDefaults {
            wizard.onReceive(NotificationCenter.default.publisher(
                for: UserDefaults.didChangeNotification)) { _ in
                let current = defaults.string(forKey: Self.parentDirectoryKey) ?? NSHomeDirectory() + "/Code"
                if current != parentDir { parentDir = current }
            }
        } else {
            wizard
        }
    }

    @ViewBuilder private var wizard: some View {
        let _ = RenderWatch.tick("GuidedNewView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("New project (guided)", systemImage: "wand.and.stars")
                    .font(.title2).bold()
                Spacer()
                Text("Step \(step.rawValue) of 3")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding()
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    switch step {
                    case .type: typeStep
                    case .describe: describeStep
                    case .review: reviewStep
                    }
                }
                .padding()
                .frame(maxWidth: .infinity, alignment: .leading)
            }

            Divider()
            footer.padding()
        }
        .frame(minWidth: 640, idealWidth: 720, minHeight: 560, idealHeight: 640)
        .task {
#if DEBUG
            if isFixture, let probe = fixtureCreationProbe {
                probe.install(start: { [weak probe] in
                    // The actual footer must exist and be enabled; this seam
                    // never bypasses the same installed UI admission fields.
                    guard step == .review, !finished, !creating,
                          describeReady, selected != nil else { return nil }
                    return Task { @MainActor [weak probe] in
                        await createProject()
                        probe?.complete()
                    }
                }, readSnapshot: {
                    .init(creating: creating, finished: finished,
                          canCreate: step == .review && !finished && !creating
                            && describeReady && selected != nil,
                          progress: progress.map(\.state))
                })
            }
#endif
            guard !isFixture, blueprints.isEmpty else { return }
            await loadBlueprints()
        }
        .fileImporter(isPresented: $showFilePicker,
                      allowedContentTypes: [.html, .png, .jpeg]) { result in
            if case .success(let url) = result {
                designFile = url.path
                designURL = ""
            }
        }
    }

    // MARK: step 1 -- choose a starting point

    private var typeStep: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("How would you like to start?").font(.headline)
            Text(privateCreation == nil
                 ? "Choose a workspace for documents or everyday work, or a starter for a website or app."
                 : "Choose a workspace for documents or everyday work.")
                .font(.caption).foregroundStyle(.secondary)
            if loadingBlueprints {
                HStack(spacing: Space.sm) {
                    ProgressView().controlSize(.small)
                    Text("Loading starters…").font(.caption).foregroundStyle(.secondary)
                }
            } else if !blueprintsError.isEmpty {
                Text(blueprintsError).font(.caption).foregroundStyle(StatusPalette.bad)
            }
            if !blueprintsNotice.isEmpty {
                Text(blueprintsNotice).font(.caption).foregroundStyle(.secondary)
            }
            ForEach(GuidedBlueprint.Category.allCases, id: \.self) { category in
                let group = blueprints.filter { $0.category == category }
                if !group.isEmpty {
                    Text(category.title).font(.subheadline.weight(.semibold))
                        .padding(.top, Space.xs)
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 250), spacing: Space.sm)],
                              spacing: Space.sm) {
                        ForEach(group) { b in blueprintCard(b) }
                    }
                }
            }
        }
    }

    private func blueprintCard(_ b: GuidedBlueprint) -> some View {
        let isSelected = selected == b.name
        return Button {
            selected = b.name
        } label: {
            HStack(alignment: .top, spacing: Space.sm) {
                Image(systemName: GuidedBlueprint.icon(for: b.name))
                    .font(.title3)
                    .foregroundStyle(isSelected ? Color.accentColor : Color.secondary)
                    .frame(width: 26)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: Space.xs) {
                        Text(GuidedBlueprint.prettyTitle(for: b.name))
                            .font(.callout.weight(.semibold))
                        Text(b.category.rawValue)
                            .font(.caption2)
                            .padding(.horizontal, Space.xs).padding(.vertical, 1)
                            .background(Color.secondary.opacity(0.12), in: Capsule())
                            .foregroundStyle(.secondary)
                    }
                    Text(b.displayDescription)
                        .font(.caption).foregroundStyle(.secondary)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                if isSelected {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(Color.accentColor)
                }
            }
            .padding(Space.sm)
            .frame(maxWidth: .infinity, minHeight: 64, alignment: .topLeading)
            .background(isSelected ? Color.accentColor.opacity(0.10)
                                   : Color.secondary.opacity(0.06),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(isSelected ? Color.accentColor
                                         : Color.secondary.opacity(0.2),
                              lineWidth: isSelected ? 2 : 1))
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(GuidedBlueprint.prettyTitle(for: b.name)), \(b.category.rawValue). \(b.displayDescription)")
        .accessibilityValue(isSelected ? "Selected" : "Not selected")
        .accessibilityHint("Select this starting point")
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    // MARK: step 2 -- describe it

    private var describeStep: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Name it").font(.headline)
                TextField("project-name", text: $name)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(.body, design: .monospaced))
                    .autocorrectionDisabled()
                    .frame(maxWidth: 320)
                if name.isEmpty {
                    Text("Lowercase letters, digits, and dashes (e.g. my-project). Becomes the folder name under \(displayParentDir).")
                        .font(.caption).foregroundStyle(.secondary)
                } else if !nameValid {
                    Text("Use lowercase letters, digits, and dashes only (e.g. my-project).")
                        .font(.caption).foregroundStyle(StatusPalette.bad)
                } else if let privateCreation, !privateCreation.parentIsValid {
                    Text("The private creation folder is unavailable. Recreate this isolated client before continuing.")
                        .font(.caption).foregroundStyle(StatusPalette.bad)
                } else if dirExists {
                    Text("\(displayProjectDir) already exists. Pick a different name.")
                        .font(.caption).foregroundStyle(StatusPalette.bad)
                } else {
                    Text("Will be created at \(displayProjectDir).")
                        .font(.caption).foregroundStyle(.secondary)
                }
                HStack(spacing: Space.sm) {
                    Text("Create in:")
                        .font(.caption.weight(.semibold))
                    Text(displayParentDir)
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                    if privateCreation == nil {
                        Button("Change…") { chooseParentDir() }
                            .controlSize(.small)
                            .help("Pick the folder new projects are created in (persisted)")
                    }
                }
                .padding(.top, 2)
            }

            if creationOnly {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Label(GuidedBlueprint.prettyTitle(for: selected ?? ""),
                          systemImage: GuidedBlueprint.icon(for: selected ?? ""))
                        .font(.headline)
                    Text(GuidedBlueprint.setupSummary(for: selected ?? ""))
                        .font(.callout).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    Text("Ready for Files and Chat. No build task is queued and no agent runs.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            } else {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Describe it").font(.headline)
                Text("What it is, who it's for, the tone -- the build treats this as the source of truth. (The mic key on the keyboard dictates.)")
                    .font(.caption).foregroundStyle(.secondary)
                TextField("e.g. A landing page for my dog-walking service in Oakland: friendly, trustworthy, one clear booking button…",
                          text: $brief, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(4...10)
            }
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("Attach a design (optional)").font(.headline)
                Text("A Figma link, a published claude.ai artifact link, or a local mockup file. The build will match it.")
                    .font(.caption).foregroundStyle(.secondary)
                if let f = designFile {
                    HStack(spacing: Space.xs) {
                        Image(systemName: "doc.badge.arrow.up").foregroundStyle(StatusPalette.info)
                        Text((f as NSString).lastPathComponent)
                            .font(.caption.monospaced())
                            .lineLimit(1).truncationMode(.middle)
                        Button {
                            designFile = nil
                        } label: {
                            Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                        }
                        .buttonStyle(.plain)
                        .help("Remove the mockup")
                    }
                    .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
                    .background(Color.secondary.opacity(0.08), in: Capsule())
                } else {
                    HStack(spacing: Space.sm) {
                        TextField("https://figma.com/design/… or https://claude.ai/public/artifacts/…",
                                  text: $designURL)
                            .textFieldStyle(.roundedBorder)
                        Button("Choose mockup…") { showFilePicker = true }
                    }
                }
            }
            }
        }
    }

    // MARK: step 3 -- review & create

    private var reviewStep: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text(finished && creationOnly ? "Workspace created" : "Review & create").font(.headline)

            VStack(alignment: .leading, spacing: Space.sm) {
                summaryRow("square.grid.2x2", "Starter",
                           selected.map { GuidedBlueprint.prettyTitle(for: $0) } ?? "")
                summaryRow("folder", "Location", displayProjectDir)
                if !creationOnly { summaryRow("text.alignleft", "Brief", brief) }
                if !creationOnly, let ref = designRef {
                    summaryRow("paintbrush", "Design",
                               designFile != nil ? (ref as NSString).lastPathComponent : ref)
                }
            }
            .padding(Space.md)
            .frame(maxWidth: .infinity, alignment: .leading)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                           in: RoundedRectangle(cornerRadius: Radius.md))

            if progress.isEmpty && !finished {
                Text(creationOnly
                     ? GuidedBlueprint.setupSummary(for: selected ?? "") + " No build task is queued and no agent runs."
                     : "This creates the project folder, sets up quality tooling (git, commit hooks, a starter roadmap), and stages the build task. Nothing runs until you approve it.")
                    .font(.callout).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            } else if !progress.isEmpty {
                VStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(progress) { item in progressRow(item) }
                }
                .padding(Space.md)
                .frame(maxWidth: .infinity, alignment: .leading)
                .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                               in: RoundedRectangle(cornerRadius: Radius.md))
            }

            if finished {
                VStack(alignment: .leading, spacing: Space.xs) {
                    HStack(spacing: Space.sm) {
                        Image(systemName: "checkmark.seal.fill")
                            .foregroundStyle(StatusPalette.good)
                        Text(privateCreation != nil ? "Created and registered in the private project list. Nothing started."
                             : creationOnly ? "Created. Ready for Files and Chat."
                                            : "Staged. Nothing runs until you approve.")
                            .font(.callout.weight(.semibold))
                    }
                    Text(privateCreation != nil ? "Close this dialog to queue a plan from Command Center."
                         : creationOnly ? "Open your workspace to add files or start a conversation. No approval is needed."
                                        : "Review and approve the build task from Command Center (or `commandem queue`).")
                        .font(.caption).foregroundStyle(.secondary)
                    if privateCreation == nil && creationOnly && !createdProjectVisible {
                        Text("Refreshing the project list before opening your workspace. You can refresh again or finish and open it from the sidebar later.")
                            .font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
    }

    private func summaryRow(_ icon: String, _ label: String, _ value: String) -> some View {
        HStack(alignment: .top, spacing: Space.sm) {
            Image(systemName: icon).foregroundStyle(.secondary).frame(width: 18)
            Text(label).font(.caption.weight(.semibold)).frame(width: 60, alignment: .leading)
            Text(value).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func progressRow(_ item: GuidedStepItem) -> some View {
        HStack(alignment: .top, spacing: Space.sm) {
            switch item.state {
            case .running:
                ProgressView().controlSize(.small).frame(width: 18)
            case .ok:
                Image(systemName: "checkmark.circle.fill")
                    .foregroundStyle(StatusPalette.good).frame(width: 18)
            case .warn:
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(StatusPalette.warn).frame(width: 18)
            case .fail:
                Image(systemName: "xmark.circle.fill")
                    .foregroundStyle(StatusPalette.bad).frame(width: 18)
            }
            VStack(alignment: .leading, spacing: 1) {
                Text(item.label).font(.callout)
                switch item.state {
                case .warn(let note), .fail(let note):
                    Text(note).font(.caption).foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                default:
                    EmptyView()
                }
            }
        }
    }

    // MARK: footer navigation

    @ViewBuilder private var footer: some View {
        HStack(spacing: Space.md) {
            if finished {
                if privateCreation == nil && creationOnly && !createdProjectVisible {
                    Button("Refresh") { model.refreshProjectsFromStatus() }
                }
                Spacer()
                // This private client owns creation only; completion must not
                // enter shared chats, registry state or normal navigation.
                if privateCreation == nil {
                    if creationOnly {
                        Button("Open Files") { openCreatedWorkspace(.files) }
                            .buttonStyle(.borderedProminent)
                            .disabled(!createdProjectVisible)
                        Button("Open Chat") { openCreatedWorkspace(.chat) }
                            .disabled(!createdProjectVisible)
                    } else {
                        Button("Open \(ProductWorkspace.commandCenter.title)") { openMissionControl() }
                            .buttonStyle(.borderedProminent)
                    }
                }
                Button("Done") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            } else {
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                    .disabled(creating)
                Spacer()
                if step != .type {
                    Button("Back") { step = Step(rawValue: step.rawValue - 1) ?? .type }
                        .disabled(creating)
                }
                switch step {
                case .type:
                    Button("Next") { step = .describe }
                        .keyboardShortcut(.defaultAction)
                        .disabled(selected == nil)
                case .describe:
                    Button("Next") { step = .review }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!describeReady)
                case .review:
                    Button("Create project") { Task { await createProject() } }
                        .keyboardShortcut(.defaultAction)
                        .buttonStyle(.borderedProminent)
                        .disabled(creating || !describeReady || selected == nil)
                }
            }
        }
    }

    // MARK: validation + derived

    private var nameValid: Bool {
        name.range(of: "^[a-z0-9]([a-z0-9-]*[a-z0-9])?$",
                   options: .regularExpression) != nil
    }
    // The effective parent dir: the pref, trailing slash trimmed; an emptied
    // pref falls back to the ~/Code default rather than creating at "/".
    private var effectiveParentDir: String {
#if DEBUG
        // A supplied invalid fixture parent never falls through to the gallery's
        // historical display-only developer path. Creation admission refuses it.
        if let fixtureParentDirectory { return fixtureParentDirectory }
#endif
        if let privateCreation { return privateCreation.directory }
        if isFixture { return "/Users/dev/Workspaces" }
        var p = parentDir.trimmingCharacters(in: .whitespaces)
        while p.count > 1 && p.hasSuffix("/") { p = String(p.dropLast()) }
        return p.isEmpty ? NSHomeDirectory() + "/Code" : p
    }
    private var projectDir: String { effectiveParentDir + "/" + name }
    // ~-abbreviated forms for display.
    private var displayParentDir: String {
        if privateCreation != nil { return effectiveParentDir }
        return (effectiveParentDir as NSString).abbreviatingWithTildeInPath
    }
    private var displayProjectDir: String {
        if privateCreation != nil { return projectDir }
        return (projectDir as NSString).abbreviatingWithTildeInPath
    }

    // chooseParentDir runs the directory picker and persists the choice
    // (the original normal defaults key), so the wizard remembers it across runs.
    private func chooseParentDir() {
        guard let defaults = parentDefaults else { return }
        chooseDirectory(message: "New projects will be created inside this folder.") { path in
            parentDir = path
            defaults.set(path, forKey: Self.parentDirectoryKey)
        }
    }
    private var dirExists: Bool {
#if DEBUG
        if !fixtureParentAdmitted { return true }
#endif
        if let privateCreation, !privateCreation.parentIsValid { return true }
        return nameValid && FileManager.default.fileExists(atPath: projectDir)
    }
    private var describeReady: Bool {
#if DEBUG
        if !fixtureParentAdmitted { return false }
#endif
        if let privateCreation, !privateCreation.allows(blueprint: selected) { return false }
        return nameValid && !dirExists
            && GuidedCreationPlan.isDescriptionReady(blueprint: selected, brief: brief)
    }
    private var creationOnly: Bool { GuidedBlueprint.isCreationOnly(selected ?? "") }
    private var createdProjectVisible: Bool {
        if isFixture { return fixtureRegistrationReady }
        return model.projects.contains {
            GuidedCreationPlan.matchesCreatedProject(name: $0.name, directory: $0.workingDir,
                                                     expectedName: name, expectedDirectory: projectDir)
        }
    }
    private var designRef: String? {
        if let f = designFile { return f }
        let u = designURL.trimmingCharacters(in: .whitespaces)
        return u.isEmpty ? nil : u
    }

    // MARK: data

    private func loadBlueprints() async {
        loadingBlueprints = true
        defer { loadingBlueprints = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["recipe", "ls", "--json"])
        guard r.ok, let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(GuidedRecipeEnvelope.self, from: d) else {
            blueprintsError = r.combined.isEmpty ? "recipe ls exited \(r.exitCode)"
                                                 : firstLine(r.combined)
            return
        }
        // A user recipe can shadow a builtin, so recipe names alone do not
        // prove that this CLI can create a workspace. Intersect both surfaces.
        let templates = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                    ["new", "--list"])
        let supported = GuidedBlueprint.workspaceTemplates(in: templates.output,
                                                            succeeded: templates.ok)
        blueprints = GuidedBlueprint.offered(from: env.recipes, supportedTemplates: supported)
        if let privateCreation {
            blueprints = blueprints.filter { privateCreation.allows(blueprint: $0.name) }
        }
        if supported.count < GuidedBlueprint.workspaceNames.count {
            blueprintsNotice = templates.ok
                ? "Documents, simple, and blank starters require an updated Commandem CLI. Unsupported choices are hidden."
                : "Could not check workspace starter support. Website and app starters remain available; update Commandem or try again."
        }
        if blueprints.isEmpty {
            blueprintsError = "No supported starter blueprints found. Update Commandem and try again."
        }
    }

#if DEBUG
    private var fixtureParentAdmitted: Bool {
        guard let fixtureParentDirectory else { return true }
        guard isFixture, let fixtureCreationProbe else { return false }
        return GuidedAppTestDriverSlice.admitsCreationParent(fixtureParentDirectory,
                                                             probe: fixtureCreationProbe)
    }
#endif

    // MARK: create (the sequential shell steps)

    private func createProject() async {
        guard !creating, !finished else { return }
#if DEBUG
        guard fixtureParentAdmitted else {
            progress = [GuidedStepItem(label: "Create project", state: .fail("Invalid private fixture parent."))]
            return
        }
#endif
        creating = true
        progress = []
        defer { creating = false }
        guard let type = selected else { return }
        if let privateCreation, !privateCreation.allows(blueprint: type) || !describeReady {
            progress.append(GuidedStepItem(label: "Create project", state: .fail(
                "Private creation requires an admitted directory and a workspace starter.")))
            return
        }
        let plan = GuidedCreationPlan(blueprint: type, name: name, projectDir: projectDir,
                                      brief: brief, designRef: designRef)
        var renderedTask = ""
        for action in plan.actions {
            switch action {
            case .create(let args):
                guard await runStep("Create the project folder (\(displayProjectDir))", args,
                                    preserveFailure: plan.creationOnly) != nil else { return }
                // `new` owns registration. Reflect it immediately, even if a
                // later coding-only setup/staging step fails.
                if privateCreation == nil {
                    model.refreshProjectsFromStatus()
                }
                // The private client's status is a flat projects/runs payload,
                // not the ordinary polaris envelope. Its owning store refreshes
                // that registry when this creation-only dialog dismisses.
            case .quality(let args):
                await runSoftStep("Set up quality tooling (hooks, roadmap, gitignore)", args,
                                  warnNote: "Some checks are still open. The build task's quality bar covers them.")
            case .design(let args):
                guard await runStep("Attach the design and stage the build task", args) != nil else { return }
            case .render(let args):
                guard let task = await runStep(
                    "Prepare the build task from the \(GuidedBlueprint.prettyTitle(for: type)) starter", args) else { return }
                renderedTask = task
            case .enqueue(let project):
                guard await runStep("Stage the build task (nothing runs yet)",
                                    ["enqueue", project, GuidedCreationPlan.withRoadmapFirstInstructions(renderedTask)]) != nil else { return }
            }
        }

        finished = true
        model.flash(privateCreation != nil ? "Created and registered in the private project list. Nothing started."
                    : plan.creationOnly ? "Created \(name). Ready for Files and Chat."
                                        : "Staged the \(name) build. Approve it from Command Center.")
        if privateCreation == nil {
            onCreated?(.successfulCreation(directory: projectDir, name: name,
                postOpenHint: plan.creationOnly ? nil : .buildTaskStaged))
            dismiss()
        }
    }

    // runStep shells one commandem verb, tracking it as a checklist row.
    // Returns the captured output on success, nil on failure (caller stops).
    private func runStep(_ label: String, _ args: [String], preserveFailure: Bool = false) async -> String? {
        let idx = progress.count
        progress.append(GuidedStepItem(label: label, state: .running))
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args,
            environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))
        if r.ok {
            progress[idx].state = .ok
            return r.output
        }
        progress[idx].state = .fail(GuidedCreationPlan.failureNote(output: r.combined,
                                                                 exitCode: Int(r.exitCode),
                                                                 preserveRecovery: preserveFailure))
        return nil
    }

    // runSoftStep is runStep for audit-shaped verbs whose non-zero exit means
    // "findings remain", not "the action failed": it marks a warning and the
    // flow continues.
    private func runSoftStep(_ label: String, _ args: [String], warnNote: String) async {
        let idx = progress.count
        progress.append(GuidedStepItem(label: label, state: .running))
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        progress[idx].state = r.ok ? .ok : .warn(warnNote)
    }

    // openMissionControl dismisses this sheet then routes through the window's
    // pendingWindowCommand one-shot (the same indirection Mission Control's
    // own feed buttons use), delayed a beat so the sibling sheet can present.
    private func openMissionControl() {
        guard privateCreation == nil else { return }
        dismiss()
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 350_000_000)
            model.queueWindowCommand("missionControl", because: "guided-project")
        }
    }

    private func openCreatedWorkspace(_ tab: ProjectDetailView.Tab) {
        guard privateCreation == nil else { return }
        // Navigation must not fall back to a similarly named existing project
        // while the asynchronous registry refresh is still pending.
        guard createdProjectVisible else { return }
        ChatRegistry.shared.viewState(for: name).tab = tab
        model.navigate(to: name)
        dismiss()
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

/// The private client keeps production workspace creation, but its capability
/// is confined to one existing, physical parent and the creation-only starters.
/// Invalid parents never fall back to a home directory or normal preference.
struct GuidedPrivateCreationContext {
    let directory: String

    var parentIsValid: Bool {
        guard directory.hasPrefix("/"), directory != "/", !directory.contains("\0"),
              PrivateDemoConfiguration.canonicalPath(directory) == directory else { return false }
        var isDirectory: ObjCBool = false
        return FileManager.default.fileExists(atPath: directory, isDirectory: &isDirectory)
            && isDirectory.boolValue
    }

    func allows(blueprint: String?) -> Bool {
        guard parentIsValid, let blueprint else { return false }
        return GuidedBlueprint.isCreationOnly(blueprint)
    }
}

// GuidedStepItem is one checklist row in the create sequence.
struct GuidedStepItem: Identifiable, Equatable {
    let id = UUID()
    var label: String
    var state: State

    enum State: Equatable {
        case running
        case ok
        case warn(String)
        case fail(String)
    }
}

// GuidedBlueprint is one starter card, decoded from `commandem recipe ls
// --json` ({"recipes":[{name, description, ...}]}). The pretty title / icon /
// template maps are DISPLAY + dispatch conveniences (which existing `commandem
// new` template best hosts each blueprint's recommended stack), not policy --
// the blueprint's own prose governs what actually gets built.
struct GuidedBlueprint: Decodable, Identifiable, Equatable {
    let name: String
    let description: String
    var id: String { name }

    enum Category: String, CaseIterable, Hashable {
        case workspace, site, app
        var title: String {
            switch self {
            case .workspace: return "Documents and simple workspaces"
            case .site: return "Websites"
            case .app: return "Apps and tools"
            }
        }
    }

    var category: Category {
        if Self.isCreationOnly(name) { return .workspace }
        return name.hasPrefix("app-") ? .app : .site
    }

    static let workspaceNames = ["workspace-documents", "workspace-simple", "workspace-blank"]

    static func isCreationOnly(_ name: String) -> Bool { workspaceNames.contains(name) }

    static func offered(from recipes: [GuidedBlueprint],
                        supportedTemplates: Set<String> = []) -> [GuidedBlueprint] {
        let workspaces = workspaceNames.compactMap { name -> GuidedBlueprint? in
            guard supportedTemplates.contains(template(for: name)) else { return nil }
            return recipes.first { $0.name == name }
        }
        return workspaces + recipes.filter { $0.name.hasPrefix("site-") }
            + recipes.filter { $0.name.hasPrefix("app-") }
    }

    static func workspaceTemplates(in output: String, succeeded: Bool) -> Set<String> {
        guard succeeded else { return [] }
        let allowed = Set(workspaceNames.map { template(for: $0) })
        var inBuiltins = false
        var supported: Set<String> = []
        for line in output.split(separator: "\n", omittingEmptySubsequences: false) {
            if line.hasPrefix("Built-in templates") {
                inBuiltins = true
                continue
            }
            guard !line.isEmpty else { continue }
            guard inBuiltins, line.hasPrefix("  ") else {
                inBuiltins = false
                continue
            }
            if let token = line.split(whereSeparator: { $0.isWhitespace }).first,
               allowed.contains(String(token)) {
                supported.insert(String(token))
            }
        }
        return supported
    }

    static func setupSummary(for name: String) -> String {
        switch name {
        case "workspace-documents":
            return "Creates documents, notes, and reference folders with starter guidance, a local Git repository, and Commandem registration. No coding tools or queued build."
        case "workspace-simple":
            return "Creates a small workspace with a README, notes, and workspace guidance, plus a local Git repository and Commandem registration. Add any files you need. No coding tools or queued build."
        case "workspace-blank":
            return "Creates only commandem.toml and local Git metadata (no commits), then registers the empty workspace. No starter content, code, hooks, or queued work."
        default: return ""
        }
    }

    // Descriptions read "Starter: a content-first blog (...)."; drop the
    // shared prefix for the card.
    var displayDescription: String {
        var d = description
        if d.hasPrefix("Starter: ") { d = String(d.dropFirst("Starter: ".count)) }
        return d.isEmpty ? d : d.prefix(1).uppercased() + d.dropFirst()
    }

    static func prettyTitle(for name: String) -> String {
        switch name {
        case "workspace-documents": return "Documents"
        case "workspace-simple": return "Simple workspace"
        case "workspace-blank": return "Blank"
        case "site-blog": return "Blog"
        case "site-dashboard": return "Dashboard"
        case "site-docs": return "Docs site"
        case "site-landing": return "Landing page"
        case "site-portfolio": return "Portfolio"
        case "site-store": return "Online store"
        case "app-api": return "API service"
        case "app-cli": return "CLI tool"
        case "app-macos": return "Mac app"
        case "app-mobile": return "iPhone app"
        case "app-python": return "Python service"
        case "app-rust": return "Rust tool"
        case "app-desktop": return "Desktop app"
        case "app-data": return "Data / ML pipeline"
        default:
            let base = name.dropFirst(name.hasPrefix("site-") ? 5
                                    : name.hasPrefix("app-") ? 4 : 0)
            return base.replacingOccurrences(of: "-", with: " ").capitalized
        }
    }

    static func icon(for name: String) -> String {
        switch name {
        case "workspace-documents": return "doc.text"
        case "workspace-simple": return "folder"
        case "workspace-blank": return "square.dashed"
        case "site-blog": return "text.book.closed"
        case "site-dashboard": return "rectangle.3.group"
        case "site-docs": return "books.vertical"
        case "site-landing": return "megaphone"
        case "site-portfolio": return "person.crop.square"
        case "site-store": return "cart"
        case "app-api": return "server.rack"
        case "app-cli": return "terminal"
        case "app-macos": return "macwindow"
        case "app-mobile": return "iphone"
        case "app-python": return "cube.transparent"
        case "app-rust": return "gearshape.2"
        case "app-desktop": return "desktopcomputer"
        case "app-data": return "chart.xyaxis.line"
        default: return "shippingbox"
        }
    }

    /// Maps a starter blueprint to the scaffold `commandem new` should lay down.
    ///
    /// This used to collapse all eight blueprints onto three crude templates:
    /// the web blueprints became "node" (a bare package.json) or, worse,
    /// "bare" (an empty folder). So picking "Landing page" produced nothing to
    /// build on, which is what made the guided flow feel thin -- the wizard
    /// was ignoring the real starters `commandem new --list` already ships
    /// (astro, astro-blog, astro-portfolio, next, next-blog).
    ///
    /// Pairing is by what each blueprint's quality bar demands, per the
    /// starter-recipe doctrine: the STATIC web types get Astro (static-first,
    /// a11y AA, Lighthouse budgets -- Astro ships zero JS by default), while
    /// dashboard/store are honestly framework apps and get Next. api/cli stay
    /// Go for the stdlib-first performance bar.
    static func template(for name: String) -> String {
        switch name {
        case "workspace-documents": return "documents"
        case "workspace-simple": return "simple"
        case "workspace-blank": return "blank"
        case "site-landing":   return "astro"
        case "site-portfolio": return "astro-portfolio"
        case "site-blog":      return "astro-blog"
        case "site-docs":      return "astro"
        case "site-dashboard": return "next"
        case "site-store":     return "next"
        case "app-api", "app-cli":
            return "go"
        case "app-python", "app-data":
            return "python"
        case "app-rust":
            return "rust"
        case "app-desktop":
            // Web UI in a native shell: the node scaffold is the frontend
            // floor; the blueprint drives the Tauri/Electron choice.
            return "node"
        case "app-macos", "app-mobile":
            // Both are SwiftUI. The macOS starter wraps a SwiftPM binary into
            // a .app; the iOS one generates its project from project.yml --
            // the "swift" scaffold is the shared floor either way.
            return "swift"
        default:
            // Unknown blueprint: prefer a real scaffold over an empty folder.
            return name.hasPrefix("app-") ? "go" : "astro"
        }
    }
}

// Matches `commandem recipe ls --json`.
struct GuidedRecipeEnvelope: Decodable {
    let recipes: [GuidedBlueprint]
}

// The dispatch plan is the tested seam actually consumed by createProject.
// Creating a workspace must never accidentally inherit coding health fixes,
// mandatory briefs, design imports, recipe execution, or queued agent work.
struct GuidedCreationPlan: Equatable {
    enum Action: Equatable {
        case create([String])
        case quality([String])
        case design([String])
        case render([String])
        case enqueue(String)
    }

    let creationOnly: Bool
    let actions: [Action]

    init(blueprint: String, name: String, projectDir: String, brief: String, designRef: String?) {
        creationOnly = GuidedBlueprint.isCreationOnly(blueprint)
        var result: [Action] = [.create(["new", projectDir, "--template",
                                        GuidedBlueprint.template(for: blueprint)])]
        if !creationOnly {
            result.append(.quality(["health", name, "--apply"]))
            let trimmedBrief = brief.trimmingCharacters(in: .whitespacesAndNewlines)
            if let ref = designRef {
                let goal = Self.withRoadmapFirstInstructions(trimmedBrief
                    + "\n\nFollow the \(blueprint) starter blueprint conventions: "
                    + "run `commandem recipe show \(blueprint)` for the full quality bar.")
                result.append(.design(["design", name, ref, "--goal", goal]))
            } else {
                result.append(.render(["recipe", "run", blueprint, name, trimmedBrief]))
                result.append(.enqueue(name))
            }
        }
        actions = result
    }

    /// Delivered task instructions only. Setup still stages plan-only work;
    /// this helper neither edits a roadmap nor grants execution authority.
    static func withRoadmapFirstInstructions(_ task: String) -> String {
        task + "\n\n" + [
            "During planning, propose concrete Missions and tasks with acceptance criteria and a commandem.toml roadmap diff; do not edit project files.",
            "After explicit approval, persist the reviewed roadmap before feature implementation.",
            "Do not automatically start or approve agent work.",
        ].joined(separator: "\n")
    }

    static func isDescriptionReady(blueprint: String?, brief: String) -> Bool {
        guard let blueprint else { return false }
        return GuidedBlueprint.isCreationOnly(blueprint)
            || !brief.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    static func matchesCreatedProject(name: String, directory: String,
                                      expectedName: String, expectedDirectory: String) -> Bool {
        name == expectedName
            && URL(fileURLWithPath: (directory as NSString).expandingTildeInPath).standardizedFileURL.path
                == URL(fileURLWithPath: expectedDirectory).standardizedFileURL.path
    }

    static func failureNote(output: String, exitCode: Int, preserveRecovery: Bool) -> String {
        guard !output.isEmpty else { return "exited \(exitCode)" }
        if preserveRecovery {
            // Backend creation errors can include the exact created path and
            // quoted registration-recovery command on later lines. Keep them
            // together, with a display bound rather than a first-line cut.
            return String(output.prefix(3000)).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return output.split(separator: "\n").first.map(String.init) ?? output
    }
}
