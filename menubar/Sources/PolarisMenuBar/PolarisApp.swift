import AppKit
import SwiftUI

// PolarisApp is the macOS menubar shell entrypoint. The shell is
// deliberately thin - it consumes the Go CLI's `polaris stream` NDJSON
// output and shells back to `polaris` for dispatch verbs. All
// state/source/dispatch logic lives in the Go core.
// LaunchWindowOpener opens the main window exactly once at app launch and
// brings it to the front. It's an invisible view because `openWindow` is a
// SwiftUI View environment action -- not reachable from the App struct or the
// MenuBarExtra label inline -- and it lives in the label (evaluated at launch,
// like the stream-start .task) so it fires without any user interaction. The
// app stays a menubar app; this just makes "open Polaris" actually show the
// window instead of only the menubar icon.
// FocusDebug records every app activation, flagging any that happens WITHOUT a
// recent explicit user action (open / restore-from-tray / a Commands shortcut) --
// i.e. the "Polaris pulled focus on its own" symptom. Always on but cheap
// (activations are infrequent); the log lives at
// ~/Library/Application Support/polaris/focus-debug.log. It's the verification
// the synthetic repro couldn't give: after the @State-not-@StateObject fix, an
// absence of `unprompted=true` lines over normal use confirms the steal is gone;
// any that appear pin the exact time so the trigger can be correlated + chased.
enum FocusDebug {
    private static var lastUserIntent = Date.distantPast
    private static let logURL: URL = {
        let base = (FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                    ?? URL(fileURLWithPath: NSTemporaryDirectory()))
            .appendingPathComponent("polaris", isDirectory: true)
        try? FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        return base.appendingPathComponent("focus-debug.log")
    }()

    static func noteUserIntent() { lastUserIntent = Date() }

    // quitIfDuplicate exits immediately if an OLDER Polaris instance is already
    // running (this process is a redundant duplicate). It logs the parent + a
    // process snapshot first so the root spawner can be identified, then exits
    // before any window appears. The OLDER instance always survives (compare
    // launchDate), so two near-simultaneous launches can't both quit.
    private static var lockFD: Int32 = -1
    static func quitIfDuplicate() {
        guard ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"] == nil else { return }
        // Bulletproof singleton via an exclusive advisory file lock. Every prior
        // approach was fragile at init(): NSWorkspace.runningApplications didn't
        // list the primary; `pgrep -f` matched shells mentioning the path; even
        // `pgrep -x` failed because a launchd-launched app has a minimal PATH so
        // `pgrep` isn't found and sh() returns empty. flock depends on NONE of
        // that. The primary acquires LOCK_EX and HOLDS the fd for its whole life;
        // a duplicate can't acquire it (LOCK_NB -> EWOULDBLOCK) and quits before
        // any window. The OS releases the lock automatically on exit/crash (fd
        // close), so there's never a stale lock.
        let dir = (FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
                   ?? URL(fileURLWithPath: NSTemporaryDirectory()))
            .appendingPathComponent("polaris", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let lockPath = dir.appendingPathComponent(".singleton.lock").path
        let fd = open(lockPath, O_CREAT | O_RDWR, 0o644)
        guard fd >= 0 else { return }   // can't open the lock file -> don't block startup
        if flock(fd, LOCK_EX | LOCK_NB) == 0 {
            lockFD = fd                 // primary: hold the fd (and the lock) forever
            return
        }
        // Lock is held by another live instance -> we're the duplicate.
        close(fd)
        let myPid = ProcessInfo.processInfo.processIdentifier
        let ppid = getppid()
        let parent = sh("/bin/ps -o comm= -p \(ppid)").trimmingCharacters(in: .whitespacesAndNewlines)
        let snap = sh("/usr/bin/pgrep -fl 'polaris|Polaris.app|open ' | /usr/bin/grep -iv pgrep | /usr/bin/head -8")
        append("\(stamp()) DUPLICATE INSTANCE pid=\(myPid) ppid=\(ppid)(\(parent)) -- quitting (singleton lock held). running:\n\(snap)\n")
        exit(0)
    }

    private static func sh(_ c: String) -> String {
        let p = Process(); p.executableURL = URL(fileURLWithPath: "/bin/sh"); p.arguments = ["-c", c]
        let pipe = Pipe(); p.standardOutput = pipe
        do { try p.run() } catch { return "" }
        p.waitUntilExit()
        return String(data: pipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
    }

    private static var observersInstalled = false
    static func install() {
        let pid = ProcessInfo.processInfo.processIdentifier
        // The .task is re-firing every ~15 min (stream==nil again) within one
        // process -- log each re-fire WITH the pid so a stable pid proves it's a
        // scene re-init, not a relaunch. Install the activation/key observers
        // only once (else they'd accumulate per re-fire).
        if observersInstalled {
            append("\(stamp()) task-refired pid=\(pid)\n")
            return
        }
        observersInstalled = true
        append("\(stamp()) FocusDebug installed pid=\(pid)\n")
        NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification,
                                               object: nil, queue: .main) { _ in
            let unprompted = Date().timeIntervalSince(lastUserIntent) > 1.5
            append("\(stamp()) didBecomeActive unprompted=\(unprompted)\n")
        }
        // The actual symptom is the WINDOW coming to the front, which can happen
        // WITHOUT the app activating -- catch it directly.
        NotificationCenter.default.addObserver(forName: NSWindow.didBecomeKeyNotification,
                                               object: nil, queue: .main) { note in
            let title = (note.object as? NSWindow)?.title ?? "?"
            let unprompted = Date().timeIntervalSince(lastUserIntent) > 1.5
            append("\(stamp()) windowBecameKey '\(title)' unprompted=\(unprompted)\n")
        }
        NotificationCenter.default.addObserver(forName: NSWindow.didMiniaturizeNotification,
                                               object: nil, queue: .main) { _ in
            append("\(stamp()) windowMiniaturized\n")
        }
    }

    private static func stamp() -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.string(from: Date())
    }
    private static func append(_ s: String) {
        guard let data = s.data(using: .utf8) else { return }
        if let h = try? FileHandle(forWritingTo: logURL) {
            defer { try? h.close() }
            h.seekToEndOfFile(); h.write(data)
        } else {
            try? data.write(to: logURL)
        }
    }
}

private struct LaunchWindowOpener: View {
    @Environment(\.openWindow) private var openWindow
    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .onAppear {
                // Never open/activate the window under the snapshot harness --
                // that process renders off-screen and must not steal focus.
                guard ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"] == nil else { return }
                guard !PolarisApp.didOpenAtLaunch else { return }
                PolarisApp.didOpenAtLaunch = true
                FocusDebug.noteUserIntent()
                openWindow(id: PolarisApp.windowID)
                NSApp.activate(ignoringOtherApps: true)
            }
    }
}

// WindowFrameAutosaver makes the host NSWindow remember its size + position
// across launches. SwiftUI's Window scene doesn't reliably restore the frame
// for a menubar/LSUIElement app whose window is opened programmatically, so we
// set an explicit frame-autosave name on the underlying NSWindow -- AppKit then
// saves the frame on every change and restores it the first time the name is
// set on a fresh launch.
private struct WindowFrameAutosaver: NSViewRepresentable {
    let name: String
    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        DispatchQueue.main.async { [weak v] in
            guard let win = v?.window else { return }
            win.setFrameAutosaveName(name)
        }
        return v
    }
    func updateNSView(_ nsView: NSView, context: Context) {}
}

// WindowDragArea makes its region drag the window. The custom full-width top bar
// (PolarisWindowView.windowTopBar) replaces the standard draggable title bar, so
// its empty areas need to move the window; buttons drawn on top keep their own
// clicks (they're controls), while a click-drag on the bar background performs a
// window drag.
struct WindowDragArea: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { DragNSView() }
    func updateNSView(_ nsView: NSView, context: Context) {}
    private final class DragNSView: NSView {
        override func mouseDown(with event: NSEvent) {
            window?.performDrag(with: event)
        }
    }
}

// TitlebarBarAccessory hosts THREE SwiftUI sections (leading buttons, centered
// palette, trailing buttons) inside one click-through title-bar accessory --
// the real macOS title bar becomes the app's top bar. Each section is its own
// frame-laid-out NSHostingView (sized from fittingSize -- Auto Layout collapses
// them); the spanning container is click-through except on those subviews, so
// the empty stretches between them still drag/zoom the window. SwiftUI's
// .principal toolbar slot doesn't render in a NavigationSplitView and a spanning
// accessory forces real toolbar items into overflow, so this single accessory
// owns the whole bar. updateNSView refreshes each section so dynamic bits (the
// approvals badge, the split icon) stay live; layout() re-centers on resize.
private let polarisTitlebarBarID = NSUserInterfaceItemIdentifier("polaris-titlebar-bar")

struct TitlebarBarAccessory<L: View, C: View, T: View>: NSViewRepresentable {
    @ViewBuilder var leading: () -> L
    @ViewBuilder var center: () -> C
    @ViewBuilder var trailing: () -> T

    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeNSView(context: Context) -> NSView {
        let probe = NSView()
        DispatchQueue.main.async { [weak probe] in
            guard let win = probe?.window, win.styleMask.contains(.titled) else { return }
            context.coordinator.install(in: win, leading: leading(), center: center(), trailing: trailing())
        }
        return probe
    }
    func updateNSView(_ nsView: NSView, context: Context) {
        context.coordinator.update(leading: leading(), center: center(), trailing: trailing())
    }

    final class Coordinator {
        private weak var window: NSWindow?
        private var container: TitlebarPassthroughView?
        private var leadingHost: NSHostingView<L>?
        private var centerHost: NSHostingView<C>?
        private var trailingHost: NSHostingView<T>?
        private var observers: [NSObjectProtocol] = []

        func install(in win: NSWindow, leading: L, center: C, trailing: T) {
            if win.titlebarAccessoryViewControllers.contains(where: { $0.identifier == polarisTitlebarBarID }) { return }
            window = win
            win.titleVisibility = .hidden

            let container = TitlebarPassthroughView(frame: NSRect(x: 0, y: 0, width: 1, height: 30))
            container.autoresizesSubviews = false
            let lh = NSHostingView(rootView: leading)
            let ch = NSHostingView(rootView: center)
            let th = NSHostingView(rootView: trailing)
            for h in [lh, ch, th] {
                h.translatesAutoresizingMaskIntoConstraints = true
                container.addSubview(h)
            }
            let vc = NSTitlebarAccessoryViewController()
            vc.identifier = polarisTitlebarBarID
            vc.layoutAttribute = .leading
            vc.view = container
            win.addTitlebarAccessoryViewController(vc)
            self.container = container; leadingHost = lh; centerHost = ch; trailingHost = th
            layout()
            // Re-layout on window resize AND on sidebar-divider drags (the
            // NavigationSplitView's NSSplitView posts didResizeSubviews).
            observers.append(NotificationCenter.default.addObserver(
                forName: NSWindow.didResizeNotification, object: win, queue: .main) { [weak self] _ in self?.layout() })
            observers.append(NotificationCenter.default.addObserver(
                forName: NSSplitView.didResizeSubviewsNotification, object: nil, queue: .main) { [weak self] _ in self?.layout() })
        }

        func update(leading: L, center: C, trailing: T) {
            leadingHost?.rootView = leading
            centerHost?.rootView = center
            trailingHost?.rootView = trailing
            layout()
        }

        // The container starts ~inset px in (just past the traffic lights) and
        // spans to near the right edge, so we can place each section by absolute
        // window-x (container-x = windowX - inset):
        //   left group  -> RIGHT-aligned to the sidebar's right edge
        //   palette     -> centered on the WINDOW
        //   right group -> pinned to the far RIGHT edge
        private func layout() {
            guard let w = window?.frame.width,
                  let c = container, let lh = leadingHost, let ch = centerHost, let th = trailingHost else { return }
            let inset: CGFloat = 78          // traffic-light gutter == container's window-x origin
            let rightPad: CGFloat = 6
            let cw = max(1, w - inset - rightPad)
            c.frame.size.width = cw
            let h = c.frame.height
            lh.setFrameSize(lh.fittingSize)
            ch.setFrameSize(ch.fittingSize)
            th.setFrameSize(th.fittingSize)
            func midY(_ v: NSView) -> CGFloat { (h - v.frame.height) / 2 }
            // Left group: right edge flush with the sidebar's right edge; never
            // tuck under the traffic lights (clamp to container-x 0).
            let sidebarEdge = sidebarRightEdge() ?? 260
            let leftX = max(0, (sidebarEdge - inset) - lh.frame.width)
            lh.setFrameOrigin(NSPoint(x: leftX, y: midY(lh)))
            // Palette: window center.
            ch.setFrameOrigin(NSPoint(x: (w / 2 - inset) - ch.frame.width / 2, y: midY(ch)))
            // Right group: far right edge (small margin).
            let rightMargin: CGFloat = 14
            th.setFrameOrigin(NSPoint(x: (w - rightMargin - inset) - th.frame.width, y: midY(th)))
        }

        // The sidebar's right edge in window-x: the first pane of the window's
        // outermost NSSplitView (NavigationSplitView is backed by one). Read from
        // AppKit because SwiftUI preferences don't cross the column boundary
        // reliably. nil if not found (collapsed sidebar / unexpected hierarchy).
        private func sidebarRightEdge() -> CGFloat? {
            guard let content = window?.contentView else { return nil }
            var queue: [NSView] = [content]
            while !queue.isEmpty {
                let v = queue.removeFirst()
                if let split = v as? NSSplitView, let first = split.arrangedSubviews.first, first.frame.width > 1 {
                    return first.convert(NSPoint(x: first.bounds.maxX, y: 0), to: nil).x
                }
                queue.append(contentsOf: v.subviews)
            }
            return nil
        }
        deinit { observers.forEach { NotificationCenter.default.removeObserver($0) } }
    }
}

// TitlebarPassthroughView is the spanning accessory container. It only
// intercepts clicks that land on an actual subview (the pill); everywhere else
// it returns nil so the click falls through to the title bar -- preserving
// window drag, double-click-to-zoom, and the sidebar toggle behind it.
final class TitlebarPassthroughView: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? {
        let hit = super.hitTest(point)
        return hit === self ? nil : hit
    }
}

// TitlebarPalettePill is the self-contained command-palette control hosted in
// the title-bar accessory (it can't reach the view's @State across the hosting
// boundary, so it takes an action closure).
struct TitlebarPalettePill: View {
    var action: () -> Void
    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").font(.caption)
                Text("Search projects or run a command").font(.caption)
                Spacer(minLength: 12)
                Text("⌘K").font(.caption2).foregroundStyle(.secondary)
            }
            .foregroundStyle(.secondary)
            .padding(.horizontal, 10).padding(.vertical, 4)
            .frame(width: 320, height: 22)
            .background(Color.secondary.opacity(0.18), in: Capsule())
            .overlay(Capsule().strokeBorder(.secondary.opacity(0.3)))
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help("Command palette (⌘K) — search projects or run a command")
    }
}

// HideSidebarToggle removes NavigationSplitView's automatic sidebar-collapse
// button from the title bar (we have our own in the panes menu). macOS 14+;
// older systems just keep it. This is additive -- it removes ONE toolbar item,
// unlike .toolbar(.hidden, for: .windowToolbar), which collapsed the whole
// title bar and took the traffic lights with it.
struct HideSidebarToggle: ViewModifier {
    func body(content: Content) -> some View {
        if #available(macOS 14.0, *) {
            content.toolbar(removing: .sidebarToggle)
        } else {
            content
        }
    }
}

@main
struct PolarisApp: App {
    init() {
        // SINGLETON GUARD (must be first): if another Polaris instance is
        // already running, this one is a redundant duplicate -- something
        // launched a second copy (observed: a fresh instance spawning every
        // ~15 min, flashing its window to the front = the "Polaris steals focus
        // on its own" bug, then exiting). Quit IMMEDIATELY, before any scene /
        // window is built, so there's no window flash. The guard logs who
        // launched us first, to chase the root spawner.
        FocusDebug.quitIfDuplicate()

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

        // Make .help() tooltips appear near-instantly instead of after
        // AppKit's ~1.5s default. AppKit reads NSInitialToolTipDelay
        // (milliseconds) from the defaults; registering keeps it per-launch
        // without persisting to the user's global domain.
        UserDefaults.standard.register(defaults: ["NSInitialToolTipDelay": 150])
    }

    // No-op unless POLARIS_SNAPSHOT is set, in which case it renders
    // the UI-audit PNGs and exits (see Snapshot.swift).
    @NSApplicationDelegateAdaptor(SnapshotDelegate.self) private var snap
    // OWN the model but do NOT observe it here: @State stores the reference and
    // keeps it alive for the app's lifetime, but (unlike @StateObject) does NOT
    // subscribe to objectWillChange -- so a model update does NOT re-evaluate
    // the App's scene body. That subscription was the focus-steal: every badge/
    // attention change re-evaluated `body`, which re-asserted the Window scene
    // and yanked it to the front while the user worked elsewhere. The scene
    // CONTENT views (PolarisWindowView, MenuContent, MenuBarLabel, PolarisCommands)
    // each @ObservedObject the model, so they still update live; only the scene
    // STRUCTURE stops churning.
    @State private var model = PolarisModel()
    @State private var stream: PolarisStream?

    // App-wide theme: appearance mode + accent, applied at the window root so
    // they reach every view. Read here in the @main App so a change re-themes
    // the whole app live.
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"

    private var themeColorScheme: ColorScheme? {
        AppearanceMode(rawValue: appearanceMode)?.colorScheme
    }
    private var themeAccent: Color? {
        AccentChoice(rawValue: accentName)?.color
    }

    var body: some Scene {
        // The main window is the PRIMARY scene (declared first) so the app is a
        // proper windowed Dock app: a standard title bar AND a real
        // top-of-screen menu bar. When MenuBarExtra was the primary scene,
        // SwiftUI treated this as a menu-bar-extra app -- the window rendered
        // chrome-less (panes ran up into the title bar) and no main menu bar
        // appeared. Window-first fixes both; the MenuBarExtra (tray icon) is
        // still installed at launch as the secondary scene.
        Window("Polaris", id: PolarisApp.windowID) {
            PolarisWindowView(model: model)
                .frame(minWidth: 900, minHeight: 560)
                .tint(themeAccent)
                .preferredColorScheme(themeColorScheme)
                .onOpenURL { url in
                    handlePolarisURL(url)
                }
                // Persist + restore the window's size and position across
                // launches (the user's "restore window state").
                .background(WindowFrameAutosaver(name: "PolarisMainWindow"))
        }
        .defaultSize(width: 1080, height: 680)
        // The real macOS app menu bar (top of screen) -- the command palette and
        // the key dashboards, not just the window toolbar + the menubar dropdown.
        .commands { PolarisCommands(model: model) }

        MenuBarExtra {
            MenuContent(model: model)
                .tint(themeAccent)
        } label: {
            // The stream MUST start from the label, not the menu
            // content: with `.menu` style SwiftUI builds the menu
            // lazily (only on first click), so an `.onAppear` there
            // never fires until clicked - the badge would stay empty
            // and attention notifications would never fire. The label
            // is evaluated as soon as the menubar item is installed,
            // so `.task` here starts the stream at app launch.
            // The badge + icon live in their own @ObservedObject sub-view so
            // they update on model changes WITHOUT re-evaluating the App body
            // (the focus-steal fix above relies on the App body not observing).
            MenuBarLabel(model: model)
                .task {
                    // Run ONCE PER PROCESS via a static flag, NOT `if stream ==
                    // nil`. The MenuBarExtra label is recreated every ~15 min
                    // (scene re-init on the check-scheduler tick), which reset
                    // the `stream` @State to nil and re-ran this whole block --
                    // re-creating the stream AND re-calling reconcileAtLaunch,
                    // whose SMAppService re-register launched a DUPLICATE app
                    // instance (the focus-steal). The static guard makes startup
                    // idempotent regardless of scene churn.
                    // No services (stream, login-item reconcile, focus logger)
                    // under the snapshot harness -- it just renders and exits.
                    guard ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"] == nil else { return }
                    guard !PolarisApp.didStartServices else { return }
                    PolarisApp.didStartServices = true
                    let s = PolarisStream(model: model)
                    s.start()
                    stream = s
                    PolarisStream.active = s
                    // Honor the initial opt-in; re-point the login item if the
                    // bundle moved (e.g. into /Applications). Never re-enables a
                    // user who turned it off.
                    LoginItem.reconcileAtLaunch()
                    FocusDebug.install()
                }
                // Open the main window once at launch. openWindow is a View
                // environment action (not available on App / the label
                // directly), so an invisible helper carries it.
                .background(LaunchWindowOpener())
        }
        .menuBarExtraStyle(.menu)
    }

    static let windowID = "polaris-main"

    // didOpenAtLaunch guards the one-shot auto-open (LaunchWindowOpener): the
    // menubar label re-renders on every badge change, so without this the
    // window would re-focus repeatedly. Static = once per process launch.
    static var didOpenAtLaunch = false
    // didStartServices guards the one-shot service startup (stream + login-item
    // reconcile + focus logger) against the same label-recreation churn. Without
    // it, reconcileAtLaunch re-registered the login item every ~15 min, spawning
    // duplicate app instances. Static = once per process launch.
    static var didStartServices = false

    // Menu-bar glyph: the polar-bear-in-sunglasses mark, matching the
    // app icon and dropdown. The ink strokes ARE the glyph (the source
    // logo is already an alpha mask: opaque ink on transparent ground),
    // cropped to content and embedded as a base64 PNG, decoded once into
    // a template image macOS auto-tints for light/dark menu bars. The ink
    // is THICKENED (dilated) before embedding so the strokes read as
    // cleanly as other tray icons at ~16px -- the raw logo's thin lines
    // went soft when scaled down. Kept in-code (not a bundled file) so the
    // SwiftPM build stays a single artifact, the same rationale the old
    // SF Symbol had. Regenerate from Resources/polar-bear.png: crop to the
    // alpha bbox, dilate the alpha at a ~384px working height
    // (PIL MaxFilter(5)) to thicken strokes, force RGB to black, scale to
    // ~96px tall, base64.
    static let bearGlyph: NSImage = {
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

}

// MenuBarLabel is the tray icon + "needs you" badge, split into its own
// @ObservedObject view so it updates on model changes WITHOUT re-evaluating the
// App's scene body. That separation is the focus-steal fix (see the App's
// `model` declaration): the App owns the model via @State (no observation), so a
// background attention/badge change refreshes THIS view alone and never
// re-asserts the Window scene to the front.
private struct MenuBarLabel: View {
    @ObservedObject var model: PolarisModel
    var body: some View {
        Label { Text(badgeText(model)) } icon: { menubarIcon }
    }

    @ViewBuilder private var menubarIcon: some View {
        // Adaptive, alerts-only. The glyph follows the menu bar (a plain
        // monochrome template) for the ambient quiet/working states; it takes an
        // intentional color ONLY for the states that want your eyes (attention,
        // approvals, chat waiting), and dims while offline. A forced color on the
        // ambient path resolves against the APP's scheme, not the menu bar's, so
        // only the un-tinted template adapts correctly.
        let mood = bearMood(model)
        switch mood {
        case .quiet, .working:
            Image(nsImage: PolarisApp.bearGlyph)
                .renderingMode(.template)
        case .offline:
            Image(nsImage: PolarisApp.bearGlyph)
                .renderingMode(.template)
                .opacity(0.5)
        case .attention, .approvals, .waitingInput:
            Image(nsImage: PolarisApp.bearGlyph)
                .renderingMode(.template)
                .foregroundStyle(mood.tint)
        }
    }

    private func badgeText(_ m: PolarisModel) -> String {
        // "Needs you" total: projects in the attention bucket + pending tool
        // approvals, so the menubar number reflects everything waiting on you.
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
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"
    // App-wide theme prefs (also read in the @main App to re-theme live).
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemePrefs.presetKey) private var themePreset = "system"
    @AppStorage(StatusPalette.cbSafeKey) private var colorBlindSafe = false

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
            // Restore the full Dock app if we'd minimized to the tray, then
            // bring the window forward.
            PolarisAppControl.restoreFromTray()
            openWindow(id: PolarisApp.windowID)
        } label: {
            Label("Open Polaris Window", systemImage: "macwindow")
        }
        .keyboardShortcut("o")

        Button { PolarisAppControl.minimizeToTray() } label: {
            Label("Minimize to Tray", systemImage: "arrow.down.right.and.arrow.up.left")
        }

        Button {
            FocusDebug.noteUserIntent()
            openWindow(id: PolarisApp.windowID)
            NSApp.activate(ignoringOtherApps: true)
            model.pendingMonitor = true
        } label: {
            Label("Monitor & Links", systemImage: "antenna.radiowaves.left.and.right")
        }
        .keyboardShortcut("m")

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
            // Appearance: the aesthetic theme controls. Mode + accent apply
            // app-wide; presets set mode/accent/bubble in one click.
            Menu {
                Picker("Mode", selection: $appearanceMode) {
                    ForEach(AppearanceMode.allCases, id: \.self) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Accent", selection: $accentName) {
                    // Aesthetic accents here; the CB-safe ones live in Accessibility.
                    ForEach(AccentChoice.allCases.filter { !$0.rawValue.hasPrefix("cb") }, id: \.self) {
                        Text($0.label).tag($0.rawValue)
                    }
                }
                Divider()
                Menu("Theme presets") {
                    ForEach(ThemeCatalog.aesthetic) { p in
                        Button("\(themePreset == p.id ? "✔︎ " : "")\(p.name)") { ThemePrefs.apply(p) }
                    }
                }
                Divider()
                Picker("Chat bubble color", selection: $bubbleColor) {
                    ForEach(ChatAppearancePrefs.bubbleColors, id: \.self) { Text($0).tag($0) }
                }
                Picker("Chat font", selection: $chatFontDesign) {
                    ForEach(ChatAppearancePrefs.fontDesigns, id: \.self) { Text($0).tag($0) }
                }
                Picker("Chat text size", selection: $chatFontSize) {
                    ForEach(ChatAppearancePrefs.fontSizes, id: \.self) { Text($0 + "%").tag($0) }
                }
                Picker("Text animation", selection: $animationSpeed) {
                    ForEach(ChatAppearancePrefs.animationSpeeds, id: \.self) { Text($0).tag($0) }
                }
            } label: {
                Label("Appearance", systemImage: "paintbrush")
            }
            // Accessibility: high-contrast + color-blind-safe presets, kept
            // separate from aesthetic themes (the Appearance/Accessibility
            // split macOS itself uses).
            Menu {
                // Swaps the green/red status colors (pass/fail, up/down,
                // done/failed) for the Okabe-Ito blue/vermilion pair across
                // the app -- the real color-blindness fix, beyond accents.
                Toggle("Color-blind-safe status colors", isOn: $colorBlindSafe)
                Divider()
                Text("Higher contrast and color-blind-safe (Okabe-Ito) presets.")
                    .font(.system(size: 11)).foregroundStyle(.secondary)
                ForEach(ThemeCatalog.accessibility) { p in
                    Button("\(themePreset == p.id ? "✔︎ " : "")\(p.name)") { ThemePrefs.apply(p) }
                }
            } label: {
                Label("Accessibility", systemImage: "accessibility")
            }
            Divider()
            // On-device AI (Foundation Models, macOS 26): surface whether the
            // private summarizer is usable -- and if not, the reason, so the
            // user knows to enable Apple Intelligence or wait for the download.
            Text("On-device AI: \(FoundationModelSupport.status().reason)")
                .font(.system(size: 11))
                .foregroundStyle(.secondary)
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
    // An attention project leads with its actionable reason (rules.Suggest,
    // from the stream) so the dropdown says WHAT needs attention, not just state.
    if p.bucket == "attention", let s = p.suggest, !s.isEmpty {
        return s
    }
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

// PolarisCommands populates the top-of-screen macOS app menu bar (a "Commands"
// menu + New Project under File). Each item opens the window if needed and asks
// it to run an action via model.pendingWindowCommand -- the same indirection the
// menubar dropdown uses, because Commands can't reach the window's @State.
struct PolarisCommands: Commands {
    @ObservedObject var model: PolarisModel
    @Environment(\.openWindow) private var openWindow

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Project…") { run("add") }
                .keyboardShortcut("n", modifiers: .command)
        }
        CommandMenu("Commands") {
            Button("Command Palette…") { run("palette") }
                .keyboardShortcut("k", modifiers: .command)
            Button("All-Projects Session Graph…") { run("allGraph") }
            Divider()
            Button("Usage") { run("usage") }
            Button("Health") { run("health") }
            Button("Activity") { run("activity") }
            Button("Approvals") { run("approvals") }
            Divider()
            Button("Minimize to Tray") { PolarisAppControl.minimizeToTray() }
                .keyboardShortcut("m", modifiers: [.command, .shift])
        }
    }

    private func run(_ cmd: String) {
        FocusDebug.noteUserIntent()
        model.pendingWindowCommand = cmd
        openWindow(id: PolarisApp.windowID)
    }
}

// PolarisAppControl holds the Dock<->tray transitions, shared by the app menu
// bar (PolarisCommands) and the tray dropdown (MenuContent).
enum PolarisAppControl {
    // Minimize to the menu-bar (the polar-bear MenuBarExtra, top-right): hide
    // the window (not close it -- live chats/terminals survive), then drop the
    // Dock icon + the top menu bar so the menu-bar icon is the only presence.
    // Order matters: hiding while still .regular hides the windows reliably;
    // hiding AFTER going .accessory can leave the window on screen. Also
    // orderOut the main window(s) directly as a belt-and-suspenders.
    static func minimizeToTray() {
        for w in NSApp.windows where w.isVisible && w.canBecomeMain {
            w.orderOut(nil)
        }
        NSApp.hide(nil)
        NSApp.setActivationPolicy(.accessory)
    }

    // Restore the full Dock app from the tray.
    static func restoreFromTray() {
        FocusDebug.noteUserIntent()
        NSApp.setActivationPolicy(.regular)
        NSApp.unhide(nil)
        NSApp.activate(ignoringOtherApps: true)
    }
}
