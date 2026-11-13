import AppKit
import SwiftUI

// A window-level command the palette can run (open a dialog/view). Supplied by
// CommandemWindow, which owns the @State the action toggles.
struct PaletteCommand: Identifiable {
    var id: String { title }
    let title: String
    let action: () -> Void
}

// Fleet roadmap missions are decoded once when the palette opens. Keeping this
// transport type separate from the view makes the CLI contract testable and
// avoids coupling Quick Open to the full roadmap-board view model.
struct PaletteRoadmapMission: Decodable, Equatable {
    let project: String
    let index: Int
    let title: String
    let status: String
}

private struct PaletteRoadmapPayload: Decodable {
    let missions: [PaletteRoadmapMission]
    let sourceErrors: [String: String]?

    private enum CodingKeys: String, CodingKey {
        case missions, legacyMissions = "cards", sourceErrors = "source_errors"
    }
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        missions = try c.decodeIfPresent([PaletteRoadmapMission].self, forKey: .missions)
            ?? c.decodeIfPresent([PaletteRoadmapMission].self, forKey: .legacyMissions) ?? []
        sourceErrors = try c.decodeIfPresent([String: String].self, forKey: .sourceErrors)
    }
}

// CommandPaletteView is the ⌘K / ⌘P universal palette - the defining
// "command center" interaction. Type to FUZZY-rank across: app commands (open
// any view/dialog), every project + its dispatch verbs, and - when a project is
// selected - that project's files (jump-to-open in VS Code). Enter runs the top
// match, click runs any. macOS-13-friendly key handling; pure dispatch, no logic.
struct CommandPaletteView: View {
    let model: CommandemModel
    @Binding var selection: String?
    var appCommands: [PaletteCommand] = []
    var onOpenSession: ((String, String, String) -> Void)?
    var onOpenRoadmapMission: ((String, Int) -> Void)?
    var onOpenRun: ((CommandemAgentRuns.Run) -> Void)?
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlight = 0
    @State private var files: [String] = []   // selected project's git-tracked files
    @State private var convItems: [Item] = []  // conversation-search hits (? scope)
    @State private var convSearching = false
    @State private var convTask: Task<Void, Never>? = nil
    @State private var roadmapMissions: [PaletteRoadmapMission] = []
    @State private var roadmapSourceErrors: [String: String] = [:]
    @State private var queue = CommandemAgentRuns.ListState()
    private var agentRuns: [CommandemAgentRuns.Run] { queue.runs }
    @FocusState private var focused: Bool

    private struct Item: Identifiable {
        // STABLE id (unique per title) so the ForEach doesn't rebuild every
        // keystroke and scrollTo doesn't chase a vanished id.
        var id: String { title }
        let title: String
        let hint: String   // dim right-aligned category
        let run: () -> Void
    }

    // rankedProjectNames orders projects for the EMPTY-query default list
    // (C6): the surfaces that need you rise to the top -- attention first,
    // then active, then the rest, each tier alphabetical. Pure (takes the two
    // bucket sets, not the model) so the ordering is unit-tested without any
    // live state (CommandPaletteRankTests). rules.Bucket is the Go authority
    // for what "attention"/"active" mean; this only mirrors the ordering the
    // sidebar already renders.
    static func rankedProjectNames(_ names: [String],
                                   attention: Set<String>,
                                   active: Set<String>) -> [String] {
        func tier(_ n: String) -> Int {
            if attention.contains(n) { return 0 }
            if active.contains(n) { return 1 }
            return 2
        }
        return names.sorted { a, b in
            let ta = tier(a), tb = tier(b)
            if ta != tb { return ta < tb }
            return a < b
        }
    }

    static func decodeRoadmapMissions(_ data: Data) -> [PaletteRoadmapMission] {
        (try? JSONDecoder().decode(PaletteRoadmapPayload.self, from: data).missions) ?? []
    }

    static func decodeRoadmapSourceErrors(_ data: Data) -> [String: String] {
        (try? JSONDecoder().decode(PaletteRoadmapPayload.self, from: data).sourceErrors) ?? [:]
    }

    // approvalItems + appItems are the high-signal head shared by BOTH the
    // empty-query default list and the search set: a pending approval blocks
    // an agent's turn and tops rules.Urgency (review S3/C6), so it leads.
    private var approvalItems: [Item] {
        var out: [Item] = []
        for a in model.pendingApprovals.prefix(4) {
            let short = a.preview.count > 40
                ? String(a.preview.prefix(40)) + "…" : a.preview
            out.append(Item(title: "Allow \(a.tool) in \(a.project): \(short)",
                            hint: "approval") {
                CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                              id: a.id, allow: true, source: "command_palette")
                model.flash("Allowed \(a.tool) in \(a.project)")
            })
            out.append(Item(title: "Deny \(a.tool) in \(a.project): \(short)",
                            hint: "approval") {
                CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                              id: a.id, allow: false, source: "command_palette")
                model.flash("Denied \(a.tool) in \(a.project)")
            })
        }
        return out
    }
    private var appItems: [Item] {
        appCommands.map { c in Item(title: c.title, hint: "command", run: c.action) }
    }

    // projectVerbItems is the full per-project verb matrix (open/run/stop/...).
    // It is DEMOTED (C6): folded into the SEARCH set only, never the empty
    // default. On an empty query, seven verbs times N projects buried the
    // approvals + the "go to" navigation under a wall of "Snooze 24h" rows;
    // typing a project name still surfaces every verb via Fuzzy.rank.
    private func projectVerbItems(_ n: String) -> [Item] {
        [
            Item(title: "\(n) - Open in \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: n)))",
                 // The shared LOCAL badge, text-only here (a palette row is a
                 // plain title/hint pair, no icon slot): the project's
                 // configured agent is named, same wording as every other
                 // local-model surface.
                 hint: ChatAgentPrefs.agent(for: n) == "local" ? "open · local" : "open") {
                CommandemDispatch.open(commandemPath: model.commandemPath, project: n)
                model.flash("Opening \(n) in \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: n)))")
            },
            Item(title: "\(n) - Open in VS Code", hint: "open") {
                CommandemDispatch.openCode(commandemPath: model.commandemPath, project: n)
            },
            Item(title: "\(n) - Run", hint: "verb") {
                CommandemDispatch.runJob(commandemPath: model.commandemPath, project: n)
                model.flash("Started \(n)")
            },
            Item(title: "\(n) - Stop", hint: "verb") {
                CommandemDispatch.stopJob(commandemPath: model.commandemPath, project: n)
                model.flash("Stopping \(n)")
            },
            Item(title: "\(n) - Dismiss", hint: "verb") {
                CommandemDispatch.ack(commandemPath: model.commandemPath, project: n)
                model.flash("Dismissed \(n)")
            },
            Item(title: "\(n) - Snooze 24h", hint: "verb") {
                CommandemDispatch.snooze(commandemPath: model.commandemPath, project: n, duration: SnoozePrefs.defaultDuration)
                model.flash("Snoozed \(n) 24h")
            },
        ]
    }

    // defaultItems is the EMPTY-query list: approvals, app commands, then ONE
    // attention-ranked "Go to" row per project (C6). High-signal, no verb wall.
    private var defaultItems: [Item] {
        var out = approvalItems + appItems
        let names = Self.rankedProjectNames(model.projects.map(\.name),
                                            attention: model.attentionNames,
                                            active: model.activeNames)
        for n in names {
            let hint = model.attentionNames.contains(n) ? "attention"
                : (model.activeNames.contains(n) ? "active" : "project")
            out.append(Item(title: "Go to \(n)", hint: hint) { selection = n })
        }
        return out
    }

    // searchItems is the full searchable set: the shared head PLUS every
    // project's "Go to" and full verb matrix (the demoted rows stay reachable
    // by typing) PLUS the selected project's files (folded in filtered()).
    private var searchItems: [Item] {
        var out = approvalItems + appItems
        for p in model.projects.sorted(by: { $0.name < $1.name }) {
            let n = p.name
            out.append(Item(title: "Go to \(n)", hint: "project") { selection = n })
            out += projectVerbItems(n)
        }
        out += roadmapMissions.map { mission in
            Item(title: "Roadmap \(mission.project) #\(mission.index): \(mission.title)",
                 hint: "mission · \(mission.status)") {
                if let onOpenRoadmapMission {
                    onOpenRoadmapMission(mission.project, mission.index)
                } else {
                    selection = mission.project
                }
            }
        }
        out += agentRuns.map { run in
            let task = run.task.isEmpty ? run.runID : run.task
            return Item(title: "Run \(run.project): \(task)",
                        hint: "agent · \(run.phase)") {
                if let onOpenRun { onOpenRun(run) }
                else { selection = run.project }
            }
        }
        return out
    }

    // fileItems are the selected project's files as jump-to-open actions. Only
    // folded into the SEARCH set (not the default list) so they don't bury the
    // commands when the query is empty.
    private var fileItems: [Item] {
        guard let dir = selectedWorkingDir else { return [] }
        return files.map { rel in
            Item(title: "Open \(rel)", hint: "file") {
                openFileInVSCode("\(dir)/\(rel)") { model.flash($0) }
            }
        }
    }

    private var selectedWorkingDir: String? {
        guard let sel = selection else { return nil }
        return model.projects.first(where: { $0.name == sel })?.workingDir
    }

    // The `?` sigil switches the palette into Conversations scope: the rest
    // of the query full-text-searches every project's chat transcripts
    // (cross-engine, via `chatsearch`), async + debounced.
    private var conversationScope: Bool { query.hasPrefix("?") }
    private var conversationQuery: String {
        String(query.dropFirst()).trimmingCharacters(in: .whitespaces)
    }

    private var filtered: [Item] {
        if conversationScope {
            if conversationQuery.isEmpty {
                return [Item(title: "Type to search your conversations across every repo + agent",
                             hint: "chat", run: {})]
            }
            if convItems.isEmpty {
                return [Item(title: convSearching ? "Searching conversations…" : "No conversation matches",
                             hint: "chat", run: {})]
            }
            return convItems
        }
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.isEmpty { return Array(defaultItems.prefix(50)) }
        let all = searchItems + fileItems
        let byTitle = Dictionary(all.map { ($0.title, $0) }, uniquingKeysWith: { a, _ in a })
        return Fuzzy.rank(q, all.map { $0.title }, limit: 60).compactMap { byTitle[$0] }
    }

    // scheduleConversationSearch debounces the chatsearch call so it fires
    // once the user pauses typing, not on every keystroke.
    private func scheduleConversationSearch() {
        convTask?.cancel()
        guard conversationScope, !conversationQuery.isEmpty else {
            convItems = []
            convSearching = false
            return
        }
        let q = conversationQuery
        convSearching = true
        convTask = Task {
            try? await Task.sleep(nanoseconds: 250_000_000)
            if Task.isCancelled { return }
            let report = await CommandemChatsearch.fetch(commandemPath: model.commandemPath, query: q)
            if Task.isCancelled { return }
            var items: [Item] = []
            for pr in report?.results ?? [] {
                for s in pr.sessions.prefix(3) {
                    let src = s.source ?? "claude"
                    let snippet = s.matches?.first?.text ?? (s.title ?? "")
                    let proj = pr.project
                    let sid = s.session_id
                    items.append(Item(title: "[\(src)] \(proj): \(snippet)", hint: "chat") {
                        if let onOpenSession {
                            onOpenSession(proj, src, sid)
                        } else {
                            selection = proj
                            model.flash("Opened \(src) session \(sid.prefix(8))")
                        }
                    })
                }
            }
            convItems = items
            convSearching = false
        }
    }

    var body: some View {
        let list = filtered
        VStack(spacing: 0) {
            TextField("Find commands, projects, files, missions, runs, or ? conversations…", text: $query)
                .textFieldStyle(.plain)
                .font(.title3)
                .padding(14)
                .focused($focused)
                .onSubmit {
                    let idx = min(highlight, list.count - 1)
                    if list.indices.contains(idx) { runItem(list[idx]) }
                }
                .onChange(of: query) { _ in
                    highlight = 0
                    scheduleConversationSearch()
                }
            if let error = queue.error {
                Text(error).font(.caption).foregroundStyle(StatusPalette.bad).padding(8)
            }
            if let note = FleetRoadmapRead.partialMessage(roadmapSourceErrors) {
                Text(note).font(.caption).foregroundStyle(StatusPalette.warn).padding(8)
            }
            Divider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, it in
                            Button { runItem(it) } label: {
                                HStack {
                                    Text(it.title).lineLimit(1).truncationMode(.middle)
                                    Spacer()
                                    Text(it.hint).font(.caption2).foregroundStyle(.tertiary)
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, 14)
                                .padding(.vertical, 7)
                                .background(i == highlight
                                    ? Color.accentColor.opacity(0.15)
                                    : Color.clear)
                                .cornerRadius(Radius.sm)
                            }
                            .buttonStyle(.plain)
                            .id(it.id)
                        }
                        if list.isEmpty {
                            Text("No matches")
                                .foregroundStyle(.secondary)
                                .padding(20)
                        }
                    }
                }
                .frame(maxHeight: 360)  // bounded-scroller: results capped at 50/60 cheap rows, own dialog host
                .onChange(of: highlight) { idx in
                    if idx >= 0, idx < list.count {
                        withAnimation(Motion.animation(.default)) { proxy.scrollTo(list[idx].id) }
                    }
                }
            }
            Divider()
            HStack {
                Text("↑↓ navigate · ↩ open · ? conversations · esc close")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(Space.sm)
        }
        .frame(width: 560)
        // Snapshot determinism: requesting TextField focus under the harness
        // is a race -- whether first-responder status (and the caret /
        // focused placeholder appearance) engages before the off-screen
        // cacheDisplay varies run to run, which made 04-command-palette.png
        // the one unstable render of the set. Skip the focus request in the
        // harness only; runtime behavior is unchanged.
        .onAppear {
            if !isSnapshotting { focused = true }
            loadFiles()
        }
        .task {
            if !isSnapshotting { await loadFleetObjects() }
        }
        .background(PaletteKeyHandler(
            onUp: { highlight = max(0, highlight - 1) },
            onDown: { highlight = list.isEmpty ? 0 : min(list.count - 1, highlight + 1) }
        ))
    }

    // runItem dismisses FIRST, then runs on the next tick -- so a command that
    // opens another sheet doesn't collide with the palette's own sheet.
    private func runItem(_ it: Item) {
        dismiss()
        DispatchQueue.main.async { it.run() }
    }

    // loadFiles pulls the selected project's git-tracked files off the main
    // thread (for fuzzy file-open); no-op when nothing is selected.
    private func loadFiles() {
        guard let dir = selectedWorkingDir else { return }
        DispatchQueue.global(qos: .userInitiated).async {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/git")
            p.arguments = ["-C", dir, "ls-files"]
            let out = Pipe()
            p.standardOutput = out
            p.standardError = FileHandle.nullDevice
            guard (try? p.run()) != nil else { return }
            let data = out.fileHandleForReading.readDataToEndOfFile()
            p.waitUntilExit()
            let list = String(data: data, encoding: .utf8)?
                .split(separator: "\n").map(String.init) ?? []
            DispatchQueue.main.async { files = Array(list.prefix(5000)) }
        }
    }

    // The board and run queue are fleet-wide and relatively slow compared with
    // filtering in memory, so fetch each once per palette presentation. They
    // retain their last successful queue on failure and disclose the reason;
    // ordinary commands and project/file search still work when unavailable.
    private func loadFleetObjects() async {
        async let board = FleetRoadmapRead.capture(commandemPath: model.commandemPath, board: true)
        async let runs = CommandemAgentRuns.list(commandemPath: model.commandemPath)
        let (boardResult, loadedRuns) = await (board, runs)
        if boardResult.ok, let data = boardResult.output.data(using: .utf8) {
            roadmapMissions = Self.decodeRoadmapMissions(data)
            roadmapSourceErrors = Self.decodeRoadmapSourceErrors(data)
        }
        queue.apply(loadedRuns)
    }
}

// PaletteKeyHandler routes ↑/↓ to the highlight (macOS 13 has no .onKeyPress).
private struct PaletteKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.onUp = onUp
        v.onDown = onDown
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.onUp = onUp
        v.onDown = onDown
    }

    final class KeyView: NSView {
        var onUp: (() -> Void)?
        var onDown: (() -> Void)?
        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            default: super.keyDown(with: event)
            }
        }
    }
}
