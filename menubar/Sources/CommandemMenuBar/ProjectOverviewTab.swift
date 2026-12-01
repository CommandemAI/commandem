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
    var receiptAttributionNote: String? = nil
    var agentActivity: OverviewSource<OverviewActivity> = .unavailable("Reading cached agent activity…")
    var workbenches: OverviewSource<[WorkbenchSlotJSON]> = .unavailable("Loading")
    var squadrons: OverviewSource<[SquadronJSON]> = .unavailable("Loading")
    var chatModels: [String: String] = [:]
}

/// Reads the supplementary sources. Every call runs off the main thread
/// (`CommandemExec.captureRaw` hops to a global queue; decoding is in a detached
/// task), so nothing here can stall the window.
enum OverviewExtrasLoader {
    private struct ReceiptFile: Decodable { let receipts: [OverviewReceipt] }

    static func loadReceipts(commandemPath: String?, project: String,
                             onAttribution: (@MainActor (String?) -> Void)? = nil) async -> OverviewSource<[OverviewReceipt]> {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["queue", "--receipts", "--json", "--period", "30d", "--all-workspaces"], timeout: 30)
        guard r.ok else { return .unavailable("Run receipts could not be read.") }
        let text = r.output
        let selection = await Task.detached(priority: .utility) { () -> OverviewReceiptSelection? in
            guard let data = text.data(using: .utf8),
                  let f = try? JSONDecoder().decode(ReceiptFile.self, from: data) else { return nil }
            return OverviewReceiptSelection.select(f.receipts, project: project)
        }.value
        guard let selection else { return .unavailable("run receipts could not be decoded") }
        if !Task.isCancelled { await onAttribution?(selection.note) }
        return .ok(selection.receipts)
    }

    /// Reuse Usage's decoder, TTL cache and archive-only read. One in-progress
    /// Overview read can serve both mounted panes; no second report cache.
    static func loadTokens(commandemPath: String?, project: String,
                           onPending: (@MainActor (OverviewSource<OverviewTokens>) -> Void)? = nil,
                           onActivity: (@MainActor (OverviewSource<OverviewActivity>) -> Void)? = nil) async -> OverviewSource<OverviewTokens> {
        let lifetime = UsageReadLifetime()
        return await withTaskCancellationHandler {
            guard !Task.isCancelled else { return .unavailable("Cancelled") }
            let result = await UsageTokens.fetch(commandemPath: commandemPath, period: .month, project: project) { report in
                let sample = await Task.detached(priority: .utility) { OverviewUsageSample(report) }.value
                guard lifetime.active else { return }
                onPending?(sample.tokens)
                guard lifetime.active else { return }
                onActivity?(sample.activity)
            }
            guard lifetime.active, !Task.isCancelled else { return .unavailable("Cancelled") }
            switch result {
            case .success(let report):
                let sample = await Task.detached(priority: .utility) { OverviewUsageSample(report) }.value
                guard lifetime.active, !Task.isCancelled else { return .unavailable("Cancelled") }
                await onActivity?(sample.activity)
                return sample.tokens
            case .failure(let error):
                let reason = "Background token read or warm-up failed: " + error.message
                await onActivity?(.unavailable(reason))
                return .unavailable(reason)
            }
        } onCancel: { lifetime.cancel() }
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
    @Environment(\.renderContext) private var renderContext
    let project: String
    @ObservedObject var controller: ProjectDashboardLoading.Controller
    let model: CommandemModel
    let findPaneKey: String?
    /// Mission counts from the Roadmap view's own load (no second roadmap read).
    let missionCounts: OverviewSource<OverviewMissionCounts>
    let newsUnread: Int?
    /// From the Roadmap view's own load (no second roadmap read).
    var campaigns: OverviewSource<[OverviewCampaignRow]> = .unavailable("The roadmap is still loading")
    let open: (OverviewDestination) -> Void

    @State private var extras = OverviewExtras()
    @State private var built: ProjectOverviewModel?
    @State private var width: CGFloat = 0
    @State private var query = ""
    @State private var refreshNonce = 0
    @FocusState private var findFocused: Bool

    /// Supplementary reads belong to one mounted context, not to each stream
    /// publication. Keep the publication counter for diagnostics only: timestamp
    /// churn must not cancel a slow receipt/token read.
    struct LoadKey: Equatable {
        let project: String
        let publications: Int
        let refresh: Int
        var context: ProjectDashboardLoading.Controller.Context? = nil
        var hasSnapshot = false
        static func == (a: Self, b: Self) -> Bool {
            a.project.utf8.elementsEqual(b.project.utf8) && a.context == b.context
                && a.hasSnapshot == b.hasSnapshot && a.refresh == b.refresh
        }
    }
    private var loadKey: LoadKey {
        LoadKey(project: project, publications: controller.counts.valuePublications, refresh: refreshNonce,
                context: controller.context, hasSnapshot: displayed != nil)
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
        let _ = RenderWatch.tick("ProjectOverviewTab", context: renderContext)
        VStack(spacing: 0) {
            toolbar
            Divider()
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("project.dashboard.region")
        .task(id: loadKey) {
            // A minute cadence keeps secondary sources fresh without tying their
            // process lifetime to stream ticks. Explicit Refresh remains immediate.
            while !Task.isCancelled {
                await reload()
                try? await Task.sleep(nanoseconds: 60 * 1_000_000_000)
            }
        }
        .onChange(of: controller.value) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: missionCounts) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: newsUnread) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: campaigns) { _, _ in if let snap = displayed { rebuild(snap) } }
        .onChange(of: controller.context) { _, _ in
            query = ""; built = nil; extras = OverviewExtras()
        }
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

    /// The page's Needs you rows ARE this project's rows of the one shared list
    /// (model.needsYou), so it can never say "Nothing needs you" while the
    /// sidebar, Home and the badge count this project. The saved dashboard's
    /// own list only stands in until the shared list is known.
    /// Squadron members the tracker's chat and workbench links resolve through.
    private var bridgeContext: BridgeActionContext {
        var c = BridgeActionContext()
        for sq in extras.squadrons.value ?? [] { c.register(sq) }
        return c
    }

    private func liveNeeds(_ m: ProjectOverviewModel) -> ProjectOverviewModel {
        guard let rows = OverviewNeeds.live(model.needsYou, project: project) else { return m }
        var out = m
        out.needsYou = rows
        return out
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
                    ProjectYourStepsSection(model: model, project: project).padding(.horizontal, Space.lg).padding(.top, Space.lg) // YourSteps.swift
                    ProjectOverviewContent(model: liveNeeds(built).filtered(by: query), width: width, open: open,
                                           retry: { refreshNonce += 1; controller.refresh() })
                        .equatable()
                        .padding(Space.lg)
                }
                .bridgeActions(model: model, paneHost: nil, context: bridgeContext,
                               onChanged: { refreshNonce += 1; controller.refresh() })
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
        let raw = ProjectOverviewInputs(project: project, dashboard: .ok(snap), receipts: extras.receipts,
                                           missionCounts: missionCounts, tokens: extras.tokens,
                                           commitDates: extras.commitDates, checks: extras.checks,
                                           newsUnread: newsUnread, receiptAttributionNote: extras.receiptAttributionNote, agentActivity: extras.agentActivity,
                                           workbenches: extras.workbenches, squadrons: extras.squadrons,
                                           chatModels: extras.chatModels, campaigns: campaigns)
        let inputs = ClickWindowCapture.active ? ClickWindowCapture.overviewInputs(raw) : raw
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
        async let receipts = OverviewExtrasLoader.loadReceipts(commandemPath: path, project: name) { note in
            guard !Task.isCancelled, self.project.utf8.elementsEqual(name.utf8), admitted else { return }
            extras.receiptAttributionNote = note
        }
        async let commits = OverviewExtrasLoader.loadCommits(workingDir: dir)
        async let lanes = AgentTrackerLoader.load(commandemPath: path, project: name)
        async let tokens = OverviewExtrasLoader.loadTokens(commandemPath: path, project: name, onPending: { pending in
            guard !Task.isCancelled, self.project.utf8.elementsEqual(name.utf8), admitted else { return }
            extras.tokens = pending
            if let current = displayed { rebuild(current) }
        }, onActivity: { activity in
            guard !Task.isCancelled, self.project.utf8.elementsEqual(name.utf8), admitted else { return }
            extras.agentActivity = activity
            if let current = displayed { rebuild(current) }
        })
        let c = await commits
        guard !Task.isCancelled else { return }
        extras.commitDates = c
        let l = await lanes
        guard !Task.isCancelled else { return }
        extras.workbenches = l.workbenches
        extras.squadrons = l.squadrons
        extras.chatModels = l.chatModels
        if let current = displayed { rebuild(current) }
        let r = await receipts
        guard !Task.isCancelled else { return }
        extras.receipts = r
        if let current = displayed { rebuild(current) }
        let t = await tokens
        guard !Task.isCancelled else { return }
        extras.tokens = t
        if let current = displayed { rebuild(current) }
    }
}

private struct OverviewUsageSample {
    let tokens: OverviewSource<OverviewTokens>
    let activity: OverviewSource<OverviewActivity>
    init(_ report: UsageTokens.Report) {
        tokens = OverviewTokensParse.fromReport(report)
        activity = OverviewActivity.make(report, now: Date())
    }
}
