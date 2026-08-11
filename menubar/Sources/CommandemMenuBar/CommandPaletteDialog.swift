import AppKit
import SwiftUI

// A window-level command the palette can run (open a dialog/view). Supplied by
// CommandemWindow, which owns the @State the action toggles.
struct PaletteCommand: Identifiable {
    var id: String { title }
    let title: String
    let action: () -> Void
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
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlight = 0
    @State private var files: [String] = []   // selected project's git-tracked files
    @State private var convItems: [Item] = []  // conversation-search hits (? scope)
    @State private var convSearching = false
    @State private var convTask: Task<Void, Never>? = nil
    @FocusState private var focused: Bool

    private struct Item: Identifiable {
        // STABLE id (unique per title) so the ForEach doesn't rebuild every
        // keystroke and scrollTo doesn't chase a vanished id.
        var id: String { title }
        let title: String
        let hint: String   // dim right-aligned category
        let run: () -> Void
    }

    // baseItems are always searchable + shown by default: pending approvals
    // first (review S3/C6: a pending approval blocks an agent's turn and
    // tops rules.Urgency, yet the palette listed "Snooze 24h" and no
    // approvals), then app commands, then each project's go/verbs.
    private var baseItems: [Item] {
        var out: [Item] = []
        for a in model.pendingApprovals.prefix(4) {
            let short = a.preview.count > 40
                ? String(a.preview.prefix(40)) + "…" : a.preview
            out.append(Item(title: "Allow \(a.tool) in \(a.project): \(short)",
                            hint: "approval") {
                CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                              id: a.id, allow: true)
                model.flash("Allowed \(a.tool) in \(a.project)")
            })
            out.append(Item(title: "Deny \(a.tool) in \(a.project): \(short)",
                            hint: "approval") {
                CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                              id: a.id, allow: false)
                model.flash("Denied \(a.tool) in \(a.project)")
            })
        }
        out += appCommands.map { c in Item(title: c.title, hint: "command", run: c.action) }
        for p in model.projects.sorted(by: { $0.name < $1.name }) {
            let n = p.name
            out.append(Item(title: "Go to \(n)", hint: "project") { selection = n })
            out.append(Item(title: "\(n) - Open in claude", hint: "open") {
                CommandemDispatch.open(commandemPath: model.commandemPath, project: n)
                model.flash("Opening \(n) in claude")
            })
            out.append(Item(title: "\(n) - Open in VS Code", hint: "open") {
                CommandemDispatch.openCode(commandemPath: model.commandemPath, project: n)
            })
            out.append(Item(title: "\(n) - Run", hint: "verb") {
                CommandemDispatch.runJob(commandemPath: model.commandemPath, project: n)
                model.flash("Started \(n)")
            })
            out.append(Item(title: "\(n) - Stop", hint: "verb") {
                CommandemDispatch.stopJob(commandemPath: model.commandemPath, project: n)
                model.flash("Stopping \(n)")
            })
            out.append(Item(title: "\(n) - Dismiss", hint: "verb") {
                CommandemDispatch.ack(commandemPath: model.commandemPath, project: n)
                model.flash("Dismissed \(n)")
            })
            out.append(Item(title: "\(n) - Snooze 24h", hint: "verb") {
                CommandemDispatch.snooze(commandemPath: model.commandemPath, project: n, duration: "24h")
                model.flash("Snoozed \(n) 24h")
            })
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
        if q.isEmpty { return Array(baseItems.prefix(50)) }
        let all = baseItems + fileItems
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
                        selection = proj
                        model.flash("In \(src) session \(sid.prefix(8)) — open History to view")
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
            TextField("Run a command, jump to a project/file, or ? to search conversations…", text: $query)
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
                Text("↑↓ navigate · ↩ run · ? conversations · esc close")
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
