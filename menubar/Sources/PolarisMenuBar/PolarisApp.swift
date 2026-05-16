import AppKit
import SwiftUI

// PolarisApp is the macOS menubar shell entrypoint. The shell is
// deliberately thin — it consumes the Go CLI's `polaris stream` NDJSON
// output and shells back to `polaris` for dispatch verbs. All
// state/source/dispatch logic lives in the Go core.
@main
struct PolarisApp: App {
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
            // never fires until clicked — the badge would stay empty
            // and attention notifications would never fire. The label
            // is evaluated as soon as the menubar item is installed,
            // so `.task` here starts the stream at app launch.
            Label { Text(badgeText(model)) } icon: { menubarIcon }
                .task {
                    if stream == nil {
                        let s = PolarisStream(model: model)
                        s.start()
                        stream = s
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
        }
        .defaultSize(width: 1080, height: 680)
    }

    static let windowID = "polaris-main"

    // Menu-bar glyph: the same SF Symbol as the app icon
    // (location.north.fill — "orient / your fixed point"). Used
    // directly — Apple's glyph is a perfect template at any size,
    // auto-tinted by macOS, so there's no bundled PNG to size or
    // ship.
    @ViewBuilder private var menubarIcon: some View {
        Image(systemName: "location.north.fill")
    }

    private func badgeText(_ m: PolarisModel) -> String {
        let n = m.attentionProjects.count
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

    var body: some View {
        // Status header — Docker's "● Docker Desktop is running": a
        // non-interactive row with a colored dot. A Circle() shape
        // (not an SF symbol) so the green/orange fill survives NSMenu's
        // template tinting.
        Label {
            Text(model.streamConnected
                ? "Polaris is running"
                : "Polaris is reconnecting…")
        } icon: {
            Circle()
                .fill(model.streamConnected ? Color.green : Color.orange)
                .frame(width: 8, height: 8)
        }
        if !model.streamConnected, let err = model.lastError {
            Text(err)
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
        }

        Divider()

        // The dashboard content: what needs attention / is active.
        // Native Sections give Docker's grouped-with-caption look
        // without hand-rolled header Text.
        if model.attentionProjects.isEmpty && model.activeProjects.isEmpty {
            Label("All projects quiet", systemImage: "checkmark.circle")
                .foregroundStyle(.secondary)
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
                Label("Quiet (\(model.quietProjects.count))",
                      systemImage: "moon.zzz")
            }
        }

        Divider()

        // Primary nav + identity — Docker's "Go to the Dashboard" /
        // "scarcrux ›" pairing.
        Button {
            openWindow(id: PolarisApp.windowID)
            NSApp.activate(ignoringOtherApps: true)
        } label: {
            Label("Open Polaris Window", systemImage: "macwindow")
        }
        .keyboardShortcut("o")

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

        // Settings rolled into one submenu — Docker's "Settings… ⌘,".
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
            Button("Acknowledge") { dispatch { PolarisDispatch.ack(polarisPath: $0, project: p.name) } }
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
// dot already says "quiet/fine" — restating "checks passing" is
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

func summary(of p: PolarisProject) -> String {
    var parts: [String] = []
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
        parts.append("finished — awaiting review")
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
