import SwiftUI

// StatusView is the phone home screen: the attention-bucketed cross-project
// view ("what needs me right now?"), pull-to-refresh, tap a project for detail
// + dispatch. Mirrors the CLI/menubar grouping (Go computes the buckets).
struct StatusView: View {
    @EnvironmentObject var api: CommandemAPI
    @State private var data: StatusResponse?
    @State private var error: String?
    @State private var loading = true
    @StateObject private var reach = ReachabilityModel()

    var body: some View {
        NavigationStack {
            Group {
                if loading && data == nil {
                    ProgressView("Loading…")
                } else if let data {
                    List {
                        bucket("Needs attention", data.attention, tint: .orange, showSuggest: true)
                        bucket("Active", data.active, tint: .blue, showSuggest: false)
                        bucket("Idle", data.idle, tint: .secondary, showSuggest: false)
                    }
                    .listStyle(.insetGrouped)
                    .overlay { if allEmpty(data) { emptyState } }
                } else if let error {
                    ContentUnavailableView("Couldn't reach Commandem", systemImage: "wifi.exclamationmark",
                                           description: Text(error))
                }
            }
            .safeAreaInset(edge: .top) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await reach.refresh(api) } })
            }
            .navigationTitle("Commandem")
            .navigationDestination(for: Project.self) { p in
                ProjectDetailView(project: p)
            }
            .task { reach.start(api) }
            .onDisappear { reach.stop() }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    NavigationLink {
                        FleetView()
                    } label: {
                        Image(systemName: "point.3.connected.trianglepath.dotted")
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button("Refresh", systemImage: "arrow.clockwise") { Task { await load() } }
                        if api.demo {
                            Button("Exit demo", systemImage: "xmark.circle") { api.signOut() }
                        } else {
                            Button("Sign out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) {
                                api.signOut()
                            }
                        }
                    } label: { Image(systemName: "ellipsis.circle") }
                }
            }
            .refreshable { await load() }
            // Auto-refresh honoring the server's refresh_ms (its --interval),
            // floor 3s. The .task dies with the view, so no loop outlives it.
            .task { await pollLoop() }
        }
    }

    private func pollLoop() async {
        await load()
        while !Task.isCancelled {
            let ms = max(data?.refreshMs ?? 5000, 3000)
            try? await Task.sleep(for: .milliseconds(ms))
            if Task.isCancelled { return }
            await load()
        }
    }

    @ViewBuilder
    private func bucket(_ title: String, _ projects: [Project], tint: Color, showSuggest: Bool) -> some View {
        if !projects.isEmpty {
            Section(header: Text("\(title) (\(projects.count))").foregroundStyle(tint)) {
                ForEach(projects) { p in
                    NavigationLink(value: p) {
                        ProjectRow(project: p, tint: tint, showSuggest: showSuggest)
                    }
                }
            }
        }
    }

    private var emptyState: some View {
        ContentUnavailableView("Nothing needs you", systemImage: "checkmark.circle",
                               description: Text("No projects are in the attention bucket right now."))
    }

    private func allEmpty(_ d: StatusResponse) -> Bool {
        d.attention.isEmpty && d.active.isEmpty && d.idle.isEmpty
    }

    private func load() async {
        if data == nil { loading = true }
        do {
            let fresh = try await api.status()
            // Change-detected on the BUCKETS: ts changes every fetch, so a
            // whole-payload compare would re-render every poll for nothing.
            if fresh.attention != data?.attention || fresh.active != data?.active
                || fresh.idle != data?.idle {
                data = fresh
            }
            error = nil
        } catch {
            // Keep stale data on a failed background poll.
            if data == nil { self.error = error.localizedDescription }
        }
        loading = false
    }
}

struct ProjectRow: View {
    let project: Project
    let tint: Color
    let showSuggest: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 8) {
                Circle().fill(tint).frame(width: 8, height: 8)
                Text(project.name).font(.body).fontWeight(.medium)
            }
            Text(project.summary).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            if showSuggest, let s = project.suggest, !s.isEmpty {
                Text(s).font(.caption2).foregroundStyle(.orange).italic().lineLimit(2)
            }
        }
        .padding(.vertical, 2)
    }
}
