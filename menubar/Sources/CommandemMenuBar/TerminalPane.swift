import AppKit
import SwiftTerm
import SwiftUI

// CommandemTerminal embeds a REAL interactive terminal -- SwiftTerm's
// LocalProcessTerminalView, a PTY running the user's $SHELL in the project
// working dir. Unlike the quick-command runner (CommandemShell) it runs
// vim/htop/claude, keeps `cd` state, does line editing, and renders ANSI
// colors. It honors commandem's theme: background/foreground follow the
// appearance mode, caret + selection follow the accent, the font follows the
// chat font-size pref, and a color-blind-safe ANSI palette rides the same
// `commandem.colorBlindSafe` toggle the rest of the app uses.

// 8-bit RGB (0-255) -> SwiftTerm.Color (0-65535). 257 == 65535/255.
private func stColor(_ r: Int, _ g: Int, _ b: Int) -> SwiftTerm.Color {
    SwiftTerm.Color(red: UInt16(r * 257), green: UInt16(g * 257), blue: UInt16(b * 257))
}

// NSColor -> SwiftTerm.Color, for an imported theme's ANSI hex colors.
private func stColor(_ ns: NSColor) -> SwiftTerm.Color {
    let c = ns.usingColorSpace(.sRGB) ?? ns
    return stColor(Int((c.redComponent * 255).rounded()),
                   Int((c.greenComponent * 255).rounded()),
                   Int((c.blueComponent * 255).rounded()))
}

// ansiPalette returns the 16 ANSI colors. The CB-safe variant swaps the
// red/green pair -- the red-green-confusion problem in test/diff/`ls` output
// -- for the Okabe-Ito vermilion / bluish-green, which stay distinguishable
// across the common CVD types; the other 14 are a standard Tango-ish set.
private func ansiPalette(cbSafe: Bool) -> [SwiftTerm.Color] {
    let red    = cbSafe ? stColor(213, 94, 0)   : stColor(204, 0, 0)
    let green  = cbSafe ? stColor(0, 158, 115)  : stColor(78, 154, 6)
    let bRed   = cbSafe ? stColor(230, 159, 0)  : stColor(239, 41, 41)
    let bGreen = cbSafe ? stColor(86, 180, 233) : stColor(138, 226, 52)
    return [
        stColor(46, 52, 54),    red,   green, stColor(196, 160, 0),
        stColor(52, 101, 164),  stColor(117, 80, 123), stColor(6, 152, 154), stColor(211, 215, 207),
        stColor(85, 87, 83),    bRed,  bGreen, stColor(252, 233, 79),
        stColor(114, 159, 207), stColor(173, 127, 168), stColor(52, 226, 226), stColor(238, 238, 236),
    ]
}

// TerminalRegistry is the app-lifetime owner of live terminal sessions, so a
// PTY survives project switches (mirrors ChatRegistry). A project can hold
// MULTIPLE sessions (run a server in one, a shell in another). The registry
// owns the LocalProcessTerminalView NSViews; the SwiftUI layer borrows + re-
// parents them. Theming stays in CommandemTerminal -- the registry owns only
// process lifecycle, so switching away and back returns the SAME live shells
// (scrollback, running program, cwd intact) instead of fresh ones.
final class TerminalRegistry {
    static let shared = TerminalRegistry()
    private init() {}
    #if DEBUG
    // Owned finite fake children must not leave stale sessions in shared state.
    static func isolatedForTesting() -> TerminalRegistry { TerminalRegistry() }
    #endif

    private struct Session {
        let id: Int
        let view: LocalProcessTerminalView
        var holderID: String?
    }
    private var store: [String: [Session]] = [:]
    private var nextID: [String: Int] = [:]
    private var selectedByProject: [String: Int] = [:]

    // Read-only: the ordered session ids for a project (no creation, safe to
    // call during a SwiftUI body).
    func ids(for project: String) -> [Int] { (store[project] ?? []).map(\.id) }

    // The currently-selected session id (persists across switches), or nil.
    func selectedSession(for project: String) -> Int? { selectedByProject[project] }
    func select(_ id: Int, for project: String) { selectedByProject[project] = id }

    // Create + spawn a new session; returns its id. Spawning is the legitimate
    // side effect (called from a button action / onAppear, not a body).
    @discardableResult
    func newSession(for project: String, workingDir: String, executable: String? = nil, arguments: [String]? = nil) -> Int {
        let id = nextID[project] ?? 0
        nextID[project] = id + 1
        let tv = CommandemTerminalMenuView(frame: CGRect(x: 0, y: 0, width: 640, height: 420))
        tv.traceLabel = "\(project)#\(id)"
        tv.contextMenuIsCurrent = { [weak self, weak tv] in
            self?.selectedByProject[project] == id
                && self?.store[project]?.contains(where: { $0.id == id && $0.view === tv }) == true
        }
        // Never spawn a shell under the snapshot harness (render-then-exit).
        if SeededDemoWorkspace.active {
            tv.feed(text: "Demo workspace: terminal execution is disabled.\r\nUse the local planning, Files and Git views.\r\n")
        } else if !isSnapshotting {
            let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
            let env = TerminalEnvironment.build(base: ProcessInfo.processInfo.environment)
            // -l (login) so the user's full PATH/env loads, like Terminal.app.
            tv.startProcess(executable: executable ?? shell, args: arguments ?? ["-l"],
                            environment: env.map { "\($0.key)=\($0.value)" },
                            execName: nil,
                            currentDirectory: workingDir.isEmpty ? nil : workingDir)
        }
        store[project, default: []].append(Session(id: id, view: tv, holderID: nil))
        selectedByProject[project] = id
        return id
    }

    func attach(_ reference: PersistentTerminal.Reference, commandemPath: String) -> Int {
        let project = reference.project
        usedCommandemPath = commandemPath
        if let existing = store[project]?.first(where: { $0.holderID == reference.id }) { return existing.id }
        let id = newSession(for: project, workingDir: reference.workingDirectory,
            executable: commandemPath, arguments: PersistentTerminal.arguments("attach", project: project, id: reference.id))
        if let index = store[project]?.firstIndex(where: { $0.id == id }) { store[project]?[index].holderID = reference.id }
        return id
    }
    func holderID(project: String, session: Int) -> String? {
        store[project]?.first(where: { $0.id == session })?.holderID
    }

    func sendCommand(project: String, session: Int, text: String, run: Bool) -> Bool {
        guard selectedByProject[project] == session,
              let tab = store[project]?.first(where: { $0.id == session }),
              !text.isEmpty, !text.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else { return false }
        tab.view.send(txt: text + (run ? "\r" : ""))
        return true
    }

    // Test seams. The defaults are the real pty checks and writes.
    /// True when the session's shell is the foreground process group of its pty, i.e. the prompt is what
    /// reads the keyboard. A running program (a server, an editor, a REPL, a password prompt) is not.
    var shellIsForeground: (LocalProcessTerminalView) -> Bool = { tv in
        guard let p = tv.process else { return false }
        guard p.running, p.childfd >= 0, p.shellPid > 0 else { return false }
        // forkpty makes the child a session leader, so its pgid is its pid.
        return tcgetpgrp(p.childfd) == p.shellPid
    }
    var writeToSession: (LocalProcessTerminalView, String) -> Void = { $0.send(txt: $1) }

    /// Types an owner-run command at the session's prompt WITHOUT Return (Mission m-a169a43c). The text is
    /// sanitized again here, at the pty boundary, whoever asked; a rejected, unselected or busy session
    /// (something other than the shell holds the foreground) writes nothing.
    @discardableResult
    func prefill(project: String, session: Int, raw: String) -> OwnerRunCommand.Verdict {
        let verdict = OwnerRunCommand.sanitize(raw)
        guard let command = verdict.command else { return verdict }
        guard selectedByProject[project] == session,
              let tab = store[project]?.first(where: { $0.id == session }) else {
            return .rejected("No terminal session is ready.")
        }
        guard shellIsForeground(tab.view) else {
            return .rejected("A program is running in this terminal.")
        }
        writeToSession(tab.view, command)
        return verdict
    }

    func isShellForeground(project: String, session: Int) -> Bool {
        guard let tab = store[project]?.first(where: { $0.id == session }) else { return false }
        return shellIsForeground(tab.view)
    }

    /// Prefill `session` when its shell has the foreground; otherwise open a NEW session (`open`) and type
    /// there once its shell is up. Never types into a busy session. Suspends rather than blocks.
    @MainActor
    func prefillOrOpen(project: String, session: Int, raw: String,
                       open: () async -> Int?, readyTimeout: TimeInterval = 3) async -> OwnerRunCommand.Verdict {
        let verdict = OwnerRunCommand.sanitize(raw)
        guard verdict.command != nil else { return verdict }
        if isShellForeground(project: project, session: session) {
            return prefill(project: project, session: session, raw: raw)
        }
        guard let fresh = await open(), fresh != session else {
            return .rejected("A program is running in the terminal and a new one could not be started.")
        }
        let deadline = Date().addingTimeInterval(readyTimeout)
        while !isShellForeground(project: project, session: fresh), Date() < deadline {
            try? await Task.sleep(nanoseconds: 100_000_000)
        }
        select(fresh, for: project)
        return prefill(project: project, session: fresh, raw: raw)
    }

    // Borrow a session's view (detached from any prior SwiftUI host so it can
    // be re-parented). nil if the id no longer exists.
    func view(project: String, session id: Int) -> LocalProcessTerminalView? {
        guard let s = store[project]?.first(where: { $0.id == id }) else { return nil }
        s.view.removeFromSuperview()
        return s.view
    }

    // Read-only menu lookup. Unlike view(project:session:), this never
    // reparents a terminal or creates a session while building a menu.
    func menuEntries(project: String, session id: Int) -> [ContextMenuEntry<TerminalMenuActionID>] {
        guard selectedByProject[project] == id,
              let view = store[project]?.first(where: { $0.id == id })?.view as? CommandemTerminalMenuView else { return [] }
        return view.contextMenuEntries()
    }

    // Kill + drop one session. The selection falls back to a neighbor.
    func close(project: String, session id: Int) {
        guard var list = store[project], let idx = list.firstIndex(where: { $0.id == id }) else { return }
        list[idx].view.terminate()
        list[idx].view.removeFromSuperview()
        list.remove(at: idx)
        store[project] = list
        if selectedByProject[project] == id {
            selectedByProject[project] = list.indices.contains(idx) ? list[idx].id : list.last?.id
        }
    }

    // Whether a project has any live terminal (drives the sidebar glyph).
    func isLive(_ project: String) -> Bool { !SeededDemoWorkspace.active && !(store[project]?.isEmpty ?? true) }

    // App/window teardown: detach holder clients; transient sign-in PTYs end.
    // The background holders keep shells/history until explicit owner close.
    /// Quit path: with keep-running off, close the holders Commandem started
    /// (Go addresses only its own references). Once per process; the second
    /// quit hook is a no-op.
    private var swept = false
    func sweepHoldersForQuit(defaults: UserDefaults = TestPrefsOverride.defaults,
                             runner: (([String]) -> Bool)? = nil) {
        guard !swept, !SeededDemoWorkspace.active else { return }
        swept = true
        TerminalPersistence.sweepUnlessKept(defaults: defaults, projects: Array(store.keys),
            runner: runner ?? TerminalPersistence.processRunner(
                commandemPath: usedCommandemPath ?? ChatTransportAdoption.resolveCommandemPathForLaunch()))
    }
    private var usedCommandemPath: String?

    func stopAll() {
        for list in store.values { for s in list { s.view.terminate() } }
        store.removeAll()
        nextID.removeAll()
        selectedByProject.removeAll()
    }
}

struct CommandemTerminal: NSViewRepresentable {
    let project: String
    let sessionID: Int
    let isDark: Bool
    let accent: NSColor
    let cbSafe: Bool
    let fontSize: CGFloat

    func makeNSView(context: Context) -> LocalProcessTerminalView {
        // Borrow the registry-owned, persistent terminal for this session.
        let tv = TerminalRegistry.shared.view(project: project, session: sessionID)
            ?? CommandemTerminalMenuView(frame: CGRect(x: 0, y: 0, width: 640, height: 420))
        applyTheme(to: tv)
        return tv
    }

    func updateNSView(_ tv: LocalProcessTerminalView, context: Context) {
        // Re-apply on any theme change (mode/accent/cbSafe/font/imported theme).
        // The process is NOT respawned here -- only the registry spawns, so a
        // theme tweak recolors the live shell in place. (Re-created by
        // TerminalTabView, which observes the theme generation.)
        applyTheme(to: tv)
    }

    private func applyTheme(to tv: LocalProcessTerminalView) {
        tv.font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
        // An imported VS Code theme drives the terminal's bg/fg + full 16-color
        // ANSI palette (a perfect match: terminal.ansi* <-> xterm slots). With
        // no theme active, the appearance-based defaults + CB-safe palette apply.
        if let t = ThemeStore.current {
            tv.nativeBackgroundColor = NSColor(hex: t.terminalBackground) ?? NSColor(white: 0.11, alpha: 1)
            tv.nativeForegroundColor = NSColor(hex: t.terminalForeground) ?? NSColor(white: 0.90, alpha: 1)
            tv.installColors(t.ansi.map { NSColor(hex: $0).map(stColor) ?? stColor(NSColor(white: 0.5, alpha: 1)) })
        } else {
            tv.nativeBackgroundColor = isDark ? NSColor(white: 0.11, alpha: 1) : NSColor(white: 0.99, alpha: 1)
            tv.nativeForegroundColor = isDark ? NSColor(white: 0.90, alpha: 1) : NSColor(white: 0.15, alpha: 1)
            tv.installColors(ansiPalette(cbSafe: cbSafe))
        }
        tv.caretColor = accent
        tv.selectedTextBackgroundColor = accent.withAlphaComponent(0.30)
    }
}

/// Why the empty Terminal pane cannot start a shell (audit 2026-12-02, Mac Terminal).
enum TerminalEmptyState {
    /// The line under a disabled "Start terminal" button; nil when it is enabled.
    static func hint(commandemPath: String?) -> String? {
        commandemPath == nil
            ? "Terminals start through the commandem command, and it was not found. Reinstall Commandem to restore it."
            : nil
    }
}

// TerminalTabView is the themed SwiftUI wrapper. It shows a session bar (one
// pill per terminal + a "+" to add) and the selected session's terminal.
// Sessions live in TerminalRegistry, so they + the selection persist across
// project switches; this view's @State is just a local mirror synced on
// appear.
struct TerminalTabView: View {
    let project: String
    let workingDir: String
    var commandemPath: String? = nil
    /// Switches the Shell tab to the one-shot runner. nil hides the menu row.
    var onQuickCommand: (() -> Void)? = nil
    /// Snapshot harness only: seeds this many processless sessions that show
    /// a sample prompt, so the tab strip and text inset can be rendered.
    var previewShells = 0

    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    // Bumped on a theme change so the terminal re-applies without a relaunch.
    @ThemeGeneration private var themeGen
    // Observe the status-scheme key; the terminal's CVD ANSI palette is on only
    // for the color-blind scheme (stoplight/standard use the normal 16 colors).
    @AppStorage(StatusPalette.styleKey) private var statusStyle = StatusPalette.style.rawValue
    private var colorBlindSafe: Bool { statusStyle == StatusPaletteStyle.colorBlind.rawValue }
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"
    @AppStorage(TerminalPersistence.key, store: TestPrefsOverride.active) private var keepRunning = false
    @State private var sessionIDs: [Int] = []
    @State private var selected: Int?
    @State private var references: [PersistentTerminal.Reference] = []
    @State private var operationBusy = false
    @State private var holderMessage = ""


    private var isDark: Bool {
        switch AppearanceMode(rawValue: appearanceMode) {
        case .dark: return true
        case .light: return false
        default: return NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        }
    }
    private var accentNS: NSColor {
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }
    private var fontSize: CGFloat {
        ChatAppearancePrefs.size(chatFontSize)
    }

    /// Same fill the terminal view paints, so the inset around it is not a seam.
    private var terminalBackground: SwiftUI.Color {
        if let t = ThemeStore.current, let c = NSColor(hex: t.terminalBackground) { return SwiftUI.Color(nsColor: c) }
        return SwiftUI.Color(nsColor: isDark ? NSColor(white: 0.11, alpha: 1) : NSColor(white: 0.99, alpha: 1))
    }

    /// Chat-tab items for the live sessions: shell name plus its number.
    private var tabItems: [ChatTabStrip.Item] {
        let shell = URL(fileURLWithPath: ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh").lastPathComponent
        return sessionIDs.enumerated().map { idx, sid in
            ChatTabStrip.Item(id: sid, title: "\(shell) \(idx + 1)", agent: "terminal", busy: false,
                              filePath: workingDir.isEmpty ? "(no working dir)" : workingDir)
        }
    }

    var body: some View {
        let _ = themeGen  // re-render (recreating CommandemTerminal) on a theme change
        return VStack(alignment: .leading, spacing: 0) {
            sessionBar
            if !holderMessage.isEmpty {
                Text(holderMessage).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
                    .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            }
            if let sel = selected {
                CommandemTerminal(project: project, sessionID: sel, isDark: isDark,
                                accent: accentNS, cbSafe: colorBlindSafe, fontSize: fontSize)
                    .id(sel)
                    .padding(.leading, Space.md).padding(.top, Space.xs)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(terminalBackground)
            } else {
                VStack(spacing: Space.sm) {
                    Image(systemName: "terminal").font(.largeTitle).foregroundStyle(.secondary)
                    Button("Start terminal") {
                        Task { await addSession(restore: TerminalHistoryPreference.isOn() && PrivacyModePrefs.effective(project: project) == .standard) }
                    }.disabled(operationBusy || commandemPath == nil)
                    if let hint = TerminalEmptyState.hint(commandemPath: commandemPath) {
                        Text(hint).font(.callout).foregroundStyle(.secondary)
                            .multilineTextAlignment(.center).padding(.horizontal, Space.lg)
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: project + "|" + workingDir) {
            seedPreview()
            await sync()
            await openIfNeeded()
            await deliverOwnerRun()
        }
        .onReceive(NotificationCenter.default.publisher(for: OwnerRunPrefill.requested)) { note in
            guard (note.object as? String) == project else { return }
            Task { await deliverOwnerRun() }
        }
    }

    /// A queued owner-run command from the chat: wait for a live session (the open path may still be
    /// starting one), then type the command at its prompt. Never presses Return. The request is taken only
    /// once a session is ready, so a second caller cannot deliver it twice.
    @MainActor private func deliverOwnerRun() async {
        guard !isSnapshotting, project != PersistentTerminal.fleet, OwnerRunPrefill.hasPending(project: project) else { return }
        if sessionIDs.isEmpty, commandemPath != nil, !operationBusy {
            await addSession(restore: false)
        }
        var waited = 0
        while selected == nil, waited < 40, !Task.isCancelled {
            try? await Task.sleep(nanoseconds: 250_000_000)
            waited += 1
        }
        guard let session = selected, let raw = OwnerRunPrefill.take(project: project) else {
            if OwnerRunPrefill.take(project: project) != nil {
                holderMessage = "A terminal could not be started, so the command was not typed. Use Copy instead."
            }
            return
        }
        // A busy session (a program holds the pty foreground) is never typed into: open a new one.
        let verdict = await TerminalRegistry.shared.prefillOrOpen(project: project, session: session, raw: raw) {
            let before = Set(sessionIDs)
            await addSession(restore: false)
            return selected.flatMap { before.contains($0) ? nil : $0 }
        }
        if let why = verdict.reason { holderMessage = "The command was not typed. " + why }
    }

    /// The chat tab strip itself (one shared look), with the working
    /// directory and the actions menu trailing it, quietly.
    private var sessionBar: some View {
        HStack(spacing: Space.sm) {
            if !sessionIDs.isEmpty {
                ChatTabStrip(items: tabItems, selected: selected ?? -1,
                             onSelect: { sid in selected = sid; TerminalRegistry.shared.select(sid, for: project) },
                             onClose: { sid in Task { await close(sid) } },
                             onAdd: { Task { await addSession() } })
            }
            Spacer(minLength: 0)
            Text(workingDir.isEmpty ? "(no working dir)" : (workingDir as NSString).abbreviatingWithTildeInPath)
                .font(.caption2).foregroundStyle(.tertiary)
                .lineLimit(1).truncationMode(.middle)
                .layoutPriority(-1)
                .help(workingDir)
            if project != PersistentTerminal.fleet, let selected, let commandemPath,
               let holder = TerminalRegistry.shared.holderID(project: project, session: selected) {
                TerminalCommandsMenu(project: project, tab: holder, commandemPath: commandemPath) { text, run in
                    TerminalRegistry.shared.sendCommand(project: project, session: selected, text: text, run: run)
                }.id(holder)
            }
            DeferredMenu(symbolName: "ellipsis", accessibilityLabel: "Terminal actions",
                         contextItems: { terminalMenuItems() }, items: { terminalMenuItems() })
                .frame(width: 22, height: 22)
        }
        .padding(.trailing, Space.md)
    }

    /// Everything that used to be loose chrome: the shell actions, the facts
    /// the gray hint line carried, Refresh and Quick command.
    private func terminalMenuItems() -> [DeferredMenu.Item] {
        var items: [DeferredMenu.Item] = []
        if let selected {
            items += ContextMenuPresentation.deferredItems(
                TerminalRegistry.shared.menuEntries(project: project, session: selected))
            items.append(.separator)
        }
        if let onQuickCommand {
            items.append(DeferredMenu.Item(title: "Quick command", action: onQuickCommand))
        }
        items.append(DeferredMenu.Item(title: "Refresh", disabled: operationBusy, action: { Task { await sync() } }))
        if references.contains(where: { $0.state == "gone" || $0.state == "closed" }) {
            items.append(DeferredMenu.Item(title: "Forget ended sessions", disabled: operationBusy,
                                           action: { Task { await forgetEnded() } }))
        }
        items.append(.separator)
        items.append(DeferredMenu.Item(title: keepRunning
            ? "Shells keep running when Commandem quits"
            : "Shells close when Commandem quits (see Settings)", isHeader: true))
        items.append(DeferredMenu.Item(title: "History: Ctrl-A, then [", isHeader: true))
        return items
    }

    // One explicit restore/read per mount or Refresh, never in the body.
    @MainActor private func sync() async {
        guard !isSnapshotting, let commandemPath else { return }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            PersistentTerminal.arguments("list", project: project), timeout: 12)
        guard !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let refs = try? JSONDecoder().decode([PersistentTerminal.Reference].self, from: data),
              refs.allSatisfy({ $0.project == project && URL(fileURLWithPath: $0.workingDirectory).standardizedFileURL.resolvingSymlinksInPath().path == URL(fileURLWithPath: workingDir).standardizedFileURL.resolvingSymlinksInPath().path }) else {
            holderMessage = "Terminal references unavailable. " + String(result.combined.prefix(400)); return
        }
        references = refs
        let live = refs.filter { $0.state == "running" }
        let ids = live.map { TerminalRegistry.shared.attach($0, commandemPath: commandemPath) }
        // Retire only stale client views. Holders are closed by the Go action.
        for old in sessionIDs where !ids.contains(old) { TerminalRegistry.shared.close(project: project, session: old) }
        sessionIDs = ids
        if let remembered = TerminalRegistry.shared.selectedSession(for: project), ids.contains(remembered) { selected = remembered }
        else { selected = ids.first }
        if let selected { TerminalRegistry.shared.select(selected, for: project) }
        let ended = refs.filter { $0.state != "running" }.count
        holderMessage = ended > 0 ? "\(ended) saved shell(s) ended or are unavailable. They were not replaced." : ""
    }
    @MainActor private func seedPreview() {
        guard isSnapshotting, previewShells > 0, sessionIDs.isEmpty else { return }
        var ids: [Int] = []
        for _ in 0..<previewShells {
            let id = TerminalRegistry.shared.newSession(for: project, workingDir: workingDir)
            TerminalRegistry.shared.view(project: project, session: id)?.feed(text:
                "\u{1B}[1;32m\u{279C}\u{1B}[0m  \u{1B}[1;36mapi-server\u{1B}[0m \u{1B}[1;34mgit:(\u{1B}[31mmain\u{1B}[34m)\u{1B}[0m ls\r\nMakefile  README.md  cmd  internal\r\n\u{1B}[1;32m\u{279C}\u{1B}[0m  \u{1B}[1;36mapi-server\u{1B}[0m \u{1B}[1;34mgit:(\u{1B}[31mmain\u{1B}[34m)\u{1B}[0m ")
            ids.append(id)
        }
        sessionIDs = ids; selected = ids.first
        if let selected { TerminalRegistry.shared.select(selected, for: project) }
    }

    /// Opening the view with no live shell resumes (sync already attached any
    /// kept holder) or starts one, per the preference. Once per mount: closing
    /// the last tab afterwards leaves the pane empty on purpose.
    @MainActor private func openIfNeeded() async {
        guard !isSnapshotting, !Task.isCancelled, commandemPath != nil, !operationBusy else { return }
        await TerminalAutoStart.startIfNeeded(liveCount: sessionIDs.count) {
            await addSession(restore: TerminalHistoryPreference.isOn() && PrivacyModePrefs.effective(project: project) == .standard)
        }
    }
    @MainActor private func addSession(restore: Bool = false) async {
        guard !operationBusy, !isSnapshotting else { return }
        operationBusy = true; defer { operationBusy = false }
        let privateMode = PrivacyModePrefs.effective(project: project) != .standard
        let historyFlags = privateMode ? ["--exclude-scrollback"] : (restore ? ["--restore"] : [])
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            PersistentTerminal.arguments("create", project: project) + historyFlags, timeout: 15)
        guard !Task.isCancelled else { return }
        if result.ok { await sync() }
        else { holderMessage = "Terminal was not created. " + String(result.combined.prefix(400)) }
    }
    @MainActor private func forgetEnded() async {
        guard !operationBusy else { return }; operationBusy = true; defer { operationBusy = false }
        for reference in references where reference.state == "gone" || reference.state == "closed" {
            let result = await CommandemExec.capture(commandemPath: commandemPath,
                PersistentTerminal.arguments("close", project: project, id: reference.id), timeout: 12)
            guard !Task.isCancelled else { return }
            guard result.ok else { holderMessage = "Ended reference could not be retired. " + String(result.combined.prefix(400)); return }
        }
        await sync()
    }
    @MainActor private func close(_ id: Int) async {
        guard !operationBusy, let holder = TerminalRegistry.shared.holderID(project: project, session: id) else { return }
        operationBusy = true; defer { operationBusy = false }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            PersistentTerminal.arguments("close", project: project, id: holder), timeout: 12)
        guard !Task.isCancelled else { return }
        guard result.ok else { holderMessage = "Close was not acknowledged. " + String(result.combined.prefix(400)); return }
        TerminalRegistry.shared.close(project: project, session: id)
        await sync()
    }

}

// ShellTab is the Shell-tab container: a real interactive Terminal (default)
// or the fast quick-command runner, switchable. The runner stays because it's
// a different tool -- one-shot commands with copyable, selectable output and
// shell history -- not a worse terminal.
struct ShellTab: View {
    let project: String
    let workingDir: String
    let model: CommandemModel
    static let modeKey = "commandem.shellMode"
    @AppStorage(ShellTab.modeKey) private var mode = "terminal"

    var body: some View {
        VStack(spacing: 0) {
            if mode == "terminal" {
                TerminalTabView(project: project, workingDir: workingDir, commandemPath: model.commandemPath,
                                onQuickCommand: { mode = "quick" })
            } else {
                HStack {
                    Button { mode = "terminal" } label: { Label("Terminal", systemImage: "chevron.left") }
                        .buttonStyle(.borderless)
                    Spacer()
                }
                .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
                ShellPaneView(project: project, workingDir: workingDir, model: model)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
