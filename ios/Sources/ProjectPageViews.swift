import SwiftUI

// The pages that used to be root tabs (Roadmap, Inbox) and the fleet's queue
// and diffs, reached from a project page. Each shows only that project's
// slice of the payload the Mac already returned; none re-derives anything.

struct ProjectPlanView: View {
    let project: String
    @EnvironmentObject var api: CommandemAPI
    @State private var roadmap: RoadmapResponse?
    @State private var error: String?
    @State private var stale: String?

    var body: some View {
        Group {
            if let roadmap {
                if let entry = roadmap.projects.first(where: { $0.project == project }) {
                    ProjectRoadmapView(
                        project: entry,
                        missions: roadmap.missions.filter { $0.project == project },
                        campaigns: roadmap.campaigns.filter { $0.project == project })
                } else {
                    ContentUnavailableView("No roadmap yet", systemImage: "map",
                                           description: Text("Add a roadmap for \(project) on the Mac."))
                }
            } else if let error {
                ReadFailureView(reason: error, onRetry: { Task { await load() } })
            } else {
                ProgressView("Loading plan…")
            }
        }
        .safeAreaInset(edge: .top) {
            if let stale { StaleDataBanner(reason: stale, onRetry: { Task { await load() } }).padding(.horizontal, 12) }
        }
        .loadedMarker("projectPlan.loaded", when: roadmap != nil || error != nil)
        .navigationTitle("\(project) plan")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
    }

    private func load() async {
        do { roadmap = try await api.roadmap(); error = nil; stale = nil }
        catch {
            let outcome = MobileRefresh.apply(current: roadmap, result: Result<RoadmapResponse, Error>.failure(error))
            if let reason = outcome.blockingReason { self.error = reason }
            stale = outcome.staleReason
        }
    }
}

struct ProjectQueueView: View {
    let project: String
    @EnvironmentObject var api: CommandemAPI
    @State private var data: QueueResponse?
    @State private var error: String?
    @State private var stale: String?
    @State private var message: String?
    @State private var reviewTarget: RunReviewTarget?

    var body: some View {
        Group {
            if let data {
                let runs = MobileProjectScope.runs((data.runs ?? []).filter {
                    ["queued", "planning", "executing"].contains($0.phase)
                }, project: project)
                let receipts = MobileProjectScope.receipts(data.receipts ?? [], project: project)
                List {
                    if let message { Text(message).font(.caption).foregroundStyle(.secondary) }
                    if !runs.isEmpty {
                        Section("In flight (\(runs.count))") {
                            ForEach(runs) { run in RunRow(run: run) { Task { await kill(run) } } }
                        }
                    }
                    if !receipts.isEmpty {
                        Section("Recent") {
                            ForEach(receipts.indices, id: \.self) { i in
                                ReceiptRow(receipt: receipts[i]) { reviewTarget = $0 }
                            }
                        }
                    }
                }
                .overlay {
                    if runs.isEmpty && receipts.isEmpty {
                        ContentUnavailableView("Nothing queued", systemImage: "list.bullet.rectangle",
                                               description: Text("No runs for \(project) yet."))
                    }
                }
            } else if let error {
                ReadFailureView(reason: error, onRetry: { Task { await load() } })
            } else {
                ProgressView("Loading queue…")
            }
        }
        .safeAreaInset(edge: .top) {
            if let stale { StaleDataBanner(reason: stale, onRetry: { Task { await load() } }).padding(.horizontal, 12) }
        }
        .loadedMarker("projectQueue.loaded", when: data != nil || error != nil)
        .navigationTitle("\(project) queue")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $reviewTarget) { target in NavigationStack { RunDiffView(target: target) } }
        .refreshable { await load() }
        .task { await load() }
    }

    private func load() async {
        do { data = try await api.queue(); error = nil; stale = nil }
        catch {
            let outcome = MobileRefresh.apply(current: data, result: Result<QueueResponse, Error>.failure(error))
            if let reason = outcome.blockingReason { self.error = reason }
            stale = outcome.staleReason
        }
    }

    private func kill(_ run: WebRun) async {
        do {
            try await api.dispatch(action: "kill", flags: ["run": run.id])
            message = "Kill sent."
            MobileHaptics.notify(.warning)
            await load()
        } catch { message = MobileReadFailure.reason(for: error) }
    }
}

struct ProjectDiffsView: View {
    let project: String
    @EnvironmentObject var api: CommandemAPI
    @State private var targets: [RunReviewTarget]?
    @State private var error: String?

    var body: some View {
        Group {
            if let targets {
                List(targets) { target in
                    NavigationLink(value: target) {
                        Label(target.branch, systemImage: "arrow.triangle.branch").lineLimit(1)
                    }
                }
                .navigationDestination(for: RunReviewTarget.self) { RunDiffView(target: $0) }
                .overlay {
                    if targets.isEmpty {
                        ContentUnavailableView("No diffs yet", systemImage: "doc.text.magnifyingglass",
                                               description: Text("Finished runs with a branch show up here."))
                    }
                }
            } else if let error {
                ContentUnavailableView("Couldn't load diffs", systemImage: "doc.text.magnifyingglass",
                                       description: Text(error))
            } else {
                ProgressView("Loading diffs…")
            }
        }
        .loadedMarker("projectDiff.loaded", when: targets != nil || error != nil)
        .navigationTitle("\(project) diffs")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            do { targets = MobileProjectScope.diffTargets(try await api.queue().receipts ?? [], project: project) }
            catch { self.error = MobileReadFailure.reason(for: error) }
        }
    }
}
