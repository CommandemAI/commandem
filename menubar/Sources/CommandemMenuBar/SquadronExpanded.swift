import Foundation
import Observation

// The expanded squadron view's model (owner decision 2026-11-26). Everything
// here is pure or off-main: Go gathers the workspace facts (`squadron show
// --json` carries a `workspace` object per member), the app decodes them,
// and views render. Nothing here shells out from a render path.

/// How a watch tile updates. `live` streams like the main chat. `throttled`
/// shows a capped tail refreshed at most every `throttleInterval` seconds with
/// no per-token updates. A tile that is hidden or offscreen updates nothing.
enum SquadronTileRenderMode: Equatable { case live, throttled }

/// Watch-mode geometry. One named cap and a grid that works for any N, so
/// raising the cap later is a one-line change.
///
/// What 9+ tiles would need (not built): only the focused tile `live` and the
/// rest `throttled` (see `renderModes`), tiles outside the scroll viewport or
/// in a hidden tab dropping their observation entirely, a shared tail cache so
/// a throttled tile never re-reads `chat.messages`, and a soak run to measure
/// per-tile cost first. At the default cap of 4 every tile is live.
enum SquadronWatchLayout {
    /// The most chats watched at once. Raise this one constant to grow the grid.
    static let maxTiles = 4
    /// Up to this many tiles all stream live; beyond it only the focused one does.
    static let liveLimit = 4
    static let minTileWidth: CGFloat = 320
    /// Throttled tiles refresh no faster than this.
    static let throttleInterval: TimeInterval = 3

    static func capped<T>(_ items: [T]) -> [T] { Array(items.prefix(maxTiles)) }

    /// ceil(sqrt(N)) columns, bounded by what the width fits (at least one).
    static func columns(count: Int, width: CGFloat) -> Int {
        guard count > 0 else { return 1 }
        let ideal = Int(Double(count).squareRoot().rounded(.up))
        let fits = max(1, Int((width / minTileWidth).rounded(.down)))
        return max(1, min(ideal, fits, count))
    }

    static func rows(count: Int, columns: Int) -> Int {
        columns > 0 ? (count + columns - 1) / columns : 0
    }

    static func renderModes(count: Int, focused: Int?) -> [SquadronTileRenderMode] {
        (0..<count).map { i in count <= liveLimit || i == focused ? .live : .throttled }
    }
}

/// The chat state a card shows.
enum SquadronChatState: String, Equatable {
    case busy, waitingOnYou, idle, failed, notOpen

    var label: String {
        switch self {
        case .busy: return "Busy"
        case .waitingOnYou: return "Waiting on you"
        case .idle: return "Idle"
        case .failed: return "Failed"
        case .notOpen: return "Not open in this app"
        }
    }

    static func from(busy: Bool, hasPendingApproval: Bool, lastError: String?) -> SquadronChatState {
        if hasPendingApproval { return .waitingOnYou }
        if busy { return .busy }
        if let e = lastError, !e.isEmpty { return .failed }
        return .idle
    }
}

/// The last few lines of a chat, capped so a card never lays out a transcript.
enum SquadronChatTail {
    static let maxLines = 4
    static let maxLineChars = 160

    static func lines(from messages: [(role: String, text: String)]) -> [String] {
        var out: [String] = []
        for m in messages.reversed() where m.role == "assistant" || m.role == "user" {
            let flat = m.text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty }
            for line in flat.reversed() {
                let clipped = line.count > maxLineChars ? String(line.prefix(maxLineChars - 1)) + "\u{2026}" : line
                out.append((m.role == "user" ? "You: " : "") + clipped)
                if out.count == maxLines { return out.reversed() }
            }
        }
        return out.reversed()
    }
}

/// What a card button does, as data, so tests assert the dispatch.
enum SquadronMemberAction: Equatable {
    case openChat(address: String)
    case openWorkspace(path: String)
    case sendNote(project: String, address: String, text: String)

    /// The CLI argv a Send note runs (the existing announce path).
    var announceArguments: [String]? {
        guard case .sendNote(let project, let address, let text) = self else { return nil }
        return ["announce", "--to", address, "--yes", "--", project, text]
    }
}

struct SquadronMemberCard: Equatable, Identifiable {
    var id: String
    var name: String
    var role: String
    var agentLine: String
    var task: String
    var statusWord: String
    var workspaceLines: [String]
    var buildLine: String?
    var chatAddress: String?
    var workspaceDir: String?

    static func make(member m: SquadronMemberJSON, profile: AgentProfileRow?, now: Date) -> SquadronMemberCard {
        let name = profile?.name ?? m.id
        let agent = [m.agent, m.model].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " \u{00B7} ")
        var lines: [String] = []
        var build: String?
        if let w = m.workspace {
            if let reason = w.reason, !reason.isEmpty {
                lines.append("Workspace: " + reason)
            } else {
                lines.append("Folder: " + (w.dir ?? "unknown"))
                var git = "Branch " + (w.branch ?? "unknown")
                git += ", \(w.ahead ?? 0) ahead, \(w.behind ?? 0) behind main"
                let dirty = w.dirty_count ?? 0
                git += dirty == 0 ? ", clean" : ", \(dirty) uncommitted file\(dirty == 1 ? "" : "s")"
                lines.append(git)
                if let c = w.last_commit, !c.subject.isEmpty {
                    let age = ProjectDashboardPresentation.age(c.at, now: now).map { ", " + $0 } ?? ""
                    lines.append("Last commit: " + clip(c.subject, 72) + age)
                }
                if let b = w.build, b.running {
                    build = "Build running" + (b.label.map { ": " + $0 } ?? "")
                } else {
                    build = "No build running"
                }
            }
        } else if let dir = m.workbench_dir, !dir.isEmpty {
            lines.append("Folder: " + dir)
        }
        return SquadronMemberCard(
            id: m.id, name: name, role: m.role ?? "", agentLine: agent,
            task: (m.task?.isEmpty == false ? m.task! : "No task reported"),
            statusWord: BridgeDoc.memberStatusWord(m), workspaceLines: lines, buildLine: build,
            chatAddress: [m.chat_address, m.session_id].compactMap { $0 }.first { !$0.isEmpty },
            workspaceDir: m.workbench_dir.flatMap { $0.isEmpty ? nil : $0 })
    }

    /// Open chat and Send note need an address; Open workspace needs a folder.
    func actions(project: String, noteText: String = "") -> [SquadronMemberAction] {
        var a: [SquadronMemberAction] = []
        if let c = chatAddress { a.append(.openChat(address: c)) }
        if let d = workspaceDir { a.append(.openWorkspace(path: d)) }
        if let c = chatAddress { a.append(.sendNote(project: project, address: c, text: noteText)) }
        return a
    }

    private static func clip(_ s: String, _ n: Int) -> String {
        s.count > n ? String(s.prefix(n - 1)) + "\u{2026}" : s
    }
}

/// The strip on top: progress, current tasks and this squadron's open escalations.
struct SquadronStrip: Equatable {
    var progress: String
    var currentTasks: [String]
    var escalations: [String]

    static let maxTasks = 4
    static let maxEscalations = 3

    static func make(_ sq: SquadronJSON, escalations: [AdmiralEscalation]) -> SquadronStrip {
        let live = sq.members.filter { $0.dismissed != true }
        let done = live.filter { $0.statusVocab == .done }.count
        var progress = "\(done) of \(live.count) members done"
        if !sq.planned_tasks.isEmpty {
            let tasksDone = sq.planned_tasks.filter { $0.boardState == .done }.count
            progress += ", \(tasksDone) of \(sq.planned_tasks.count) planned tasks done"
        }
        let tasks = live.filter { $0.statusVocab != .done && $0.statusVocab != .stopped }
            .compactMap { m in m.task.flatMap { $0.isEmpty ? nil : "\(m.id): \($0)" } }
        let mine = escalations.filter { $0.sourceRef.contains(sq.id) || $0.subject.contains(sq.id) }
        return SquadronStrip(
            progress: progress,
            currentTasks: Array(tasks.prefix(maxTasks)),
            escalations: mine.prefix(maxEscalations).map { "L\($0.level) \($0.subject)" }
                + (mine.count > maxEscalations ? ["+\(mine.count - maxEscalations) more"] : []))
    }
}

/// Polls `squadron show` and `admiral status` off the main thread on the same
/// cadence as the squadron refresh. The runner is injected so tests prove the
/// work leaves the main thread.
@MainActor @Observable
final class SquadronExpandedPoller {
    private(set) var detail: SquadronJSON?
    private(set) var escalations: [AdmiralEscalation] = []
    private(set) var error: String?
    @ObservationIgnored private var loop: Task<Void, Never>?
    @ObservationIgnored private let runner: SquadronCLIRunner
    @ObservationIgnored private let project: String
    @ObservationIgnored private let squadronID: String
    @ObservationIgnored private let interval: Duration

    init(project: String, squadronID: String, interval: Duration = .seconds(60), runner: @escaping SquadronCLIRunner) {
        self.project = project; self.squadronID = squadronID; self.interval = interval; self.runner = runner
    }

    struct Fetched: Sendable {
        var detail: SquadronJSON?
        var escalations: [AdmiralEscalation]
        var error: String?
    }

    nonisolated static func fetch(runner: SquadronCLIRunner, project: String, id: String) async -> Fetched {
        async let show = runner(["squadron", "show", project, id, "--json"])
        async let admiral = runner(["admiral", "status", "--json"])
        let s = await show, a = await admiral
        let detail = s.ok ? SquadronStore.decodeDetail(s.output, project: project, id: id, includeClosed: true) : nil
        var esc: [AdmiralEscalation] = []
        if case .ok(let status) = AdmiralStatusResult.decode(ok: a.ok, output: a.output, stderr: a.stderr, exitCode: a.exitCode) {
            esc = status.escalations
        }
        return Fetched(detail: detail, escalations: esc,
                       error: detail == nil ? (s.ok ? "The squadron could not be read." : s.combined) : nil)
    }

    func refresh() async {
        let f = await Self.fetch(runner: runner, project: project, id: squadronID)
        guard !Task.isCancelled else { return }
        if let d = f.detail, d != detail { detail = d }
        if f.escalations != escalations { escalations = f.escalations }
        error = f.error
    }

    func start() {
        guard loop == nil else { return }
        loop = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.refresh()
                do { try await Task.sleep(for: self.interval) } catch { return }
            }
        }
    }

    func stop() { loop?.cancel(); loop = nil }
}

extension SquadronJSON {
    /// The starting point for the expanded view, from what the Bridge already
    /// holds. The poller replaces it with the full `squadron show --json`.
    init(seedFrom s: BridgeSquadron) {
        self.init(id: s.id)
        title = s.title; project = s.project; coordinator = s.coordinator
        members = s.members.map(\.member); planned_tasks = s.plannedTasks
    }

    init(id: String) {
        self = (try? JSONDecoder().decode(SquadronJSON.self, from: Data("{\"id\":\"\(id)\"}".utf8)))
            ?? { fatalError("unreachable: minimal squadron JSON") }()
    }
}
