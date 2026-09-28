import PlanningSyncContract
import SwiftUI

// RoadmapView is the phone-sized answer to "what is in flight across the
// fleet?" It renders the existing read-only /api/roadmap contract and keeps
// mission detail one tap away without duplicating roadmap policy on-device.
struct RoadmapView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var roadmap: RoadmapResponse?
    @State private var planningSync: PlanningSyncSnapshot?
    @State private var loading = true
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Group {
                if loading && roadmap == nil {
                    ProgressView("Loading roadmap…")
                } else if let roadmap {
                    List {
                        Section("Fleet progress") {
                            VStack(alignment: .leading, spacing: 8) {
                                HStack {
                                    Text("\(roadmap.active) active project\(roadmap.active == 1 ? "" : "s")")
                                    Spacer()
                                    Text("\(roadmap.missionsDone) / \(roadmap.missionsTotal) missions")
                                        .foregroundStyle(.secondary)
                                }
                                ProgressView(value: Double(roadmap.missionsDone),
                                             total: Double(max(roadmap.missionsTotal, 1)))
                            }
                        }
                        if let planningSync {
                            Section("Planning Sync") {
                                NavigationLink {
                                    MobilePlanningSyncView(snapshot: planningSync)
                                } label: {
                                    let summary = PlanningSyncSummary(snapshot: planningSync)
                                    VStack(alignment: .leading, spacing: 5) {
                                        Label(summary.state.rawValue,
                                              systemImage: "arrow.triangle.2.circlepath")
                                            .fontWeight(.medium)
                                        Text("\(summary.bindingCount) bindings · \(summary.conflictCount) conflicts · \(summary.receiptCount) receipts")
                                            .font(.caption).foregroundStyle(.secondary)
                                    }
                                }
                            }
                        }
                        missionSection("Now", status: "now", roadmap: roadmap)
                        missionSection("Next", status: "next", roadmap: roadmap)
                        Section("Projects") {
                            ForEach(roadmap.projects) { project in
                                NavigationLink {
                                    ProjectRoadmapView(
                                        project: project,
                                        missions: roadmap.missions.filter { $0.project == project.project })
                                } label: {
                                    RoadmapProjectRow(project: project)
                                }
                            }
                        }
                    }
                    .listStyle(.insetGrouped)
                    .mobileThemedScrollableBackground()
                    .overlay {
                        if roadmap.projects.isEmpty {
                            ContentUnavailableView("No roadmaps yet", systemImage: "map",
                                                   description: Text("Add a roadmap on the Mac to track current work here."))
                        }
                    }
                } else if let error {
                    ContentUnavailableView("Couldn't load roadmaps", systemImage: "map",
                                           description: Text(error))
                }
            }
            .safeAreaInset(edge: .top) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
            }
            .navigationTitle("Roadmap")
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Refresh", systemImage: "arrow.clockwise") { Task { await load() } }
                }
            }
            .refreshable { await load() }
            .task { await load() }
        }
    }

    @ViewBuilder
    private func missionSection(_ title: String, status: String, roadmap: RoadmapResponse) -> some View {
        let missions = roadmap.missions.filter { $0.status == status }
        if !missions.isEmpty {
            Section("\(title) (\(missions.count))") {
                ForEach(missions) { RoadmapMissionRow(mission: $0, showProject: true) }
            }
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        if roadmap == nil { loading = true }
        do {
            roadmap = try await api.roadmap()
            if let envelope = try? await api.planningSync() {
                planningSync = envelope.planningSync
            }
            error = nil
        } catch {
            if roadmap == nil { self.error = error.localizedDescription }
        }
        loading = false
    }
}

private struct MobilePlanningSyncView: View {
    let snapshot: PlanningSyncSnapshot

    var body: some View {
        let summary = PlanningSyncSummary(snapshot: snapshot)
        List {
            Section("Status") {
                LabeledContent("State", value: summary.state.rawValue)
                LabeledContent("Bindings", value: "\(summary.bindingCount)")
                LabeledContent("Conflicts", value: "\(summary.conflictCount)")
                LabeledContent("Receipts", value: "\(summary.receiptCount)")
            }
            Section("Capabilities") {
                ForEach(snapshot.availability, id: \.action) { item in
                    Label(item.action.rawValue.capitalized,
                          systemImage: item.available ? "checkmark.circle.fill" : "minus.circle")
                        .foregroundStyle(item.available ? .primary : .secondary)
                }
            }
            Section("Bindings") {
                if snapshot.bindings.isEmpty { Text("No bindings").foregroundStyle(.secondary) }
                ForEach(snapshot.bindings) { record in
                    syncRow(record.binding.localProject + " ↔ " + record.binding.remoteContainer,
                            [record.binding.connection.provider, record.binding.connection.account,
                             record.binding.connection.profile, record.binding.authority]
                                .filter { !$0.isEmpty }.joined(separator: " · "))
                }
            }
            Section("Previews") {
                if snapshot.previews.isEmpty { Text("No previews").foregroundStyle(.secondary) }
                ForEach(Array(snapshot.previews.enumerated()), id: \.offset) { _, preview in
                    syncRow(preview.source.kind + " " + preview.source.id,
                            "\(preview.writes.count) writes · \(preview.losses.count) losses")
                }
            }
            Section("Apply & Pull") {
                if snapshot.operations.isEmpty { Text("No operations").foregroundStyle(.secondary) }
                ForEach(snapshot.operations) { operation in
                    syncRow(operation.action.rawValue.capitalized, operation.status)
                }
            }
            Section("Health") {
                if snapshot.health.isEmpty { Text("No health records").foregroundStyle(.secondary) }
                ForEach(snapshot.health) { health in
                    syncRow(health.state.capitalized, health.detail ?? health.bindingID)
                }
            }
            Section("Conflicts") {
                if snapshot.conflicts.isEmpty { Text("No conflicts").foregroundStyle(.secondary) }
                ForEach(snapshot.conflicts) { conflict in
                    syncRow(conflict.source.kind + " " + conflict.source.id,
                            (conflict.field ?? "object") + " · " + conflict.state)
                }
            }
            Section("Receipts") {
                if snapshot.receipts.isEmpty { Text("No receipts").foregroundStyle(.secondary) }
                ForEach(snapshot.receipts) { receipt in
                    syncRow(receipt.action.rawValue.capitalized + " · " + receipt.status, receipt.at)
                }
            }
        }
        .mobileThemedScrollableBackground()
        .navigationTitle("Planning Sync")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func syncRow(_ title: String, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title).fontWeight(.medium)
            Text(detail).font(.caption).foregroundStyle(.secondary)
        }
    }
}

private struct RoadmapProjectRow: View {
    let project: RoadmapProject
    @Environment(\.mobileTheme) private var mobileTheme

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(project.project).fontWeight(.semibold)
                Spacer()
                Text("\(project.missionsDone)/\(project.missionsTotal)")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if let now = project.now, !now.isEmpty {
                Label(now, systemImage: "bolt.fill")
                    .font(.caption).foregroundStyle(StatusPalette.info(theme: mobileTheme)).lineLimit(2)
            }
            ProgressView(value: Double(project.missionsDone), total: Double(max(project.missionsTotal, 1)))
        }
        .padding(.vertical, 3)
    }
}

private struct ProjectRoadmapView: View {
    let project: RoadmapProject
    let missions: [RoadmapMission]

    var body: some View {
        List {
            Section("Progress") { RoadmapProjectRow(project: project) }
            ForEach(["now", "next", "later", "done"], id: \.self) { status in
                let matching = missions.filter { $0.status == status }
                if !matching.isEmpty {
                    Section(status.capitalized) {
                        ForEach(matching) { RoadmapMissionRow(mission: $0, showProject: false) }
                    }
                }
            }
        }
        .mobileThemedScrollableBackground()
        .navigationTitle(project.project)
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct RoadmapMissionRow: View {
    let mission: RoadmapMission
    let showProject: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack(alignment: .firstTextBaseline) {
                Text("#\(mission.index)").font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                Text(mission.title).fontWeight(.medium)
            }
            if showProject { Text(mission.project).font(.caption).foregroundStyle(.secondary) }
            if let note = mission.note, !note.isEmpty {
                Text(note).font(.caption).foregroundStyle(.secondary).lineLimit(3)
            }
            HStack(spacing: 10) {
                if let total = mission.tasksTotal, total > 0 {
                    Label("\(mission.tasksDone ?? 0)/\(total)", systemImage: "checklist")
                }
                if let due = mission.due, !due.isEmpty {
                    Label(due, systemImage: "calendar")
                }
                if let issue = mission.issue, issue > 0 {
                    Label("#\(issue)", systemImage: "number")
                }
            }
            .font(.caption2).foregroundStyle(.secondary)
            if let comment = mission.lastComment, !comment.isEmpty {
                Label(comment, systemImage: "text.bubble")
                    .font(.caption2).foregroundStyle(.secondary).lineLimit(2)
            }
        }
        .padding(.vertical, 3)
    }
}
