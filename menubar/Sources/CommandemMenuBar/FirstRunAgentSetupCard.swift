import SwiftUI

/// One owner-initiated batch. The CLI supplies install plans and current status.
struct FirstRunAgentSetupCard: View {
    let addProject: () -> Void
    private let previewCLI: CLIInstallState?
    private let preview: Bool
    private let previewWaitingForPath: Bool
    private let onInstalled: (([AgentInstallWire.Row]) -> Void)?
    private let previewRowStates: [RowState]
    @State private var wizard: AgentInstallModel
    private static let defaultSelection = ["claude", "codex", "antigravity"].joined(separator: ",")
    @AppStorage("firstRun.selectedAgents") private var savedSelection = FirstRunAgentSetupCard.defaultSelection
    @AppStorage("firstRun.skippedAgents") private var savedSkips = ""
    @AppStorage("firstRun.agentsStarted") private var started = false
    @AppStorage("firstRun.pendingSignIn") private var pendingSignIn = ""
    @State private var phase: Phase = .fresh
    /// First-run initial focus: the card's primary action, not the pane's
    /// close button (with Full Keyboard Access on, AppKit otherwise picks the
    /// first control in the window). Set once when the card appears.
    @FocusState private var focus: InitialFocus?
    enum InitialFocus: Hashable { case primary, addProject }
    @State private var busy = false

    enum Phase: Equatable {
        case fresh
        case checking
        case git
        case prerequisite(String)
        case installing(String)
        case failed(String, String)
        case vendor(String)
        case connect(String)
        case awaitingSignIn(String)
        case complete
    }

    /// One selected agent's visible state while a batch runs.
    struct RowState: Equatable {
        enum Kind: Equatable { case installed, installing, failed, waiting, skipped }
        let label: String
        let kind: Kind

        var text: String {
            switch kind {
            case .installed: return "Installed"
            case .installing: return "Installing"
            case .failed: return "Needs attention"
            case .waiting: return "Waiting"
            case .skipped: return "Skipped"
            }
        }

        var symbol: String {
            switch kind {
            case .installed: return "checkmark.circle.fill"
            case .installing: return "arrow.down.circle"
            case .failed: return "exclamationmark.triangle.fill"
            case .waiting: return "circle"
            case .skipped: return "minus.circle"
            }
        }
    }

    /// Pure: which state each selected agent shows for the current phase.
    static func rowStates(rows: [AgentInstallWire.Row], selected: Set<String>, skipped: Set<String>,
                          phase: Phase) -> [RowState] {
        rows.filter { selected.contains($0.id) }.map { row in
            if skipped.contains(row.id) { return RowState(label: row.label, kind: .skipped) }
            if row.installed { return RowState(label: row.label, kind: .installed) }
            switch phase {
            case .installing(let id) where id == row.id: return RowState(label: row.label, kind: .installing)
            case .failed(let id, _) where id == row.id: return RowState(label: row.label, kind: .failed)
            case .vendor(let id) where id == row.id: return RowState(label: row.label, kind: .failed)
            default: return RowState(label: row.label, kind: .waiting)
            }
        }
    }

    let commandemPath: String?

    init(commandemPath: String?, previewPhase: Phase? = nil, previewRowStates: [RowState] = [], previewWaitingForPath: Bool = false, previewCLI: CLIInstallState? = nil,
         onInstalled: (([AgentInstallWire.Row]) -> Void)? = nil, addProject: @escaping () -> Void) {
        self.commandemPath = commandemPath
        self.previewRowStates = previewRowStates
        self.addProject = addProject
        self.onInstalled = onInstalled
        preview = previewPhase != nil
        self.previewCLI = previewCLI
        self.previewWaitingForPath = previewWaitingForPath
        _phase = State(initialValue: previewPhase ?? .fresh)
        _wizard = State(initialValue: AgentInstallModel(commandemPath: commandemPath))
    }

    private var selected: Set<String> { Set(savedSelection.split(separator: ",").map(String.init)) }
    private var skipped: Set<String> { Set(savedSkips.split(separator: ",").map(String.init)) }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Set up agents").font(.headline)
            if phase == .fresh {
                Text("Add a project, then connect an agent.")
                    .font(.callout)
                    .foregroundStyle(.secondary)
                ForEach(wizard.rows) { row in
                    FirstRunAgentSelectionRow(
                        label: row.label, installMethod: row.installMethod,
                        installed: row.installed, skipped: skipped.contains(row.id),
                        selected: Binding(
                            get: { selected.contains(row.id) },
                            set: { value in
                                var next = selected
                                if value { next.insert(row.id) } else { next.remove(row.id) }
                                savedSelection = next.sorted().joined(separator: ",")
                            }
                        )
                    )
                    .disabled(busy)
                }
                if preview {
                    FirstRunAgentSelectionRow(label: ChatAgentPrefs.label("claude"), installMethod: "npm",
                                              installed: true, skipped: false, selected: .constant(true))
                    FirstRunAgentSelectionRow(label: ChatAgentPrefs.label("codex"), installMethod: "npm",
                                              installed: false, skipped: false, selected: .constant(true))
                    FirstRunAgentSelectionRow(label: ChatAgentPrefs.label("antigravity"), installMethod: "manual",
                                              installed: false, skipped: false, selected: .constant(true))
                    FirstRunAgentSelectionRow(label: ChatAgentPrefs.label("gemini"), installMethod: "npm",
                                              installed: false, skipped: false, selected: .constant(false))
                }
                FirstRunCLIInstallRow(fixture: previewCLI)
                if let need = missingPrerequisite {
                    Text(FirstRunPrerequisites.message(for: need)).font(.caption).foregroundStyle(.secondary)
                }
                if let error = wizard.lastError {
                    Text(error).foregroundStyle(StatusPalette.bad)
                }
            }
            if phase != .fresh {
                ForEach(Array(visibleRowStates.enumerated()), id: \.offset) { _, state in
                    Label("\(state.label): \(state.text)", systemImage: state.symbol)
                        .font(.callout).foregroundStyle(Self.color(state.kind))
                }
            }
            status
            HStack(spacing: Space.sm) {
                if phase == .fresh {
                    Button(started ? "Resume setup" : "Continue") {
                        started = true
                        perform { await advance(offerGitInstall: true, awaiting: pendingSignIn) }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(busy || wizard.rows.isEmpty || selected.isEmpty)
                    .focused($focus, equals: .primary)
                }
                Button("Add a project", action: addProject)
                    .buttonStyle(.bordered)
                    .focused($focus, equals: .addProject)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .onAppear {
            guard Self.takesInitialFocus(phase: phase, preview: preview) else { return }
            let primaryEnabled = !(busy || wizard.rows.isEmpty || selected.isEmpty)
            DispatchQueue.main.async { focus = Self.initialFocus(primaryEnabled: primaryEnabled) }
        }
        .task(id: commandemPath) {
            guard !preview else { return }
            wizard.setPath(commandemPath)
            await wizard.refresh()
        }
    }

    /// Continue when it can act, otherwise Add a project (a disabled button
    /// cannot hold focus).
    static func initialFocus(primaryEnabled: Bool) -> InitialFocus {
        primaryEnabled ? .primary : .addProject
    }

    /// Only a live card in its first step takes the initial focus.
    static func takesInitialFocus(phase: Phase, preview: Bool) -> Bool {
        !preview && phase == .fresh
    }

    private var missingPrerequisite: String? {
        FirstRunPrerequisites.firstMissing(
            selected: selected, skipped: skipped,
            rows: wizard.rows.map { .init(id: $0.id, installed: $0.installed, prerequisite: $0.prerequisite) })
    }

    private var visibleRowStates: [RowState] {
        preview ? previewRowStates
            : Self.rowStates(rows: wizard.rows, selected: selected, skipped: skipped, phase: phase)
    }

    private static func color(_ kind: RowState.Kind) -> Color {
        switch kind {
        case .installed: return StatusPalette.good
        case .failed: return StatusPalette.bad
        default: return .secondary
        }
    }

    @ViewBuilder private var status: some View {
        switch phase {
        case .fresh:
            if wizard.loading || wizard.waitingForPath || previewWaitingForPath {
                ProgressView("Checking agents…").controlSize(.small)
            }
        case .checking:
            ProgressView("Checking setup…").controlSize(.small)
        case .git:
            Text("Finish installing Apple’s Command Line Tools, then recheck Git.")
            Button("Recheck Git") { perform { await advance() } }.disabled(busy)
        case .prerequisite(let need):
            Text(FirstRunPrerequisites.message(for: need))
            if need == "npm", let url = FirstRunDependency.nodeInstaller("commandem: npm not found on PATH.") {
                LinkOpenWebLink(url: url) { Text("Download Node.js") }
            }
            HStack {
                Button("Recheck") { perform { await advance() } }.disabled(busy)
                Button("Add a project", action: addProject)
            }
        case .installing(let id):
            ProgressView("Installing \(label(id))…").controlSize(.small)
        case .failed(let id, let diagnostic):
            Text(diagnostic).foregroundStyle(StatusPalette.bad)
            if diagnostic.contains("npm not found on PATH") || diagnostic.contains("Install Node.js"),
               let url = URL(string: "https://nodejs.org/en/download/") {
                LinkOpenWebLink(url: url) { Text("Download Node.js") }
            }
            HStack {
                Button("Retry") { perform { await advance() } }.disabled(busy)
                if !id.isEmpty {
                    Button("Skip") { skip(id) }.disabled(busy)
                }
            }
        case .vendor(let id):
            Text("Install \(label(id)) using its vendor guide, then recheck.")
            if let link = agent(id)?.docsURL, let url = URL(string: link) {
                LinkOpenWebLink(url: url) { Text("Open install guide") }
            }
            HStack {
                Button("Recheck installation") { perform { await advance() } }.disabled(busy)
                Button("Skip") { skip(id) }.disabled(busy)
            }
        case .connect(let id):
            Text("Connect \(label(id)) to start using it in Commandem.")
            Button("Connect \(label(id))") {
                perform {
                    await wizard.signIn(id)
                    if let notice = wizard.notices[id], notice.hasPrefix("Sign-in did not start:") {
                        phase = .failed(id, notice)
                    } else if agent(id).map(verified) == true {
                        await advance()
                    } else {
                        pendingSignIn = id
                        phase = .awaitingSignIn(id)
                    }
                }
            }.disabled(busy)
        case .awaitingSignIn(let id):
            Text("Finish signing in to \(label(id)) with the provider.")
            Button("Recheck sign-in") { perform { await advance(awaiting: id) } }.disabled(busy)
        case .complete:
            if preview {
                Label(ChatAgentPrefs.label("claude"), systemImage: "checkmark.circle.fill").foregroundStyle(StatusPalette.good)
                Label(ChatAgentPrefs.label("codex"), systemImage: "checkmark.circle.fill").foregroundStyle(StatusPalette.good)
            }
            Text("Agent setup complete. Add a project to start a chat.")
        }
    }

    private func agent(_ id: String) -> AgentInstallWire.Row? { wizard.rows.first { $0.id == id } }
    private func label(_ id: String) -> String { agent(id)?.label ?? id }

    private func verified(_ row: AgentInstallWire.Row) -> Bool {
        ["ok", "signed_in"].contains(row.accountState)
    }

    private func perform(_ action: @escaping @MainActor () async -> Void) {
        guard !busy else { return }
        busy = true
        Task {
            defer { busy = false }
            await action()
        }
    }

    private func skip(_ id: String) {
        guard !busy else { return }
        savedSkips = skipped.union([id]).sorted().joined(separator: ",")
        perform { await advance() }
    }

    private func advance(offerGitInstall: Bool = false, awaiting: String? = nil) async {
        phase = .checking
        guard await gitAvailable() else {
            if offerGitInstall {
                let install = await CommandemExec.captureRaw(
                    binary: "/usr/bin/xcode-select", args: ["--install"], cwd: nil, timeout: 10)
                if !install.ok {
                    phase = .failed("", "Could not open the Command Line Tools installer. Try again after installing Git.")
                    return
                }
            }
            phase = .git
            return
        }
        await wizard.refresh()
        guard wizard.lastError == nil else {
            phase = .failed("", wizard.lastError ?? "Could not check agent setup.")
            return
        }
        if let need = missingPrerequisite {
            phase = .prerequisite(need)
            return
        }
        let ids = wizard.rows.map(\.id).filter { selected.contains($0) && !skipped.contains($0) }
        for id in ids {
            guard let row = agent(id), !row.installed else { continue }
            // npm, or a script installer whose hash the catalog has reviewed;
            // anything else is the official link handoff, then recheck.
            guard row.installMethod == "npm" || (row.installMethod == "script" && row.scriptReviewed == true) else {
                phase = .vendor(id)
                return
            }
            phase = .installing(id)
            await wizard.requestInstall(id)
            if wizard.plan?.agentID == id { await wizard.confirmInstall() }
            guard agent(id)?.installed == true else {
                phase = .failed(id, wizard.notices[id] ?? "Could not install \(row.label).")
                return
            }
        }
        if let onInstalled {
            pendingSignIn = ""
            phase = .complete
            onInstalled(ids.compactMap(agent))
            return
        }
        for id in ids {
            guard let row = agent(id), !verified(row), row.accountState != "not_applicable" else { continue }
            guard row.signInCommand != nil else {
                phase = .failed(id, "Commandem could not verify the account for \(row.label).")
                return
            }
            phase = awaiting == id ? .awaitingSignIn(id) : .connect(id)
            return
        }
        pendingSignIn = ""
        phase = .complete
    }

    private func gitAvailable() async -> Bool {
        let gitPaths = ["/opt/homebrew/bin/git", "/usr/local/bin/git"]
        if gitPaths.contains(where: FileManager.default.isExecutableFile(atPath:)) { return true }
        let selectedTools = await CommandemExec.captureRaw(
            binary: "/usr/bin/xcode-select", args: ["-p"], cwd: nil, timeout: 10)
        return selectedTools.ok && selectedTools.output.hasPrefix("/") &&
            FileManager.default.isExecutableFile(atPath: selectedTools.output + "/usr/bin/git")
    }
}

/// The blank primary pane when no project is open. A registry with no
/// projects and no read error names the next step instead of sending the owner
/// to an empty Bridge. A struct (not an inline property) so the window body
/// does not grow and the case can be snapshotted.
struct NoProjectPlaceholder: View {
    let firstRun: Bool
    let addProject: () -> Void
    let openBridge: () -> Void

    /// A failed registry read is not a first run.
    static func isFirstRun(projectCount: Int, feedIssue: Bool) -> Bool {
        projectCount == 0 && !feedIssue
    }

    var body: some View {
        VStack(spacing: Space.md) {
            Image(systemName: "square.on.square.dashed")
                .font(.system(size: 42, weight: .light))
                .foregroundStyle(.tertiary)
            if firstRun {
                Text("Add a project, then connect an agent.")
                    .font(.title3.weight(.semibold))
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 340)
                Button(action: addProject) { Label("Add a project", systemImage: "plus") }
                    .buttonStyle(.borderedProminent)
            } else {
                Text("No project open").font(.title3.weight(.semibold))
                Text("Choose a project from the sidebar, or open Bridge to browse all of them.")
                    .font(.callout).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 340)
                Button(action: openBridge) {
                    Label("Open " + ProductWorkspace.bridge.title,
                          systemImage: ProductWorkspace.bridge.systemImage)
                }
                .buttonStyle(.borderedProminent)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
    }
}
