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

    // Menu-bar glyph: the polar-bear-in-sunglasses mark, matching the
    // app icon and dropdown. The ink strokes ARE the glyph (the source
    // logo is already an alpha mask: opaque ink on transparent ground),
    // cropped to content and embedded as a base64 PNG, decoded once into
    // a template image macOS auto-tints for light/dark menu bars. The
    // sunglasses + head outline stay legible at ~16px even though the
    // fine fur detail softens. Kept in-code (not a bundled file) so the
    // SwiftPM build stays a single artifact, the same rationale the old
    // SF Symbol had. Regenerate from Resources/polar-bear.png (crop to
    // the alpha bbox, force RGB to black, scale to ~96px tall, base64).
    @ViewBuilder private var menubarIcon: some View {
        // Adaptive, alerts-only. The glyph follows the menu bar (a plain
        // monochrome template, like every other tray icon) for the ambient
        // quiet/working states; it takes an intentional color ONLY for the
        // states that actually want your eyes (attention, approvals, chat
        // waiting), and dims while offline. "working" (any active project)
        // used to tint it blue, but that is near-permanently true here, so
        // the icon was almost never the plain adaptive glyph -- which read
        // as a colored/inverted blob next to other apps' monochrome icons.
        // No tint override on the ambient path: a forced color (Color.primary
        // included) resolves against the APP's scheme, not the menu bar's,
        // and the two differ (the bar tracks the wallpaper), so only the
        // un-tinted template adapts correctly.
        let mood = bearMood(model)
        switch mood {
        case .quiet, .working:
            Image(nsImage: Self.bearGlyph)
                .renderingMode(.template)
        case .offline:
            Image(nsImage: Self.bearGlyph)
                .renderingMode(.template)
                .opacity(0.5)
        case .attention, .approvals, .waitingInput:
            Image(nsImage: Self.bearGlyph)
                .renderingMode(.template)
                .foregroundStyle(mood.tint)
        }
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
                ForEach(ChatModelPrefs.all, id: \.self) { Text(ChatModelPrefs.label($0)).tag($0) }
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
