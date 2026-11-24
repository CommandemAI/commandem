import SwiftUI

// The main-window activity destinations. Kept outside CommandemWindow so the
// click contract is pure/testable: selecting a different icon opens its panel;
// selecting the active icon toggles the panel, matching VS Code.
enum SidebarActivityDestination: String, CaseIterable, Identifiable {
    case projects, files, search, changes, agents

    var id: String { rawValue }

    var title: String {
        switch self {
        case .projects: return "Projects"
        case .files: return "Files"
        case .search: return "Search"
        case .changes: return "Changes"
        case .agents: return ProductWorkspace.bridge.title
        }
    }

    var systemImage: String {
        switch self {
        case .projects: return "square.grid.2x2"
        case .files: return "doc.on.doc"
        case .search: return "magnifyingglass"
        case .changes: return "arrow.triangle.branch"
        case .agents: return "brain"
        }
    }

    var requiresProject: Bool {
        switch self {
        case .files, .search, .changes: return true
        case .projects, .agents: return false
        }
    }
}

struct SidebarActivityDecision: Equatable {
    let destination: SidebarActivityDestination
    let collapsed: Bool

    static func select(current: SidebarActivityDestination, collapsed: Bool,
                       tapped: SidebarActivityDestination) -> Self {
        if tapped == current {
            return Self(destination: current, collapsed: !collapsed)
        }
        return Self(destination: tapped, collapsed: false)
    }
}

enum SidebarActivityPrefs {
    static let key = "commandem.sidebarActivity"
    static var current: SidebarActivityDestination {
        UserDefaults.standard.string(forKey: key)
            .flatMap(SidebarActivityDestination.init(rawValue:)) ?? .projects
    }
    static func set(_ destination: SidebarActivityDestination) {
        UserDefaults.standard.set(destination.rawValue, forKey: key)
    }
}

// The persistent 58-point activity rail shared by the assembled window and
// the off-screen visual harness. Keeping the real component reusable gives the
// five destination icons screenshot coverage even though AppKit's
// cacheDisplay omits NavigationSplitView sidebars.
struct SidebarActivityRail<ProjectRail: View>: View {
    let selected: SidebarActivityDestination
    let collapsed: Bool
    let projectSelected: Bool
    let onSelect: (SidebarActivityDestination) -> Void
    @ViewBuilder let projectRail: () -> ProjectRail

    var body: some View {
        VStack(spacing: 0) {
            VStack(spacing: 2) {
                ForEach(SidebarActivityDestination.allCases) { destination in
                    Button { onSelect(destination) } label: {
                        Image(systemName: destination.systemImage)
                            .font(.system(size: 16, weight: .medium))
                            .frame(width: 40, height: 32)
                            .contentShape(Rectangle())
                            .overlay(alignment: .leading) {
                                if selected == destination && !collapsed {
                                    Capsule().fill(Color.accentColor)
                                        .frame(width: 3, height: 22).offset(x: -5)
                                }
                            }
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(selected == destination ? Color.accentColor : Color.secondary)
                    .disabled(destination.requiresProject && !projectSelected)
                    .help(destination.title + (selected == destination && !collapsed
                                                ? " · Hide panel" : " · Show panel"))
                    .accessibilityLabel(destination.title)
                }
            }
            .padding(.top, 5).padding(.bottom, 4)
            Divider()
            projectRail()
        }
        .frame(width: 58)
    }
}

#if DEBUG
/// Passive fixture receipt. Nil in ordinary DEBUG app runs; no model is replaced.
@MainActor
enum SidebarChangesReadDiagnostics {
    struct Observation {
        let phase: String
        let controller: ObjectIdentifier
        let cancelled: Bool
        let loading: Bool
        let errorPresent: Bool
        let rows: Int
    }
    static var sink: ((String, Observation) -> Void)?
}
#endif

// A narrow changes navigator for the activity panel. The full Diff tab remains
// the review surface; this panel answers which files changed and opens it.
struct SidebarChangesPanel: View {
    let project: String
    let workingDir: String
    let onOpenDiff: () -> Void

    @StateObject private var diff = CommandemDiff()

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "arrow.triangle.branch")
                    .foregroundStyle(Color.accentColor)
                Text("Changes").font(.headline)
                Spacer()
                if diff.fileListLoading { ProgressView().controlSize(.small) }
                Button {
                    Task { await reload() }
                } label: { Image(systemName: "arrow.clockwise") }
                    .buttonStyle(.borderless)
                    .help("Refresh changes")
                    .accessibilityLabel("Refresh changes")
            }
            .padding(.horizontal, 10).padding(.vertical, 8)
            .themedSurface(.surface, fallback: .bar)

            Divider()

            if let error = diff.fileListError {
                Text((diff.changedFiles.isEmpty ? "" : "Showing last successful changes. ") + error)
                    .font(.caption).foregroundStyle(StatusPalette.bad).padding(8)
            }
            if diff.changedFiles.isEmpty && !diff.fileListLoading {
                ContentUnavailableCompat(
                    title: diff.fileListError == nil ? "No changes" : "Changes unavailable",
                    systemImage: diff.fileListError == nil ? "checkmark.circle" : "exclamationmark.triangle",
                    description: diff.fileListError == nil ? "The working tree is clean." : "Refresh after resolving the Git status error.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(diff.changedFiles) { file in
                    Button(action: onOpenDiff) {
                        HStack(spacing: 6) {
                            Text(file.status)
                                .font(.system(.caption2, design: .monospaced).bold())
                                .foregroundStyle(file.staged ? StatusPalette.good : StatusPalette.warn)
                                .frame(width: 18)
                            Text(file.path).font(.callout)
                                .lineLimit(1).truncationMode(.middle)
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help("Open \(file.path) in the Diff tab")
                }
                .listStyle(.sidebar)
            }

            Divider()
            Button(action: onOpenDiff) {
                Label("Open full Diff", systemImage: "rectangle.inset.filled.and.person.filled")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderless)
            .padding(8)
        }
        .task(id: project) { await initialReload() }
    }

    @MainActor
    private func initialReload() async {
        #if DEBUG
        // Capture the receiving observer once. A late completion after unmount still names its
        // original task/controller; restoring the global sink cannot relabel it as a later fixture.
        let observer = SidebarChangesReadDiagnostics.sink
        observer?(workingDir, .init(phase: "task-enter", controller: ObjectIdentifier(diff),
            cancelled: Task.isCancelled, loading: diff.fileListLoading,
            errorPresent: diff.fileListError != nil, rows: diff.changedFiles.count))
        defer {
            observer?(workingDir, .init(phase: "task-exit", controller: ObjectIdentifier(diff),
                cancelled: Task.isCancelled, loading: diff.fileListLoading,
                errorPresent: diff.fileListError != nil, rows: diff.changedFiles.count))
        }
        #endif
        await reload()
    }

    private func reload() async {
        await diff.loadFileList(workingDir: workingDir)
    }
}

// Compact cross-project agent queue for the activity panel. It keeps the
// common approve/kill decisions inline and links to the full run workspace.
struct SidebarAgentRunsPanel: View {
    let model: CommandemModel
    let onOpenFull: () -> Void

    @State private var queue = CommandemAgentRuns.ListState()
    private var runs: [CommandemAgentRuns.Run] { queue.runs }
    @State private var loading = true
    @State private var working = false
    @State private var lastError: String?

    private var ordered: [CommandemAgentRuns.Run] {
        runs.sorted { a, b in
            let ar = a.isAwaitingApproval ? 0 : (a.isInFlight ? 1 : (a.isTerminal ? 3 : 2))
            let br = b.isAwaitingApproval ? 0 : (b.isInFlight ? 1 : (b.isTerminal ? 3 : 2))
            return ar == br ? a.project.localizedCaseInsensitiveCompare(b.project) == .orderedAscending
                : ar < br
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "brain").foregroundStyle(Color.accentColor)
                Text(ProductWorkspace.bridge.title).font(.headline)
                Spacer()
                if loading || working { ProgressView().controlSize(.small) }
                Button { Task { await refresh() } } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.borderless).help("Refresh agent runs")
                .accessibilityLabel("Refresh agent runs")
            }
            .padding(.horizontal, 10).padding(.vertical, 8)
            .themedSurface(.surface, fallback: .bar)

            Divider()
            if let lastError {
                Text(lastError).font(.caption).foregroundStyle(StatusPalette.bad)
                    .padding(8)
            }

            if let error = queue.error {
                Text(error).font(.caption).foregroundStyle(StatusPalette.bad).padding(8)
            }
            if ordered.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: queue.error == nil ? "No agent runs" : "Agent runs unavailable", systemImage: "tray",
                    description: queue.error ?? "Queued and active work will appear here.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(ordered.prefix(30)) { run in
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(spacing: 5) {
                            Circle().fill(agentPhaseColor(run.phase)).frame(width: 6, height: 6)
                            Text(run.project).font(.callout).bold().lineLimit(1)
                            Spacer(minLength: 0)
                            Text(run.phase).font(.caption2.monospaced())
                                .foregroundStyle(agentPhaseColor(run.phase))
                        }
                        Text(run.task).font(.caption).foregroundStyle(.secondary)
                            .lineLimit(2)
                        if run.isAwaitingApproval || run.isInFlight {
                            HStack {
                                Spacer()
                                if run.isAwaitingApproval {
                                    Button("Approve") {
                                        Task { await approve(run) }
                                    }
                                    .buttonStyle(.borderedProminent).controlSize(.small)
                                    .disabled(model.isApprovingAgentRun(
                                        runID: run.runID, project: run.project))
                                }
                                if run.isInFlight {
                                    Button("Kill") {
                                        Task { await runVerb(["kill", "--run", run.runID]) }
                                    }
                                    .buttonStyle(.bordered).controlSize(.small)
                                }
                            }
                            .disabled(working)
                        }
                    }
                    .padding(.vertical, 3)
                }
                .listStyle(.sidebar)
            }

            Divider()
            Button(action: onOpenFull) {
                Label("Open agent workspace", systemImage: "arrow.up.right.square")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderless)
            .padding(8)
        }
        .task {
            await refresh()
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                if Task.isCancelled { break }
                await refresh()
            }
        }
    }

    private func refresh() async {
        if runs.isEmpty { loading = true }
        let fetched = await CommandemAgentRuns.list(commandemPath: model.commandemPath)
        queue.apply(fetched)
        loading = false
    }

    private func runVerb(_ args: [String]) async {
        working = true
        lastError = nil
        defer { working = false }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        if result.ok {
            await refresh()
        } else {
            lastError = args.first == "approve"
                ? CommandemModel.approveFailureReason(result.combined)
                : (result.combined.split(separator: "\n").first.map(String.init)
                    ?? "commandem \(args.first ?? "action") failed")
        }
    }

    private func approve(_ run: CommandemAgentRuns.Run) async {
        working = true
        lastError = nil
        defer { working = false }
        let result = await model.approveAgentRun(runID: run.runID, project: run.project)
        if result.accepted {
            await refresh()
        } else {
            lastError = result.output.split(separator: "\n").first.map(String.init)
                ?? "Approve failed"
        }
    }
}
