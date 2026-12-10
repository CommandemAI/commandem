import AppKit
import SwiftUI

// Mission window (owner idea 2026-12-10, Mission m-ac920c5c). Clicking an
// internal Mission or task link in chat opens that Mission in its own window,
// so it works from a popped-out window too (the old route switched the main
// window to the Roadmap tab, invisible from a popped-out Admiral). One window
// per Mission; a second click brings it front (and moves the task highlight).
// The window shows the existing Mission dossier (MissionDetailSheet) for one
// Mission. Commit, branch and lane link behavior is unchanged.

/// What a Mission or task link asks for. Pure, so routing is testable.
struct MissionWindowRequest: Equatable {
    var project: String
    /// Durable id ("m-..."), when the link carried one.
    var missionID: String?
    /// 1-based position, when the link carried one.
    var mission: Int?
    /// 1-based task number inside the Mission.
    var task: Int?

    /// One window per Mission.
    var key: String { "\(project)|\(missionID ?? "#\(mission ?? 0)")" }

    /// A Mission or task ref. Campaign refs and empty refs are not Mission windows.
    static func from(ref: TranscriptDoc.RoadmapRef, project: String) -> MissionWindowRequest? {
        guard !project.isEmpty, ref.campaign == nil else { return nil }
        if let id = ref.missionID, !id.isEmpty {
            return MissionWindowRequest(project: project, missionID: id, mission: nil, task: ref.task)
        }
        guard let n = ref.mission, n >= 1 else { return nil }
        return MissionWindowRequest(project: project, missionID: nil, mission: n, task: ref.task)
    }

    /// commandem://roadmap/<project>/<m-id|n>. A project-only link is not one.
    static func from(url: URL) -> MissionWindowRequest? {
        guard url.scheme == "commandem", url.host == "roadmap" else { return nil }
        let parts = Array(url.pathComponents.dropFirst())
        guard parts.count >= 2, let project = parts.first, !project.isEmpty else { return nil }
        let token = parts[1]
        if token.hasPrefix("m-") { return from(ref: TranscriptDoc.RoadmapRef(missionID: token), project: project) }
        if let n = Int(token), n >= 1 { return from(ref: TranscriptDoc.RoadmapRef(mission: n), project: project) }
        return nil
    }
}

enum MissionWindowRouting {
    /// True when the ref opened a Mission window; false means the caller keeps
    /// its old behavior (campaign refs).
    @MainActor @discardableResult
    static func open(ref: TranscriptDoc.RoadmapRef, project: String, model: CommandemModel,
                     controller: MissionWindowController = .shared) -> Bool {
        guard let request = MissionWindowRequest.from(ref: ref, project: project) else { return false }
        controller.open(request, model: model)
        return true
    }
}

/// The state one Mission window renders; the controller updates `task` when
/// the same Mission is opened again from a task link.
@MainActor
final class MissionWindowState: ObservableObject {
    let request: MissionWindowRequest
    @Published var task: Int?
    init(_ request: MissionWindowRequest) { self.request = request; self.task = request.task }
}

@MainActor
final class MissionWindowController {
    static let shared = MissionWindowController()
    static let frameKey = "commandem.missionwindow.frame"

    private let defaults: UserDefaults
    private let show: (NSWindow) -> Void
    private var windows: [String: NSWindow] = [:]
    private var states: [String: MissionWindowState] = [:]
    private var observers: [String: NSObjectProtocol] = [:]

    var openCount: Int { windows.count }

    init(defaults: UserDefaults = TestPrefsOverride.defaults,
         show: @escaping (NSWindow) -> Void = { $0.requestFocus(.makeKeyAndOrderFront, because: "missionwindow.show") }) {
        self.defaults = defaults
        self.show = show
    }

    func requestedTask(for request: MissionWindowRequest) -> Int? { states[request.key]?.task }

    /// Opens the Mission's window, or brings the open one front.
    @discardableResult
    func open(_ request: MissionWindowRequest, model: CommandemModel,
              preview: RoadmapPreview? = nil) -> NSWindow? {
        let key = request.key
        if let existing = windows[key] {
            if let task = request.task { states[key]?.task = task }
            show(existing)
            return existing
        }
        let state = MissionWindowState(request)
        let content = PopOutThemed(content: MissionWindowView(state: state, model: model, preview: preview,
                                                              close: { [weak self] in self?.windows[key]?.close() }))
        let window = NSWindow(contentViewController: NSHostingController(rootView: content))
        window.title = "Mission"
        window.styleMask = [.titled, .closable, .miniaturizable, .resizable]
        window.isReleasedWhenClosed = false
        window.setContentSize(NSSize(width: 620, height: 640))
        if let saved = defaults.string(forKey: Self.frameKey) {
            let frame = NSRectFromString(saved)
            if frame.width >= 320, frame.height >= 240 { window.setFrame(frame, display: false) }
        } else {
            window.center()
        }
        windows[key] = window
        states[key] = state
        observers[key] = NotificationCenter.default.addObserver(
            forName: NSWindow.willCloseNotification, object: window, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.willClose(key) }
        }
        show(window)
        return window
    }

    func closeAll() { for w in Array(windows.values) { w.close() } }

    private func willClose(_ key: String) {
        let window = windows[key]
        if let window { defaults.set(NSStringFromRect(window.frame), forKey: Self.frameKey) }
        if let o = observers.removeValue(forKey: key) { NotificationCenter.default.removeObserver(o) }
        windows[key] = nil
        states[key] = nil
        window?.contentViewController = nil
    }
}

/// The window's content: loads the project's roadmap once, finds the Mission
/// and shows the same dossier the Roadmap's detail sheet shows.
struct MissionWindowView: View {
    @ObservedObject var state: MissionWindowState
    let model: CommandemModel
    var preview: RoadmapPreview? = nil
    let close: () -> Void

    @State private var payload: RoadmapPayload?
    @State private var previewLoaded = false
    @State private var failure: String?

    private var missions: [RoadmapMission] { preview?.missions ?? payload?.missions ?? [] }
    private var campaigns: [RoadmapCampaign] { preview?.campaigns ?? payload?.campaigns ?? [] }

    private var resolved: (mission: RoadmapMission, index: Int)? {
        let r = state.request
        if let id = r.missionID, let i = missions.firstIndex(where: { $0.stableID == id }) { return (missions[i], i) }
        if let n = r.mission, n >= 1, n <= missions.count { return (missions[n - 1], n - 1) }
        return nil
    }

    var body: some View {
        Group {
            if let hit = resolved {
                MissionDetailSheet(
                    mission: hit.mission, index: hit.index, campaigns: campaigns,
                    project: state.request.project, commandemPath: model.commandemPath,
                    onOpenLocalComments: { model.navigate(to: state.request.project, reason: "opened Mission comments") },
                    onWorkOnIt: {
                        let text = RoadmapView.missionPrompt(project: state.request.project, mission: hit.mission, index: hit.index)
                        ChatRegistry.shared.viewState(for: state.request.project).tab = .chat
                        MissionChatDraft.stage(text, project: state.request.project, commandemPath: model.commandemPath)
                        model.flash("Drafted in \(state.request.project) chat. Review and send.")
                    },
                    onClose: close,
                    onTasksChanged: { Task { await load() } },
                    highlightTask: state.task.map { $0 - 1 },
                    fixedSize: false)
            } else if let failure {
                Text(failure).font(.callout).foregroundStyle(.secondary).padding(24)
            } else if payload == nil && preview == nil {
                ProgressView().controlSize(.small).padding(24)
            } else {
                Text("This Mission is not in \(state.request.project)'s roadmap.")
                    .font(.callout).foregroundStyle(.secondary).padding(24)
            }
        }
        .frame(minWidth: 420, maxWidth: .infinity, minHeight: 320, maxHeight: .infinity)
        .accessibilityIdentifier("mission-window")
        .task { await load() }
    }

    private func load() async {
        guard preview == nil else { return }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["roadmap", state.request.project, "--json"])
        guard r.ok else { failure = "Could not read the roadmap for \(state.request.project)."; return }
        do { payload = try RoadmapPayload.decodeCLIOutput(r.output); failure = nil }
        catch { failure = "Could not read the roadmap for \(state.request.project)." }
    }
}
