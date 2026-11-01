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

    private struct Session {
        let id: Int
        let view: LocalProcessTerminalView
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
        tv.contextMenuIsCurrent = { [weak self, weak tv] in
            self?.selectedByProject[project] == id
                && self?.store[project]?.contains(where: { $0.id == id && $0.view === tv }) == true
        }
        // Never spawn a shell under the snapshot harness (render-then-exit).
        if !isSnapshotting {
            let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
            var env = ProcessInfo.processInfo.environment
            env["TERM"] = "xterm-256color"
            // -l (login) so the user's full PATH/env loads, like Terminal.app.
            tv.startProcess(executable: executable ?? shell, args: arguments ?? ["-l"],
                            environment: env.map { "\($0.key)=\($0.value)" },
                            execName: nil,
                            currentDirectory: workingDir.isEmpty ? nil : workingDir)
        }
        store[project, default: []].append(Session(id: id, view: tv))
        selectedByProject[project] = id
        return id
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
    func isLive(_ project: String) -> Bool { !(store[project]?.isEmpty ?? true) }

    // App / window teardown: terminate every shell so none orphan. Idempotent.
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

// TerminalTabView is the themed SwiftUI wrapper. It shows a session bar (one
// pill per terminal + a "+" to add) and the selected session's terminal.
// Sessions live in TerminalRegistry, so they + the selection persist across
// project switches; this view's @State is just a local mirror synced on
// appear.
struct TerminalTabView: View {
    let project: String
    let workingDir: String

    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    // Bumped on a theme change so the terminal re-applies without a relaunch.
    @ThemeGeneration private var themeGen
    // Observe the status-scheme key; the terminal's CVD ANSI palette is on only
    // for the color-blind scheme (stoplight/standard use the normal 16 colors).
    @AppStorage(StatusPalette.styleKey) private var statusStyle = StatusPalette.style.rawValue
    private var colorBlindSafe: Bool { statusStyle == StatusPaletteStyle.colorBlind.rawValue }
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"
    @State private var sessionIDs: [Int] = []
    @State private var selected: Int?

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

    var body: some View {
        let _ = themeGen  // re-render (recreating CommandemTerminal) on a theme change
        return VStack(alignment: .leading, spacing: 6) {
            sessionBar
            if let sel = selected {
                CommandemTerminal(project: project, sessionID: sel, isDark: isDark,
                                accent: accentNS, cbSafe: colorBlindSafe, fontSize: fontSize)
                    .id(sel)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                VStack(spacing: Space.sm) {
                    Image(systemName: "terminal").font(.largeTitle).foregroundStyle(.secondary)
                    Button("New Terminal") { addSession() }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .onAppear(perform: sync)
    }

    private var sessionBar: some View {
        HStack(spacing: 6) {
            ForEach(Array(sessionIDs.enumerated()), id: \.element) { idx, sid in
                HStack(spacing: Space.xs) {
                    Image(systemName: "terminal").font(.caption2)
                    Text("\(idx + 1)").font(.caption.monospacedDigit())
                    Button { close(sid) } label: {
                        Image(systemName: "xmark").font(.caption2)
                    }
                    .buttonStyle(.plain).foregroundStyle(.secondary)
                    .help("Close terminal \(idx + 1)")
                }
                .padding(.horizontal, Space.sm).padding(.vertical, 3)
                .background(sid == selected ? Color.accentColor.opacity(0.20)
                                            : Color.secondary.opacity(0.10),
                            in: Capsule())
                .contentShape(Capsule())
                .onTapGesture { selected = sid; TerminalRegistry.shared.select(sid, for: project) }
            }
            Button { addSession() } label: { Image(systemName: "plus") }
                .buttonStyle(.borderless)
                .help("New terminal")
                .accessibilityLabel("New terminal")
            if selected != nil {
                DeferredMenu(symbolName: "ellipsis", accessibilityLabel: "Terminal actions",
                             contextItems: { terminalMenuItems() }, items: { terminalMenuItems() })
                    .frame(width: 22, height: 22)
            }
            Spacer()
            Text(workingDir.isEmpty ? "(no working dir)" : workingDir)
                .font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.middle)
        }
        .padding(.horizontal).padding(.top, Space.sm)
    }

    private func terminalMenuItems() -> [DeferredMenu.Item] {
        guard let selected else { return [] }
        return ContextMenuPresentation.deferredItems(
            TerminalRegistry.shared.menuEntries(project: project, session: selected))
    }

    // Mirror the registry's sessions into local state on appear. Restores
    // persisted sessions + selection after a project switch; creates the first
    // session lazily the very first time.
    private func sync() {
        var ids = TerminalRegistry.shared.ids(for: project)
        if ids.isEmpty {
            ids = [TerminalRegistry.shared.newSession(for: project, workingDir: workingDir)]
        }
        sessionIDs = ids
        let restored = TerminalRegistry.shared.selectedSession(for: project)
        selected = (restored.map(ids.contains) == true) ? restored : ids.first
    }

    private func addSession() {
        let id = TerminalRegistry.shared.newSession(for: project, workingDir: workingDir)
        sessionIDs = TerminalRegistry.shared.ids(for: project)
        selected = id
    }

    private func close(_ id: Int) {
        TerminalRegistry.shared.close(project: project, session: id)
        sessionIDs = TerminalRegistry.shared.ids(for: project)
        selected = TerminalRegistry.shared.selectedSession(for: project) ?? sessionIDs.first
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
    @AppStorage("commandem.shellMode") private var mode = "terminal"

    var body: some View {
        VStack(spacing: 0) {
            Picker("", selection: $mode) {
                Text("Terminal").tag("terminal")
                Text("Quick command").tag("quick")
            }
            .pickerStyle(.segmented).labelsHidden()
            .fixedSize()
            .padding(.horizontal).padding(.top, Space.sm)

            if mode == "terminal" {
                TerminalTabView(project: project, workingDir: workingDir)
            } else {
                ShellPaneView(project: project, workingDir: workingDir, model: model)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
