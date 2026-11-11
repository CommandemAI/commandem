#if DEBUG
import SwiftUI

/// Review-only fixture surfaces. No production route, subprocess, polling,
/// preference, registry mutation or provider dispatch is present in this file.
struct RedesignMissionFixture: Equatable, Identifiable {
    let id: String
    let title: String
    let project: String
    let stage: String
    let completed: Int
    let total: Int
    let gate: String
    let note: String
    /// Fixture rows for the Active now band; they name the fixture Missions
    /// above and are hypothetical, not registry or queue evidence.
    static let activeNow: [ActiveNowItem] = [
        .init(project: "Workspace", missionID: nil, index: 2, title: "Close the loop on chat work",
              state: "awaiting_approval", agent: "claude", runID: "fixture-run-1", sinceSeconds: 540, action: "approve"),
        .init(project: "Workspace", missionID: nil, index: 1, title: "Make planning clear at a glance",
              state: "running", agent: "codex", runID: "fixture-run-2", sinceSeconds: 1320, action: "watch"),
        .init(project: "Docs", missionID: nil, index: 3, title: "Publish the quick-start walkthrough",
              state: "queued", agent: "claude", runID: "fixture-run-3", sinceSeconds: 95, action: "watch"),
        .init(project: "Tools", missionID: nil, index: 4, title: "Bind account capacity to agent lanes",
              state: "failed_check", agent: "codex", runID: "fixture-run-4", sinceSeconds: 7260, action: "debrief")
    ]
    static let sample: [Self] = [
        .init(id: "fixture-plan", title: "Make planning clear at a glance", project: "Workspace", stage: "NOW", completed: 3, total: 5, gate: "Preflighted check", note: "Keep the plan readable at 100 Missions. Move notes and secondary actions into this detail panel; preserve the document renderer."),
        .init(id: "fixture-checks", title: "Close the loop on chat work", project: "Workspace", stage: "NOW", completed: 4, total: 6, gate: "Check attached", note: "Link the isolated candidate and its actual outcome gate. A completed process alone is not Verified."),
        .init(id: "fixture-docs", title: "Publish the quick-start walkthrough", project: "Docs", stage: "NEXT", completed: 1, total: 4, gate: "No check set", note: "Choose the smallest walkthrough that demonstrates plan, review, execution and Debrief. Publication still needs approval."),
        .init(id: "fixture-tools", title: "Bind account capacity to agent lanes", project: "Tools", stage: "NEXT", completed: 0, total: 3, gate: "Check draft", note: "Capacity is Unknown until a current account observation is supplied. Do not infer it from a model name."),
        .init(id: "fixture-done", title: "Keep shell sessions across app relaunch", project: "Workspace", stage: "DONE", completed: 3, total: 3, gate: "Fixture outcome passed", note: "This is a hypothetical completed Mission, not current registry evidence.")
    ]
}

private struct ProposalBanner: View {
    var body: some View {
        Label("Design proposal · fixture data · no work will run", systemImage: "eye")
            .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
    }
}
private struct ProposalCard<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title).font(.headline)
            content
        }.padding(16).frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.secondary.opacity(0.075), in: RoundedRectangle(cornerRadius: 12))
    }
}

struct PlanReviewPrototype: View {
    let missions: [RedesignMissionFixture]
    /// Hidden entirely when empty. The fixture surface never dispatches.
    var activeNow: [ActiveNowItem] = []
    @State private var selected = "fixture-plan"
    @State private var showDone = false
    @State private var project = "All projects"
    private var projectMissions: [RedesignMissionFixture] {
        missions.filter { project == "All projects" || $0.project == project }
    }
    private var visible: [RedesignMissionFixture] {
        projectMissions.filter { showDone || $0.stage != "DONE" }
    }
    private var detail: RedesignMissionFixture? { visible.first { $0.id == selected } ?? visible.first }
    private var document: AttributedString {
        var result = AttributedString()
        for stage in ["NOW", "NEXT", "DONE"] {
            let group = visible.filter { $0.stage == stage }
            guard !group.isEmpty else { continue }
            var header = AttributedString(stage + "   \(group.count)\n\n")
            header.font = .system(size: 11, weight: .bold); header.foregroundColor = .secondary
            result += header
            for item in group {
                var title = AttributedString((detail?.id == item.id ? "▸  " : "   ") + item.title + "\n")
                title.font = .system(size: 15, weight: .semibold)
                title.link = URL(string: "commandem-proposal://mission/" + item.id)
                result += title
                var facts = AttributedString("     \(item.project)  ·  \(item.completed) of \(item.total) tasks  ·  \(item.gate)\n\n")
                facts.font = .system(size: 12); facts.foregroundColor = .secondary
                result += facts
            }
            result += AttributedString("\n")
        }
        return result
    }
    var body: some View {
        GeometryReader { geometry in
            VStack(alignment: .leading, spacing: 18) {
                ProposalBanner()
                HStack(alignment: .firstTextBaseline) {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Plan").font(.largeTitle.weight(.bold))
                        Text("A calm view of what matters next.").foregroundStyle(.secondary)
                    }
                    Spacer()
                    Picker("Project", selection: $project) {
                        Text("All projects").tag("All projects")
                        ForEach(Array(Set(missions.map(\.project))).sorted(), id: \.self) { Text($0).tag($0) }
                    }.labelsHidden().frame(maxWidth: 170)
                }
                HStack(spacing: 24) {
                    metric("Now", projectMissions.filter { $0.stage == "NOW" }.count)
                    metric("Next", projectMissions.filter { $0.stage == "NEXT" }.count)
                    metric("Done", projectMissions.filter { $0.stage == "DONE" }.count)
                    Spacer()
                    Button(showDone ? "Hide Done" : "Show Done") { showDone.toggle() }.buttonStyle(.borderless)
                }.padding(14).background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
                ActiveNowSection(items: activeNow, onAction: { _ in })
                if geometry.size.width > 900 {
                    HStack(alignment: .top, spacing: 20) {
                        missionDocument.frame(maxWidth: .infinity, maxHeight: .infinity)
                        detailCard.frame(width: 300)
                    }
                } else {
                    missionDocument.frame(maxHeight: .infinity)
                    detailCard
                }
            }.padding(24)
        }
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == "commandem-proposal", url.host == "mission" else { return .discarded }
            let id = String(url.path.dropFirst())
            if missions.contains(where: { $0.id == id }) { selected = id }
            return .handled
        })
    }
    private func metric(_ label: String, _ count: Int) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text("\(count)").font(.title2.weight(.semibold)).monospacedDigit()
            Text(label).font(.callout).foregroundStyle(.secondary)
        }
    }
    private var missionDocument: some View {
        ScrollView {
            Text(document).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .topLeading).padding(.vertical, 4)
        }
    }
    @ViewBuilder private var detailCard: some View {
        if let detail {
            ProposalCard(title: "Selected Mission") {
                Text(detail.title).font(.title3.weight(.semibold))
                Text(detail.project + " · " + detail.stage).font(.caption).foregroundStyle(.secondary)
                ProgressView(value: Double(detail.completed), total: Double(max(detail.total, 1)))
                Text("\(detail.completed) of \(detail.total) tasks complete").font(.caption).foregroundStyle(.secondary)
                Text(detail.note).font(.callout)
                HStack {
                    Button("Work in Chat") {}.buttonStyle(.borderedProminent)
                    Button("Launch") {}.buttonStyle(.bordered)
                }.disabled(true).help("Review prototype only")
                Text("Comments · Edit · Move · Tracker · Delete\nSecondary actions belong to the selection, not every row.")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}

struct HomeReviewPrototype: View {
    @State private var startExpanded = false
    @State private var mode = "Mission"
    @State private var preview = ""
    private let needs = [
        ("Workspace", "An approval needs your decision", "8 min", "Review"),
        ("Tools", "A run stopped on a failed check", "21 min", "Debrief"),
        ("Docs", "A chat is waiting for a direction", "43 min", "Open chat")
    ]
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                ProposalBanner()
                HStack(alignment: .firstTextBaseline) {
                    Text("Your workspace").font(.largeTitle.weight(.bold))
                    Spacer()
                    Text("3 projects · 3 working").font(.callout).foregroundStyle(.secondary)
                }
                Text("Make the next decision, then get back to work.").foregroundStyle(.secondary)
                ProposalCard(title: "Needs you   3") {
                    ForEach(needs.indices, id: \.self) { index in
                        let item = needs[index]
                        HStack(alignment: .center, spacing: 12) {
                            Image(systemName: index == 0 ? "hand.raised" : index == 1 ? "exclamationmark.circle" : "bubble.left")
                                .foregroundStyle(Color.orange).frame(width: 24)
                            VStack(alignment: .leading, spacing: 3) {
                                Text(item.1).font(.callout.weight(.semibold))
                                Text(item.0 + " · " + item.2).font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer(minLength: 8)
                            Button(item.3) { preview = "Proposal only: " + item.3 + " for " + item.0 }
                                .buttonStyle(.bordered)
                        }
                        if index < needs.count - 1 { Divider() }
                    }
                }
                HStack(spacing: 24) {
                    vital("Waiting", "1")
                    vital("Working", "3")
                    vital("Quota", "Unknown")
                    Spacer()
                    Text("Fixture omits account capacity").font(.caption).foregroundStyle(.secondary)
                }.padding(.horizontal, 4)
                ProposalCard(title: "Since you left") {
                    Text("6 runs finished  ·  4 passed outcome checks  ·  2 Unverified")
                        .font(.callout.weight(.medium))
                    Text("Outcome checks and unchecked completions remain separate. These are example receipts, not live totals.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                ProposalCard(title: "Working now") {
                    HStack {
                        Image(systemName: "circle.fill").font(.caption2).foregroundStyle(.blue)
                        Text("Workspace · 2 chats and 1 agent run").font(.callout)
                        Spacer()
                        Text("Example activity").font(.caption).foregroundStyle(.secondary)
                    }
                }
                DisclosureGroup("Start work", isExpanded: $startExpanded) {
                    VStack(alignment: .leading, spacing: 10) {
                        Picker("Kind", selection: $mode) { ForEach(["Mission", "Chat", "Operation"], id: \.self) { Text($0).tag($0) } }
                            .pickerStyle(.segmented)
                        Text("Controls are local previews. No task, approval or provider call will be created.").font(.caption).foregroundStyle(.secondary)
                    }.padding(.top, 10)
                }.padding(16).background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: 12))
                if !preview.isEmpty { Text(preview).font(.caption).foregroundStyle(.secondary) }
                Text("Activity and repository hygiene stay one click away; they do not lead the day.")
                    .font(.caption).foregroundStyle(.secondary)
            }.padding(24).frame(maxWidth: 1000, alignment: .leading).frame(maxWidth: .infinity)
        }
    }
    private func vital(_ label: String, _ value: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 5) {
            Text(value).font(.headline).monospacedDigit()
            Text(label).font(.caption).foregroundStyle(.secondary)
        }
    }
}
#endif
