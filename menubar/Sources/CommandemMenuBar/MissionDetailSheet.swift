import SwiftUI
import AppKit

/// The PHASE DETAIL sheet (owner: "being able to double click on a roadmap
/// item to view a more detailed mission").
///
/// The mission LIST has to stay scannable at ~190 missions, so it truncates hard:
/// a 280-char title slice, a clipped note, a task COUNT, a comment COUNT. This
/// is where the untruncated content lives -- full title and note, every task
/// with its real state, and the whole comment thread. One document, for the
/// same reason as every other scrolled region on this surface.
struct MissionDetailSheet: View {
    let mission: RoadmapMission
    let index: Int
    let campaigns: [RoadmapCampaign]
    var project: String = ""
    var commandemPath: String? = nil
    var localCommentCount: Int = 0
    var onOpenLocalComments: () -> Void = {}
    var onWorkOnIt: () -> Void
    /// Opens the launch card (nil hides the action, e.g. in the snapshot harness).
    var onLaunch: (() -> Void)? = nil
    var onClose: () -> Void

    // The design BODY is fetched here, for this one mission, when the sheet
    // opens (`roadmap <project> --design N --json`): the roadmap list never
    // carries bodies (mission 488 audit: ~500 missions x 48 KB per tab open).
    // Assigned only on change; rendered inside the document below.
    @State private var design: RoadmapDesignPayload.Info? = nil
    // Optimistic per-task state after a click-to-cycle (owner, 2026-10-06:
    // task rows had no click handling at all). Keyed by task index; applied
    // over `mission.tasks` in missionWithDesign so the sheet reflects the
    // click immediately rather than waiting on a full roadmap re-fetch. The
    // CLI call is the actual source of truth -- this mirrors exactly what
    // `--cycle-task` just set (pending -> done -> ask -> skip -> pending,
    // cmd/commandem/roadmap.go), not a guess independent of it.
    @State private var taskOverrides: [Int: RoadmapTask] = [:]
    // The CALLER's missions array is stale until its own next refresh; this
    // tells it a mutation happened so it can invalidate/reload when the
    // sheet closes, without the sheet needing the caller's full state.
    var onTasksChanged: () -> Void = {}
    /// 0-based task a chat link named: highlighted and scrolled into view.
    var highlightTask: Int? = nil
    /// The sheet is a fixed size; the Mission window lets the window decide.
    var fixedSize: Bool = true

    private var missionWithDesign: RoadmapMission {
        var p = mission
        if let d = design {
            p.design_body = d.design_body
            p.design_truncated = d.design_truncated
            if let st = d.design_status { p.design_status = st }
            if let path = d.design_resolved, !path.isEmpty { p.design_resolved = path }
        }
        if !taskOverrides.isEmpty, var tasks = p.tasks {
            for (ti, override) in taskOverrides where tasks.indices.contains(ti) {
                tasks[ti] = override
            }
            p.tasks = tasks
        }
        return p
    }

    static func nextTaskState(_ current: RoadmapTask) -> RoadmapTask {
        var t = current
        switch current.effectiveState {
        case "pending": t.done = true; t.state = nil
        case "done": t.done = false; t.state = "ask"
        case "ask": t.done = false; t.state = "skip"
        default: t.done = false; t.state = nil
        }
        return t
    }

    private func cycleTask(_ ti: Int) {
        guard let tasks = mission.tasks, tasks.indices.contains(ti) else { return }
        let current = taskOverrides[ti] ?? tasks[ti]
        taskOverrides[ti] = Self.nextTaskState(current)
        Task {
            _ = await CommandemExec.capture(
                commandemPath: commandemPath,
                ["roadmap", project, "--set", "\(index + 1)", "--cycle-task", "\(ti + 1)"])
            onTasksChanged()
        }
    }

    private func handleLink(_ url: URL) -> Bool {
        guard url.scheme == "commandem", url.host == "task" else { return false }
        let parts = url.pathComponents.filter { $0 != "/" }
        guard parts.count == 2, Int(parts[0]) == index, let ti = Int(parts[1]) else { return true }
        cycleTask(ti)
        return true
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Mission detail").font(.headline)
                Spacer()
                Button(action: onOpenLocalComments) {
                    Label(localCommentCount == 0 ? "Comment" : "Comments \(localCommentCount)",
                          systemImage: ConversationLanguage.commentsIcon)
                }
                .buttonStyle(.borderless)
                .help("Open durable local comments; no agent or tracker write")
                // Named with the mission title (not just "Comment"/"Work on it")
                // so VoiceOver reads two unambiguous actions even out of the
                // visual context of this toolbar -- this sheet pairs a comment
                // affordance directly beside a Chat-dispatch button, exactly the
                // icon/action confusion Mission 608 Task 4 exists to prevent.
                .accessibilityLabel(ConversationLanguage.commentsAccessibilityLabel(
                    count: localCommentCount, target: mission.title))
                .accessibilityIdentifier("mission-detail.comment")
                Button(action: onWorkOnIt) {
                    Label("Work on it in chat", systemImage: ConversationLanguage.workInChatIcon)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("\(ConversationLanguage.workInChat): \(mission.title)")
                .accessibilityIdentifier("mission-detail.work-in-chat")
                .help(MissionChatDraft.note)
                if let onLaunch {
                    Button(action: onLaunch) {
                        Label("Launch\u{2026}", systemImage: "paperplane")
                    }
                    .buttonStyle(.borderless)
                    .help("Review what a launch would be bound by before anything starts")
                    .accessibilityLabel("Launch: \(mission.title)")
                    .accessibilityIdentifier("mission-detail.launch")
                }
                Button("Done", action: onClose)
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 16)
            .padding(.top, 14)
            .padding(.bottom, 8)

            Divider()

            DecoratedDocView(
                text: RoadmapView.missionDetailDoc(missionWithDesign, index: index, campaigns: campaigns,
                                                   highlightTask: highlightTask),
                onLink: handleLink)
        }
        .frame(width: fixedSize ? 620 : nil, height: fixedSize ? 560 : nil)
        .task(id: index) {
            // Reset first: a sheet re-pointed at a mission WITHOUT a design must
            // not keep the previous mission's body (the guard below returns early).
            if design != nil { design = nil }
            if !taskOverrides.isEmpty { taskOverrides = [:] }
            guard !project.isEmpty, let path = mission.design_resolved, !path.isEmpty else { return }
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                                                ["roadmap", project, "--design", "\(index + 1)", "--json"])
            guard r.ok, let data = r.output.data(using: .utf8),
                  let payload = try? JSONDecoder().decode(RoadmapDesignPayload.self, from: data) else { return }
            if payload.design.design_body != design?.design_body { design = payload.design }
        }
    }
}
