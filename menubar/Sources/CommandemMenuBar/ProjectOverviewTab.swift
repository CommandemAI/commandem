// The live per-project Overview tab: cards, vitals and charts over the existing
// dashboard controller. It replaces the NSTextView document region.
import AppKit
import SwiftUI

/// What the tab loads besides the dashboard snapshot the controller already
/// owns. Each source is measured or `.unavailable(reason)`, never defaulted.
struct OverviewExtras: Equatable {
    var receipts: OverviewSource<[OverviewReceipt]> = .unavailable("Loading")
    var commitDates: OverviewSource<[Date]> = .unavailable("Loading")
    var tokens: OverviewSource<OverviewTokens> = .unavailable("Loading")
    var checks: OverviewSource<[OverviewCheck]> = .unavailable("Loading")
}

/// Reads the supplementary sources. Every call runs off the main thread
/// (`CommandemExec.captureRaw` hops to a global queue; decoding is in a detached
/// task), so nothing here can stall the window.
enum OverviewExtrasLoader {
    private struct ReceiptFile: Decodable { let receipts: [OverviewReceipt] }

    static func loadReceipts(commandemPath: String?, project: String) async -> OverviewSource<[OverviewReceipt]> {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["queue", "--receipts", "--json", "--period", "30d"], timeout: 30)
        guard r.ok else { return .unavailable("run receipts could not be read") }
        let text = r.output
        return await Task.detached(priority: .utility) { () -> OverviewSource<[OverviewReceipt]> in
            guard let data = text.data(using: .utf8),
                  let f = try? JSONDecoder().decode(ReceiptFile.self, from: data)
            else { return .unavailable("run receipts could not be decoded") }
            return .ok(f.receipts.filter { $0.project == project })
        }.value
    }

    /// The cached all-agents read (`--cache-only` opens no transcript), so the page
    /// never waits on the cold parse; files not cached yet show as pending.
    static func loadTokens(commandemPath: String?, project: String) async -> OverviewSource<OverviewTokens> {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["tokens", project, "--period", "30d", "--all-agents", "--cache-only", "--json"], timeout: 30)
        guard r.ok else { return .unavailable("The token report could not be read") }
        let text = r.output
        return await Task.detached(priority: .utility) {
            OverviewTokensParse.parse(Data(text.utf8))
        }.value
    }

    static func loadCommits(workingDir: String?) async -> OverviewSource<[Date]> {
        guard let workingDir, !workingDir.isEmpty else { return .unavailable("no working directory registered") }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["log", "--since=31.days", "--format=%cI"], cwd: workingDir, stdin: nil, timeout: 20)
        guard r.ok else { return .unavailable("git history could not be read") }
        return .ok(r.output.split(separator: "\n").compactMap { OverviewDates.parse(String($0)) })
    }
}

@MainActor
struct ProjectOverviewTab: View {
    let project: String
    @ObservedObject var controller: ProjectDashboardLoading.Controller
    let model: CommandemModel
    let findPaneKey: String?
    /// Mission counts from the Roadmap view's own load (no second roadmap read).
    let missionCounts: OverviewSource<OverviewMissionCounts>
    let newsUnread: Int?
    let open: (OverviewDestination) -> Void

    @State private var extras = OverviewExtras()
    @State private var built: ProjectOverviewModel?
    @State private var width: CGFloat = 0
    @State private var query = ""
    @State private var refreshNonce = 0
    @FocusState private var findFocused: Bool

    /// What restarts the extra reads. Mission counts and the unread count change
    /// as the Roadmap view loads; those only rebuild the page, they must not
    /// cancel and restart the receipts, git and token reads.
    private struct LoadKey: Equatable {
        let project: String
        let publications: Int
        let refresh: Int
    }
    private var loadKey: LoadKey {
        LoadKey(project: project, publications: controller.counts.valuePublications, refresh: refreshNonce)
    }

    private var admitted: Bool {
        guard controller.isVisible, let c = controller.context else { return false }
        return c.project.utf8.elementsEqual(project.utf8)
    }
    private var displayed: ProjectDashboardSnapshot? {
        guard admitted, let v = controller.value, v.project.name.utf8.elementsEqual(project.utf8) else { return nil }
        return v
    }

    var body: some View {
        let _ = RenderWatch.tick("ProjectOverviewTab")
        VStack(spacing: 0) {
            toolbar
            Divider()
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("project.dashboard.region")
        .task(id: loadKey) { await reload() }
        .onChange(of: missionCounts) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: newsUnread) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: controller.context) { _, _ in query = ""; built = nil }
        .onReceive(NotificationCenter.default.publisher(for: .commandemRoadmapFind)) { note in
            guard let key = findPaneKey, let target = note.userInfo?["pane"] as? String,
                  key.utf8.elementsEqual(target.utf8) else { return }
            findFocused = true
        }
    }

    // MARK: header

    private var toolbar: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(HomeType.secondaryColor)
            TextField("Find in Overview", text: $query)
                .textFieldStyle(.plain).focused($findFocused)
                .accessibilityIdentifier("project.dashboard.find")
                .disabled(built == nil)
            if !query.isEmpty {
                Button { query = "" } label: { Image(systemName: "xmark.circle.fill") }
                    .buttonStyle(.plain).foregroundStyle(HomeType.secondaryColor)
                    .accessibilityLabel("Clear find")
            }
            Spacer(minLength: Space.sm)
            if controller.phase == .loading && built != nil {
                ProgressView().controlSize(.small)
            }
            Button { if admitted { refreshNonce += 1; controller.refresh() } } label: {
                Label("Refresh", systemImage: "arrow.clockwise")
            }
            .disabled(!admitted || controller.phase == .waitingCleanup)
            .accessibilityIdentifier("project.dashboard.refresh")
        }
        .padding(.horizontal, Space.md)
        .frame(height: 36)
    }

    // MARK: body

    @ViewBuilder private var content: some View {
        if let built {
            VStack(spacing: 0) {
                if controller.failure != nil {
                    HomeFailureLine(source: "the Overview",
                                    detail: "Showing the previous read.",
                                    onRetry: { refreshNonce += 1; controller.refresh() })
                        .padding(.horizontal, Space.lg).padding(.top, Space.sm)
                }
                ScrollView {
                    ProjectOverviewContent(model: built.filtered(by: query), width: width, open: open)
                        .padding(Space.lg)
                }
            }
            .onGeometryChange(for: CGFloat.self, of: { $0.size.width }, action: { if width != $0 { width = $0 } })
        } else if controller.failure != nil {
            HomeFailureLine(source: "the Overview", detail: "The saved project data could not be read.",
                            onRetry: { refreshNonce += 1; controller.refresh() })
                .padding(Space.lg).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        } else if controller.phase == .waitingCleanup {
            Text("Waiting for the current read to close").font(.callout).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if !admitted {
            Text("Overview unavailable for this project").font(.callout).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            // First load only: a spinner. Later refreshes keep the page.
            ProgressView().controlSize(.regular).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    // MARK: load

    private func rebuild(_ snap: ProjectDashboardSnapshot) {
        let inputs = ProjectOverviewInputs(project: project, dashboard: .ok(snap), receipts: extras.receipts,
                                           missionCounts: missionCounts, tokens: extras.tokens,
                                           commitDates: extras.commitDates, checks: extras.checks,
                                           newsUnread: newsUnread)
        let made = ProjectOverviewModel.make(inputs, now: Date())
        if built != made { built = made }
    }

    /// The page appears as soon as the dashboard snapshot is there; each extra
    /// source fills in as it arrives (showing "Loading" as Unknown until then),
    /// so a slow receipts or token read never holds the whole page behind a spinner.
    private func reload() async {
        guard let snap = displayed else { return }
        let path = model.commandemPath
        let proj = model.projects.first { $0.name == project }
        let dir = proj?.workingDir
        let saved = proj?.checkResults
        let name = project
        var e = extras
        e.checks = .ok((saved ?? []).map { OverviewCheck(name: $0.name, ok: $0.ok) })
        if e != extras { extras = e }
        rebuild(snap)
        async let receipts = OverviewExtrasLoader.loadReceipts(commandemPath: path, project: name)
        async let commits = OverviewExtrasLoader.loadCommits(workingDir: dir)
        async let tokens = OverviewExtrasLoader.loadTokens(commandemPath: path, project: name)
        let c = await commits
        guard !Task.isCancelled else { return }
        extras.commitDates = c; rebuild(snap)
        let r = await receipts
        guard !Task.isCancelled else { return }
        extras.receipts = r; rebuild(snap)
        let t = await tokens
        guard !Task.isCancelled else { return }
        extras.tokens = t; rebuild(snap)
    }
}
