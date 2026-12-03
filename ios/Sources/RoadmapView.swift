import PlanningSyncContract
import SwiftUI

// RoadmapView is the phone-sized answer to "what is in flight across the
// fleet?" It renders the existing read-only /api/roadmap contract and keeps
// mission detail one tap away without duplicating roadmap policy on-device.
struct RoadmapView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var roadmap: RoadmapResponse?
    @State private var loading = true
    @State private var error: String?
    @State private var stale: String?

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
                        missionSection("Now", status: "now", roadmap: roadmap)
                        missionSection("Next", status: "next", roadmap: roadmap)
                        Section("Projects") {
                            ForEach(roadmap.projects) { project in
                                NavigationLink {
                                    ProjectRoadmapView(
                                        project: project,
                                        missions: roadmap.missions.filter { $0.project == project.project },
                                        campaigns: roadmap.campaigns.filter { $0.project == project.project })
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
                    ReadFailureView(reason: error, onRetry: { Task { await load() } })
                }
            }
            .safeAreaInset(edge: .top) {
                VStack(spacing: 8) {
                    ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                       onRetry: { Task { await retry() } })
                    if let stale {
                        StaleDataBanner(reason: stale, onRetry: { Task { await load() } }).padding(.horizontal, 12)
                    }
                }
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
                ForEach(missions) { mission in
                    if let durableID = mission.durableID {
                        NavigationLink {
                            LocalCommentsView(kind: "mission", projectID: mission.project,
                                              objectID: durableID, title: mission.title)
                        } label: {
                            RoadmapMissionRow(mission: mission, showProject: true)
                        }
                    } else {
                        RoadmapMissionRow(mission: mission, showProject: true)
                    }
                }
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
            error = nil
            stale = nil
        } catch {
            let outcome = MobileRefresh.apply(current: roadmap, result: Result<RoadmapResponse, Error>.failure(error))
            if let reason = outcome.blockingReason { self.error = reason }
            stale = outcome.staleReason
        }
        loading = false
    }
}

// DiagnosticsPlanningSyncView is the Settings > Diagnostics entry point: it
// owns its own fetch (moved out of RoadmapView, which no longer surfaces
// this read-only sync-internals screen inline -- a diagnostics-only screen
// does not belong in the primary Roadmap navigation flow).
struct DiagnosticsPlanningSyncView: View {
    @EnvironmentObject var api: CommandemAPI
    @State private var snapshot: PlanningSyncSnapshot?
    @State private var loading = true
    @State private var error: String?

    var body: some View {
        Group {
            if let snapshot {
                MobilePlanningSyncView(snapshot: snapshot)
            } else if loading {
                ProgressView("Loading Planning Sync…")
                    .navigationTitle("Planning Sync")
                    .navigationBarTitleDisplayMode(.inline)
            } else {
                ReadFailureView(reason: error ?? MobileReadFailure.words["unknown"]!, onRetry: { Task { await load() } })
                    .navigationTitle("Planning Sync")
                    .navigationBarTitleDisplayMode(.inline)
            }
        }
        .task { await load() }
    }

    private func load() async {
        loading = true
        do {
            let envelope = try await api.planningSync()
            if let value = envelope.planningSync {
                snapshot = value
                error = nil
            } else {
                error = "The Mac returned no Planning Sync data."
            }
        } catch {
            self.error = MobileReadFailure.reason(for: error)
        }
        loading = false
    }
}

struct MobilePlanningSyncView: View {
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

struct ProjectRoadmapView: View {
    let project: RoadmapProject
    let missions: [RoadmapMission]
    let campaigns: [RoadmapCampaign]

    var body: some View {
        List {
            Section("Progress") { RoadmapProjectRow(project: project) }
            Section("Local Comments") {
                NavigationLink {
                    LocalCommentsView(kind: "project", projectID: project.project,
                                      objectID: project.project, title: project.project)
                } label: {
                    Label("Project thread", systemImage: "text.bubble")
                }
            }
            if !campaigns.isEmpty {
                Section("Campaigns") {
                    ForEach(campaigns) { campaign in
                        if let durableID = campaign.durableID {
                            NavigationLink {
                                LocalCommentsView(kind: "campaign", projectID: campaign.project,
                                                  objectID: durableID, title: campaign.title)
                            } label: {
                                RoadmapCampaignRow(campaign: campaign)
                            }
                        } else {
                            RoadmapCampaignRow(campaign: campaign)
                        }
                    }
                }
            }
            ForEach(["now", "next", "later", "done"], id: \.self) { status in
                let matching = missions.filter { $0.status == status }
                if !matching.isEmpty {
                    Section(status.capitalized) {
                        ForEach(matching) { mission in
                            if let durableID = mission.durableID {
                                NavigationLink {
                                    LocalCommentsView(kind: "mission", projectID: mission.project,
                                                      objectID: durableID, title: mission.title)
                                } label: {
                                    RoadmapMissionRow(mission: mission, showProject: false)
                                }
                            } else {
                                RoadmapMissionRow(mission: mission, showProject: false)
                            }
                        }
                    }
                }
            }
        }
        .mobileThemedScrollableBackground()
        .navigationTitle(project.project)
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct RoadmapCampaignRow: View {
    let campaign: RoadmapCampaign

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(campaign.title).fontWeight(.medium)
            Text("\(campaign.missionsDone ?? 0)/\(campaign.missionsTotal ?? 0) missions · \(campaign.status)")
                .font(.caption).foregroundStyle(.secondary)
        }
    }
}

@MainActor
private struct LocalCommentsView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let kind: String
    let projectID: String
    let objectID: String
    let title: String

    @State private var response: LocalCommentsResponse?
    @State private var draft = ""
    @State private var loading = true
    @State private var readInFlight = false
    @State private var posting = false
    @State private var error: String?
    @FocusState private var composerFocused: Bool

    private var commentsClient: CommandemAPI {
        #if DEBUG && os(iOS)
        return fixture?.api ?? api
        #else
        return api
        #endif
    }

    #if DEBUG && os(iOS)
    private var fixture: LocalCommentsRecoveryFixture? {
        LocalCommentsRecoveryFixture.current()
    }
    #endif

    var body: some View {
        List {
            Section {
                Label("Local Comment", systemImage: "text.bubble").fontWeight(.semibold)
                Text("Planning discussion stored on your Mac. This does not message an agent or post to the Board.")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("comments.local.explanation")
            }
            Section("Thread") {
                if loading && response == nil {
                    ProgressView("Loading comments…")
                } else if let comments = response?.localComments.comments, !comments.isEmpty {
                    ForEach(comments) { comment in
                        VStack(alignment: .leading, spacing: 5) {
                            Text(comment.tombstone == true ? "[deleted]" : comment.body)
                                .foregroundStyle(comment.tombstone == true ? .secondary : .primary)
                            Text("\(comment.author.displayName ?? "Local author") · \(comment.provenance.origin.capitalized)")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        .padding(.vertical, 2)
                    }
                    if response?.truncated == true {
                        Text("Showing the newest \(comments.count) of \(response?.total ?? comments.count) comments.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                } else if response != nil {
                    Text("No local comments yet.").foregroundStyle(.secondary)
                } else {
                    Text("Comments are unavailable. Retry to check this thread.")
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("comments.local.read.unavailable")
                    Button("Retry") { Task { await load() } }
                        .buttonStyle(.bordered)
                        .disabled(loading || readInFlight || posting)
                        .accessibilityIdentifier("comments.local.retry")
                }
            }
            Section("Add a local comment") {
                TextField("Comment", text: $draft, axis: .vertical)
                    .lineLimit(2...6)
                    .focused($composerFocused)
                    .accessibilityIdentifier("comments.local.draft")
                HStack {
                    Text("\(draft.utf8.count) / 4096 bytes")
                        .font(.caption2).foregroundStyle(.secondary)
                    Spacer()
                    Button(posting ? "Posting…" : "Post") { Task { await post() } }
                        .disabled(loading || readInFlight || posting || draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || draft.utf8.count > 4096)
                        .accessibilityIdentifier("comments.local.post")
                }
                if let error {
                    Text(error).font(.caption).foregroundStyle(.red)
                        .accessibilityIdentifier("comments.local.read.error")
                    Text("Your draft is still here. Retry when this Mac is reachable.")
                        .font(.caption2).foregroundStyle(.secondary)
                }
            }
        }
        .mobileThemedScrollableBackground()
        .accessibilityIdentifier("comments.local.thread")
        .safeAreaInset(edge: .bottom, spacing: 0) {
            #if DEBUG && os(iOS)
            if let fixture {
                LocalCommentsFixtureEvidence(
                    fixture: fixture, dynamicType: String(describing: dynamicTypeSize))
            }
            #endif
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                if composerFocused {
                    Spacer()
                    Button("Done") { composerFocused = false }
                        .accessibilityIdentifier("comments.local.dismiss-keyboard")
                }
            }
        }
        .refreshable { await load() }
        .task {
            #if DEBUG && os(iOS)
            if let fixture {
                await fixture.prepare()
                guard fixture.isReady else {
                    loading = false
                    return
                }
            }
            #endif
            await load()
        }
    }

    private func load() async {
        #if DEBUG && os(iOS)
        if let fixture, !fixture.isReady { return }
        #endif
        guard !readInFlight, !posting else { return }
        readInFlight = true
        loading = true
        #if DEBUG && os(iOS)
        // Observe the actual accepted read, independently of URLProtocol's
        // completion counter. Refusing evidence never refuses product work.
        let readWitnessFixture = fixture
        let readWitnessTicket = readWitnessFixture?.beginAcceptedRead()
        var readWitnessOutcome: LocalCommentsRecoveryFixture.AcceptedReadOutcome?
        #endif
        defer {
            readInFlight = false
            loading = false
            #if DEBUG && os(iOS)
            readWitnessFixture?.finishAcceptedRead(readWitnessTicket, outcome: readWitnessOutcome)
            #endif
        }
        do {
            response = try await commentsClient.localComments(kind: kind, projectID: projectID, objectID: objectID)
            error = nil
            #if DEBUG && os(iOS)
            readWitnessOutcome = .success
            #endif
        } catch {
            #if DEBUG && os(iOS)
            if let failure = error as? APIError, case .status(503) = failure {
                readWitnessOutcome = .status503
            } else {
                readWitnessOutcome = .otherFailure
            }
            #endif
            if response == nil { self.error = MobileReadFailure.reason(for: error) }
        }
    }

    private func post() async {
        #if DEBUG && os(iOS)
        if let fixture, !fixture.isReady { return }
        #endif
        guard !readInFlight, !posting, !(loading && response == nil) else { return }
        let outgoing = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !outgoing.isEmpty else { return }
        posting = true
        do {
            response = try await commentsClient.addLocalComment(kind: kind, projectID: projectID,
                                                     objectID: objectID, body: outgoing)
            draft = "" // only a server-confirmed durable write consumes the draft
            error = nil
        } catch {
            self.error = MobileReadFailure.reason(for: error) // draft intentionally retained
        }
        posting = false
    }
}

#if DEBUG && os(iOS)
@MainActor
private struct LocalCommentsFixtureEvidence: View {
    @ObservedObject var fixture: LocalCommentsRecoveryFixture
    let dynamicType: String

    var body: some View {
        let ledger = fixture.ledger(dynamicType: dynamicType)
        let readHandler = fixture.readHandlerWitness
        VStack(alignment: .leading, spacing: 0) {
            Text(ledger)
                .font(.system(size: 9, design: .monospaced))
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(6)
                .background(.thinMaterial)
                .accessibilityIdentifier("comments.local.fixture.ledger")
                .accessibilityLabel(ledger)
                .accessibilityValue(ledger)
            Text(readHandler)
                .font(.system(size: 9, design: .monospaced))
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(6)
                .background(.thinMaterial)
                .accessibilityIdentifier("comments.local.fixture.read-handler")
                .accessibilityLabel(readHandler)
                .accessibilityValue(readHandler)
            if let ticket = fixture.heldInitialReadTicket {
                Button("Release fixture read") { fixture.releaseHeldInitialRead(ticket) }
                    .buttonStyle(.bordered)
                    .padding(.horizontal, 6)
                    .padding(.bottom, 6)
                    .accessibilityIdentifier("comments.local.fixture.release.initial-read")
            }
        }
    }
}
#endif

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
