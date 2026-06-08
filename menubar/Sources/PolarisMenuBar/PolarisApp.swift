import AppKit
import SwiftUI

// PolarisApp is the macOS menubar shell entrypoint. The shell is
// deliberately thin - it consumes the Go CLI's `polaris stream` NDJSON
// output and shells back to `polaris` for dispatch verbs. All
// state/source/dispatch logic lives in the Go core.
@main
struct PolarisApp: App {
    init() {
        // Ignore SIGPIPE process-wide. The chat proxy is a subprocess we
        // write user turns to over a pipe (PolarisChat.send/decide); if it
        // has already exited -- session ended, quota exhausted, error --
        // the next write(2) to its stdin raises SIGPIPE, whose DEFAULT
        // action is to terminate the app immediately with NO crash report.
        // That was the "app just hides and disappears after sending a
        // message" symptom: a dead chat session + the next keystroke sent.
        // Ignoring it turns that write into an ordinary EPIPE the send()
        // do/catch already handles, so a dead session surfaces as a chat
        // error instead of killing the whole app. Set before anything can
        // spawn a subprocess.
        signal(SIGPIPE, SIG_IGN)
    }

    // No-op unless POLARIS_SNAPSHOT is set, in which case it renders
    // the UI-audit PNGs and exits (see Snapshot.swift).
    @NSApplicationDelegateAdaptor(SnapshotDelegate.self) private var snap
    @StateObject private var model = PolarisModel()
    @State private var stream: PolarisStream?

    var body: some Scene {
        MenuBarExtra {
            MenuContent(model: model)
        } label: {
            // The stream MUST start from the label, not the menu
            // content: with `.menu` style SwiftUI builds the menu
            // lazily (only on first click), so an `.onAppear` there
            // never fires until clicked - the badge would stay empty
            // and attention notifications would never fire. The label
            // is evaluated as soon as the menubar item is installed,
            // so `.task` here starts the stream at app launch.
            Label { Text(badgeText(model)) } icon: { menubarIcon }
                .task {
                    if stream == nil {
                        let s = PolarisStream(model: model)
                        s.start()
                        stream = s
                        PolarisStream.active = s
                        // Honor the initial opt-in; re-point the
                        // login item if the bundle moved (e.g. into
                        // /Applications). Never re-enables a user
                        // who turned it off.
                        LoginItem.reconcileAtLaunch()
                    }
                }
        }
        .menuBarExtraStyle(.menu)

        // The full window (roadmap 16b). Declared but not auto-shown:
        // the app stays menubar-only (LSUIElement) until the user opens
        // it from the menu; PolarisWindowView flips the activation
        // policy so a Dock icon appears only while it's open.
        Window("Polaris", id: PolarisApp.windowID) {
            PolarisWindowView(model: model)
                .frame(minWidth: 900, minHeight: 560)
                .onOpenURL { url in
                    handlePolarisURL(url)
                }
        }
        .defaultSize(width: 1080, height: 680)
    }

    static let windowID = "polaris-main"

    // Menu-bar glyph: the California grizzly, matching the app icon.
    // A SMOOTHED silhouette (the flag bear's fur detail is morphed
    // away so it stays crisp at ~16px - a literal trace turns to mush
    // that small). Embedded as a base64 PNG and decoded once into a
    // template image macOS auto-tints for light/dark menu bars; kept
    // in-code (not a bundled file) so the SwiftPM build stays a
    // single artifact, the same rationale the old SF Symbol had.
    @ViewBuilder private var menubarIcon: some View {
        // Tint the glyph by live mood (the bear's "sunglasses" at menubar
        // scale): mood color when something's up, adaptive B/W when quiet
        // so it still reads on light/dark menu bars.
        let mood = bearMood(model)
        Image(nsImage: Self.bearGlyph)
            .renderingMode(.template)
            .foregroundStyle(mood.isQuiet ? Color.primary : mood.tint)
    }

    private static let bearGlyph: NSImage = {
        let b64 = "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"
        let img = NSImage(data: Data(base64Encoded: b64) ?? Data()) ?? NSImage()
        let s = img.size
        let h: CGFloat = 16  // ~ menu-bar cap height
        img.size = NSSize(width: h * (s.width / max(s.height, 1)), height: h)
        img.isTemplate = true  // macOS recolors for the active menu bar
        return img
    }()

    private func handlePolarisURL(_ url: URL) {
        guard url.scheme == "polaris", url.host == "open" else { return }
        let project = url.pathComponents.dropFirst().joined(separator: "/")
        guard !project.isEmpty else { return }
        model.pendingNavigation = project
    }

    private func badgeText(_ m: PolarisModel) -> String {
        // "Needs you" total: projects in the attention bucket + pending
        // tool approvals, so the menubar number reflects everything
        // waiting on you without opening the window.
        let n = m.attentionProjects.count + m.pendingApprovals.count
        return n == 0 ? "" : "\(n)"
    }
}

struct MenuContent: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.openWindow) private var openWindow
    @State private var loginItemError: String?
    @AppStorage(ChatModePrefs.defaultKey) private var defaultMode = "default"
    @AppStorage(ChatModelPrefs.defaultKey) private var defaultModel = "default"
    @AppStorage(ChatEffortPrefs.defaultKey) private var defaultEffort = "default"
    @AppStorage(ChatAppearancePrefs.colorKey) private var bubbleColor = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) private var chatFontDesign = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "Medium"
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"

    var body: some View {
        // Status header - Docker's "● Docker Desktop is running": a
        // non-interactive row with a colored dot. A Circle() shape
        // (not an SF symbol) so the green/orange fill survives NSMenu's
        // template tinting.
        let mood = bearMood(model)
        Label {
            Text(mood.isQuiet
                ? (model.streamConnected ? "Polaris is running" : "Polaris is reconnecting…")
                : mood.label)
        } icon: {
            Circle()
                .fill(mood.isQuiet ? (model.streamConnected ? Color.green : Color.orange) : mood.tint)
                .frame(width: 8, height: 8)
                .accessibilityHidden(true)
        }
        if !model.streamConnected, let err = model.lastError {
            Text(err)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
        }

        // Primary action sits right after the status row, not buried
        // below the dashboard - it's the most-used entry point.
        Button {
            openWindow(id: PolarisApp.windowID)
            NSApp.activate(ignoringOtherApps: true)
        } label: {
            Label("Open Polaris Window", systemImage: "macwindow")
        }
        .keyboardShortcut("o")

        Divider()

        // The dashboard content: what needs attention / is active.
        // Native Sections give Docker's grouped-with-caption look
        // without hand-rolled header Text.
        if model.attentionProjects.isEmpty && model.activeProjects.isEmpty
            && model.pendingApprovals.isEmpty {
            Label("All projects quiet", systemImage: "checkmark.circle")
                .foregroundStyle(.secondary)
        }
        // Pending tool approvals: answer Allow/Deny straight from the
        // menubar (each is a submenu), no window needed.
        if !model.pendingApprovals.isEmpty {
            Section("Approvals") {
                ForEach(model.pendingApprovals) { a in
                    Menu {
                        Button("Allow") {
                            PolarisDispatch.approveTool(polarisPath: model.polarisPath, id: a.id, allow: true)
                        }
                        Button("Deny") {
                            PolarisDispatch.approveTool(polarisPath: model.polarisPath, id: a.id, allow: false)
                        }
                    } label: {
                        Label("\(a.project): \(a.tool)", systemImage: "hand.raised.fill")
                    }
                }
            }
        }
        if !model.attentionProjects.isEmpty {
            Section("Needs attention") {
                ForEach(model.attentionProjects) { p in
                    projectRow(p, icon: "exclamationmark.triangle.fill",
                               tint: .orange)
                }
            }
        }
        if !model.activeProjects.isEmpty {
            Section("Active") {
                ForEach(model.activeProjects) { p in
                    projectRow(p, icon: "bolt.fill", tint: .blue)
                }
            }
        }
        if !model.quietProjects.isEmpty {
            Menu {
                ForEach(model.quietProjects) { p in
                    projectRow(p, icon: "circle", tint: .secondary)
                }
            } label: {
                Label("Idle (\(model.quietProjects.count))",
                      systemImage: "moon.zzz")
            }
        }

        Divider()

        // Identity - Docker's "scarcrux ›" pairing.
        Menu {
            Button("Switch account…") {
                dispatch { PolarisDispatch.accountLogin(polarisPath: $0) }
            }
            Button("Log out") {
                dispatch { PolarisDispatch.accountLogout(polarisPath: $0) }
            }
        } label: {
            Label("Claude account", systemImage: "person.crop.circle")
        }

        Divider()

        // Settings rolled into one submenu - Docker's "Settings… ⌘,".
        // The inline pickers/toggle were the bulk of the "amateurish"
        // top-level clutter; they belong one level down.
        Menu {
            Toggle("Launch at Login", isOn: Binding(
                get: { LoginItem.isEnabled },
                set: { want in
                    do {
                        try LoginItem.setEnabled(want)
                        loginItemError = nil
                    } catch {
                        loginItemError = error.localizedDescription
                    }
                }))
            if let e = loginItemError {
                Text("login item: \(e)")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
            Divider()
            Picker("Default agent mode", selection: $defaultMode) {
                ForEach(ChatModePrefs.all, id: \.self) { Text($0).tag($0) }
            }
            Picker("Default model", selection: $defaultModel) {
                ForEach(ChatModelPrefs.all, id: \.self) { Text($0).tag($0) }
            }
            Picker("Default effort", selection: $defaultEffort) {
                ForEach(ChatEffortPrefs.all, id: \.self) { Text($0).tag($0) }
            }
            Divider()
            // Advanced chat appearance - default stays simple (Blue);
            // these are here for users who want to change it.
            Picker("Chat bubble color", selection: $bubbleColor) {
                ForEach(ChatAppearancePrefs.bubbleColors, id: \.self) { Text($0).tag($0) }
            }
            Picker("Chat font", selection: $chatFontDesign) {
                ForEach(ChatAppearancePrefs.fontDesigns, id: \.self) { Text($0).tag($0) }
            }
            Picker("Chat text size", selection: $chatFontSize) {
                ForEach(ChatAppearancePrefs.fontSizes, id: \.self) { Text($0).tag($0) }
            }
            Picker("Text animation", selection: $animationSpeed) {
                ForEach(ChatAppearancePrefs.animationSpeeds, id: \.self) { Text($0).tag($0) }
            }
        } label: {
            Label("Settings", systemImage: "gearshape")
        }

        Divider()

        Button {
            NSApplication.shared.terminate(nil)
        } label: {
            Label("Quit Polaris", systemImage: "power")
        }
        .keyboardShortcut("q")
    }

    @ViewBuilder
    private func projectRow(_ p: PolarisProject, icon: String,
                            tint: Color) -> some View {
        Menu {
            Button("Open in claude") { dispatch { PolarisDispatch.open(polarisPath: $0, project: p.name) } }
            Button("Open in VS Code") { dispatch { PolarisDispatch.openCode(polarisPath: $0, project: p.name) } }
            Button("Open Terminal") { dispatch { PolarisDispatch.openTerminal(polarisPath: $0, project: p.name) } }
            Divider()
            Button("Dismiss") { dispatch { PolarisDispatch.ack(polarisPath: $0, project: p.name) } }
            Button("Snooze 24h") { dispatch { PolarisDispatch.snooze(polarisPath: $0, project: p.name, duration: "24h") } }
        } label: {
            HStack {
                Image(systemName: icon)
                    .foregroundStyle(tint)
                Text(p.name)
                    .font(.system(size: 12, weight: .medium))
                Spacer()
                Text(summary(of: p))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
        }
    }

    /// Wrap a dispatch call in a guard against missing polarisPath.
    /// If polaris isn't located, the click silently no-ops; the UI
    /// already surfaces the disconnected state in the header rows.
    private func dispatch(_ action: (String) -> Void) {
        guard let path = model.polarisPath else { return }
        action(path)
    }
}

/// One-line state summary mirroring the Go side's projectStateSummary +
/// gitTag + ghTag tags. Kept short enough to read in a menubar row.
// sidebarDetail is the sidebar's one-line text, single source of
// truth shared by the live sidebar (PolarisWindowView.rowDetail) and
// the snapshot harness so the audit is faithful: full summary for
// attention/active rows; for quiet rows only a git note (the colored
// dot already says "quiet/fine" - restating "checks passing" is
// noise).
func sidebarDetail(_ p: PolarisProject, attention: Bool, active: Bool) -> String {
    if attention || active { return summary(of: p) }
    guard let g = p.git else { return "" }
    var bits: [String] = []
    if let a = g.ahead, a > 0 { bits.append("\(a) ahead") }
    if let b = g.behind, b > 0 { bits.append("\(b) behind") }
    if g.dirty == true { bits.append("uncommitted changes") }
    return bits.joined(separator: ", ")
}

// Lenient RFC3339(Nano) parser: the Go side emits time.RFC3339Nano
// (up to 9 fractional digits + numeric offset), which ISO8601DateFormatter
// won't reliably parse. Strip the fractional seconds and parse the
// stable second+offset form. POSIX locale so it's locale-independent.
private let polarisRFC3339: DateFormatter = {
    let f = DateFormatter()
    f.locale = Locale(identifier: "en_US_POSIX")
    f.dateFormat = "yyyy-MM-dd'T'HH:mm:ssXXXXX"
    return f
}()

private func compactAgo(_ secs: TimeInterval) -> String {
    let s = Int(max(0, secs))
    if s < 60 { return "\(s)s" }
    if s < 3600 { return "\(s / 60)m" }
    if s < 86400 { return "\(s / 3600)h" }
    return "\(s / 86400)d"
}

// focusMarker mirrors rules.Focus client-side (a UNION: open in VS
// Code, sourced server-side into vscode_open, OR recent Claude
// activity within 30m with a 1h future-skew grace). Reason-aware so
// it works with zero Claude history. Ambient only - never a
// notification, never a bucket change. NOTE: the 30m matches
// rules.defaultFocusWindow; the POLARIS_FOCUS_WINDOW override is
// CLI-only and intentionally not mirrored here (the menubar is a
// glance surface).
func focusMarker(_ p: PolarisProject) -> String? {
    if p.vscodeOpen == true {
        return "working (vs code)"
    }
    guard let iso = p.claude?.lastActivity, !iso.isEmpty else { return nil }
    let stripped = iso.replacingOccurrences(
        of: "\\.[0-9]+", with: "", options: .regularExpression)
    guard let d = polarisRFC3339.date(from: stripped) else { return nil }
    let secs = Date().timeIntervalSince(d)
    guard secs < 1800, secs > -3600 else { return nil }
    return "working \(compactAgo(secs)) ago"
}

func summary(of p: PolarisProject) -> String {
    var parts: [String] = []
    if p.claude?.waitingInput == true {
        parts.append("waiting for input")
    }
    if let mark = focusMarker(p) {
        parts.append(mark)
    }
    if let err = p.error, !err.isEmpty {
        parts.append("error: \(err)")
    } else if p.isPeriodic == true {
        if let ok = p.checkOK {
            parts.append(ok ? "checks passing" : "checks failing")
        } else {
            parts.append("no check configured")
        }
    } else if let pid = p.runningPID {
        parts.append("running (pid \(pid))")
    } else if let last = p.lastCompletion, !last.isEmpty {
        parts.append("finished - awaiting review")
    } else {
        parts.append("idle")
    }
    if let g = p.git, let branch = g.branch {
        var bits: [String] = [branch]
        if let a = g.ahead, a > 0 { bits.append("\(a) ahead") }
        if let b = g.behind, b > 0 { bits.append("\(b) behind") }
        if g.dirty == true { bits.append("uncommitted changes") }
        if bits.count > 1 {
            parts.append(bits.joined(separator: ", "))
        }
    }
    if let gh = p.gh, let r = gh.awaitingMyReview, r > 0 {
        parts.append(r == 1 ? "1 PR to review" : "\(r) PRs to review")
    }
    return parts.joined(separator: " · ")
}
