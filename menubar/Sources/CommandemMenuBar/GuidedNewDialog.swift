import AppKit
import SwiftUI
import UniformTypeIdentifiers

// GuidedNewView is the guided "New project" wizard (roadmap #26): a
// three-step flow for non-power users -- pick a starter blueprint, describe
// the project (optionally attach a design), and commandem scaffolds the repo +
// stages the build task. PURE SHELL over existing CLI verbs: `recipe ls`
// (the gallery), `new` (scaffold + register), `health --apply` (quality
// tooling), `recipe run` (render the blueprint prompt), and `design` /
// `enqueue` (stage ONE task). The Go core owns scaffolding, registration,
// health fixes, template rendering, and the staging doctrine; nothing
// executes until the user approves the staged run (`commandem runner` / the
// app's approve surfaces).
//
// Storm-safety (the RenderWatch lesson): no shared hover state, no
// cross-row .animation; step transitions are plain state swaps.
struct GuidedNewView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    enum Step: Int { case type = 1, describe = 2, review = 3 }
    @State private var step: Step = .type

    // Step 1: blueprint gallery (loaded from `commandem recipe ls --json`).
    @State private var blueprints: [GuidedBlueprint] = []
    @State private var blueprintsError = ""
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
    @AppStorage("commandem.newProjectParentDir")
    private var parentDir: String = NSHomeDirectory() + "/Code"

    // Step 3: sequential creation checklist.
    @State private var creating = false
    @State private var finished = false
    @State private var progress: [GuidedStepItem] = []

    // Fixture mode (the snapshot harness): pre-seeded gallery, no polling,
    // no subprocess -- the same pattern as MissionControlFixture.
    private let isFixture: Bool

    init(model: CommandemModel, fixtureBlueprints: [GuidedBlueprint]? = nil) {
        self.model = model
        isFixture = fixtureBlueprints != nil
        if let f = fixtureBlueprints {
            _blueprints = State(initialValue: f)
            // Pre-select the first card so the snapshot shows the accent state.
            _selected = State(initialValue: f.first?.name)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("GuidedNewView")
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

    // MARK: step 1 -- what are you building?

    private var typeStep: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("What are you building?").font(.headline)
            Text("Pick a starter. Each one carries opinionated conventions and a quality bar the build will follow.")
                .font(.caption).foregroundStyle(.secondary)
            if loadingBlueprints {
                HStack(spacing: Space.sm) {
                    ProgressView().controlSize(.small)
                    Text("Loading starters…").font(.caption).foregroundStyle(.secondary)
                }
            } else if !blueprintsError.isEmpty {
                Text(blueprintsError).font(.caption).foregroundStyle(StatusPalette.bad)
            }
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 250), spacing: Space.sm)],
                      spacing: Space.sm) {
                ForEach(blueprints) { b in blueprintCard(b) }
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
                        Text(b.name.hasPrefix("app-") ? "app" : "site")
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
                    Text("Lowercase letters, digits, and dashes (e.g. my-site). Becomes the folder name under \(displayParentDir).")
                        .font(.caption).foregroundStyle(.secondary)
                } else if !nameValid {
                    Text("Use lowercase letters, digits, and dashes only (e.g. my-site).")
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
                    Button("Change…") { chooseParentDir() }
                        .controlSize(.small)
                        .help("Pick the folder new projects are created in (persisted)")
                }
                .padding(.top, 2)
            }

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

    // MARK: step 3 -- review & create

    private var reviewStep: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Review & create").font(.headline)

            VStack(alignment: .leading, spacing: Space.sm) {
                summaryRow("square.grid.2x2", "Starter",
                           selected.map { GuidedBlueprint.prettyTitle(for: $0) } ?? "")
                summaryRow("folder", "Location", displayProjectDir)
                summaryRow("text.alignleft", "Brief", brief)
                if let ref = designRef {
                    summaryRow("paintbrush", "Design",
                               designFile != nil ? (ref as NSString).lastPathComponent : ref)
                }
            }
            .padding(Space.md)
            .frame(maxWidth: .infinity, alignment: .leading)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                           in: RoundedRectangle(cornerRadius: Radius.md))

            if progress.isEmpty {
                Text("This creates the project folder, sets up quality tooling (git, commit hooks, a starter roadmap), and stages the build task -- nothing runs until you approve it.")
                    .font(.callout).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            } else {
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
                        Text("Staged. Nothing runs until you approve.")
                            .font(.callout.weight(.semibold))
                    }
                    Text("Review and approve the build task from Command Center (or `commandem queue`).")
                        .font(.caption).foregroundStyle(.secondary)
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
                Spacer()
                Button("Open \(ProductWorkspace.commandCenter.title)") { openMissionControl() }
                    .buttonStyle(.borderedProminent)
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
        var p = parentDir.trimmingCharacters(in: .whitespaces)
        while p.count > 1 && p.hasSuffix("/") { p = String(p.dropLast()) }
        return p.isEmpty ? NSHomeDirectory() + "/Code" : p
    }
    private var projectDir: String { effectiveParentDir + "/" + name }
    // ~-abbreviated forms for display.
    private var displayParentDir: String {
        (effectiveParentDir as NSString).abbreviatingWithTildeInPath
    }
    private var displayProjectDir: String {
        (projectDir as NSString).abbreviatingWithTildeInPath
    }

    // chooseParentDir runs the directory picker and persists the choice
    // (AppStorage), so the wizard remembers it across runs.
    private func chooseParentDir() {
        chooseDirectory(message: "New projects will be created inside this folder.") { path in
            parentDir = path
        }
    }
    private var dirExists: Bool {
        nameValid && FileManager.default.fileExists(atPath: projectDir)
    }
    private var describeReady: Bool {
        nameValid && !dirExists
            && !brief.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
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
        guard let d = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(GuidedRecipeEnvelope.self, from: d) else {
            blueprintsError = r.combined.isEmpty ? "recipe ls exited \(r.exitCode)"
                                                 : firstLine(r.combined)
            return
        }
        // The 8 starter blueprints; sites first (the likelier guided pick).
        let all = env.recipes.filter {
            $0.name.hasPrefix("site-") || $0.name.hasPrefix("app-")
        }
        blueprints = all.filter { $0.name.hasPrefix("site-") }
                   + all.filter { $0.name.hasPrefix("app-") }
        if blueprints.isEmpty {
            blueprintsError = "no starter blueprints found (update commandem?)"
        }
    }

    // MARK: create (the sequential shell steps)

    private func createProject() async {
        creating = true
        progress = []
        defer { creating = false }
        guard let type = selected else { return }
        let trimmedBrief = brief.trimmingCharacters(in: .whitespacesAndNewlines)

        // 1. Scaffold + register. `commandem new` git-inits, writes polaris.toml/
        //    CLAUDE.md/.gitignore/pre-commit for the template, AND registers the
        //    project in the central registry (the same path as `commandem add`),
        //    so no separate add step is needed.
        guard await runStep("Create the project folder (\(displayProjectDir))",
                            ["new", projectDir, "--template",
                             GuidedBlueprint.template(for: type)]) != nil else { return }

        // 2. Quality tooling. `health --apply` exits non-zero when unfixable
        //    checks remain (the audit contract) -- normal for a brand-new
        //    project (no tests yet), and the staged build task's quality bar
        //    finishes the job. So this step warns instead of aborting.
        await runSoftStep("Set up quality tooling (hooks, roadmap, gitignore)",
                          ["health", name, "--apply"],
                          warnNote: "Some checks are still open -- the build task's quality bar covers them.")

        // 3+4. Stage exactly ONE build task.
        if let ref = designRef {
            // Design attached: `commandem design` materializes the design context
            // (Figma MCP / artifact download / mockup copy) and stages the
            // implement-this-design run; the blueprint rides along in --goal.
            let goal = trimmedBrief
                + "\n\nFollow the \(type) starter blueprint conventions: "
                + "run `commandem recipe show \(type)` for the full quality bar."
            guard await runStep("Attach the design and stage the build task",
                                ["design", name, ref, "--goal", goal]) != nil else { return }
        } else {
            // No design: render the blueprint prompt with the brief, then
            // stage it as a plan-only queued run.
            guard let task = await runStep(
                "Write the build plan from the \(GuidedBlueprint.prettyTitle(for: type)) starter",
                ["recipe", "run", type, name, trimmedBrief]) else { return }
            guard await runStep("Stage the build task (nothing runs yet)",
                                ["enqueue", name, task]) != nil else { return }
        }

        finished = true
        model.flash("Staged the \(name) build. Approve it from Command Center.")
    }

    // runStep shells one commandem verb, tracking it as a checklist row.
    // Returns the captured output on success, nil on failure (caller stops).
    private func runStep(_ label: String, _ args: [String]) async -> String? {
        let idx = progress.count
        progress.append(GuidedStepItem(label: label, state: .running))
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        if r.ok {
            progress[idx].state = .ok
            return r.output
        }
        progress[idx].state = .fail(r.combined.isEmpty ? "exited \(r.exitCode)"
                                                       : firstLine(r.combined))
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
        dismiss()
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 350_000_000)
            model.pendingWindowCommand = "missionControl"
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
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

    // Descriptions read "Starter: a content-first blog (...)."; drop the
    // shared prefix for the card.
    var displayDescription: String {
        var d = description
        if d.hasPrefix("Starter: ") { d = String(d.dropFirst("Starter: ".count)) }
        return d.isEmpty ? d : d.prefix(1).uppercased() + d.dropFirst()
    }

    static func prettyTitle(for name: String) -> String {
        switch name {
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

    // Which `commandem new` template best hosts the blueprint's recommended
    // stack: node for the npm-ecosystem starters (Astro / Starlight /
    // Next.js / SSG+Stripe), bare for the static-first plain-HTML ones
    // (landing, portfolio -- the blueprint tells the agent to stay
    // frameworkless), go for the backend/CLI starters.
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
