import AppKit
import SwiftUI

// CommandemApp is the macOS menubar shell entrypoint. The shell is
// deliberately thin - it consumes the Go CLI's `commandem stream` NDJSON
// output and shells back to `commandem` for dispatch verbs. All
// state/source/dispatch logic lives in the Go core.
// LaunchWindowOpener opens the main window exactly once at app launch and
// brings it to the front. It's an invisible view because `openWindow` is a
// SwiftUI View environment action -- not reachable from the App struct or the
// MenuBarExtra label inline -- and it lives in the label (evaluated at launch,
// like the stream-start .task) so it fires without any user interaction. The
// app stays a menubar app; this just makes "open Commandem" actually show the
// window instead of only the menubar icon.
// InstanceGuard enforces a single running Commandem via an exclusive advisory file
// lock, and logs any duplicate it catches to
// ~/Library/Application Support/commandem/instance-guard.log. (It began as a
// focus-steal diagnostic; the steal turned out to be the snapshot harness
// activating -- see reference_commandem_focus_steal_snapshot + Snapshot.swift --
// so only the singleton guard remains.)
enum InstanceGuard {
    // Shares CommandemSupportDir.resolved (EnvCompat.swift) with ThemeStore
    // and KillSentinel, so every app-side resolver honors the SAME override
    // vars in the SAME precedence. Without this, two instances launched
    // under DIFFERENT overrides for true isolation (e.g. a demo instance
    // with its own registry/state) could collide on the SAME fixed lock
    // path -- or, worse, get their own lock but still share real state
    // through whichever OTHER resolver didn't check the override, which is
    // exactly what happened before this file and ThemeStore were unified.
    static var supportDir: URL { CommandemSupportDir.resolved }
    private static let logURL: URL = {
        let base = supportDir
        try? FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        return base.appendingPathComponent("instance-guard.log")
    }()

    private static var lockFD: Int32 = -1
    /// True only in the ONE instance that acquired the singleton lock. A
    /// snapshot/live-snapshot/soak instance (which bypasses the lock) and any
    /// test process are never primary.
    static var isPrimary: Bool { lockFD >= 0 }
    static func quitIfDuplicate() {
        // Both visual harnesses bypass the singleton so they can run alongside a
        // real Commandem.app (NSApp.windows is per-process, so each captures its
        // own window). SNAPSHOT renders off-screen; LIVE_SNAPSHOT drives the real
        // on-screen window (LiveSnapshot.swift). Neither acquires the lock, so the
        // primary's lock is undisturbed.
        // The your-day suite runs the app beside the owner's and in a PRIVATE support dir (the lock lives there,
        // so it cannot collide), and its restart flow needs the app to act as the primary: only the primary
        // reconciles a crashed predecessor's chat processes, which is exactly what F3 exercises.
        #if DEBUG
        let yourDay = YourDayHook.enabled
        #else
        let yourDay = false
        #endif
        guard yourDay
                || (ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil
                    && ProcessInfo.processInfo.commandemEnv("LIVE_SNAPSHOT") == nil
                    && ProcessInfo.processInfo.commandemEnv("SOAK") == nil) else { return }
        // Bulletproof singleton via an exclusive advisory file lock. Every prior
        // approach was fragile at init(): NSWorkspace.runningApplications didn't
        // list the primary; `pgrep -f` matched shells mentioning the path; even
        // `pgrep -x` failed because a launchd-launched app has a minimal PATH so
        // `pgrep` isn't found and sh() returns empty. flock depends on NONE of
        // that. The primary acquires LOCK_EX and HOLDS the fd for its whole life;
        // a duplicate can't acquire it (LOCK_NB -> EWOULDBLOCK) and quits before
        // any window. The OS releases the lock automatically on exit/crash (fd
        // close), so there's never a stale lock.
        let dir = supportDir
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let lockPath = dir.appendingPathComponent(".singleton.lock").path
        let fd = open(lockPath, O_CREAT | O_RDWR, 0o644)
        guard fd >= 0 else { return }   // can't open the lock file -> don't block startup
        if flock(fd, LOCK_EX | LOCK_NB) == 0 {
            lockFD = fd                 // primary: hold the fd (and the lock) forever
            // The "app is running" signal Go reads before choosing osascript.
            AppPresence.acquire(in: dir)
            return
        }
        // Lock is held by another live instance -> we're the duplicate.
        close(fd)
        let myPid = ProcessInfo.processInfo.processIdentifier
        let ppid = getppid()
        let parent = sh("/bin/ps -o comm= -p \(ppid)").trimmingCharacters(in: .whitespacesAndNewlines)
        append("\(stamp()) duplicate instance pid=\(myPid) ppid=\(ppid)(\(parent)) -- quitting (singleton lock held)\n")
        exit(0)
    }

    private static func sh(_ c: String) -> String {
        let p = Process(); p.executableURL = URL(fileURLWithPath: "/bin/sh"); p.arguments = ["-c", c]
        let pipe = Pipe(); p.standardOutput = pipe
        do { try p.run() } catch { return "" }
        p.waitUntilExit()
        return String(data: pipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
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
    let model: CommandemModel
    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .onAppear {
#if DEBUG
                guard !WindowReuseNativeProbe.requested else { return }
#endif
                // Never open/activate the window under the snapshot harness --
                // that process renders off-screen and must not steal focus.
                guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }
                // Register the global summon hotkey (⌃⌥⌘P) once. Also guarded
                // against the snapshot harness inside register().
                GlobalHotKey.shared.register()
                AdmiralShortcutSettings.shared.refreshRegistration()
                guard !CommandemApp.didOpenAtLaunch else { return }
                CommandemApp.didOpenAtLaunch = true
                CommandemApp.raiseOrOpen(openWindow, because: "launch")
            }
            // The global hotkey posts this; bring Commandem to the front from
            // wherever the user is (the callback can't touch SwiftUI directly).
            .onReceive(NotificationCenter.default.publisher(for: .commandemSummon)) { _ in
                CommandemApp.raiseOrOpen(openWindow, because: "summon")
            }
            .onReceive(NotificationCenter.default.publisher(for: .commandemOpenAdmiral)) { _ in
                AdmiralShortcutRoute.open(setCommand: { model.pendingWindowCommand = $0 },
                    raiseWindow: { CommandemApp.raiseOrOpen(openWindow, because: "admiral-shortcut") })
            }
            .onReceive(NotificationCenter.default.publisher(for: .commandemOpenApproval)) { note in
                let id = note.userInfo?["reference"] as? String ?? ""
                let project = note.userInfo?["project"] as? String ?? ""
                CommandemApp.raiseOrOpen(openWindow, because: "approval")
                Task { @MainActor in
                    let result = await CommandemExec.capture(
                        commandemPath: model.commandemPath, ["approvals", "--json"])
                    guard result.ok else {
                        model.flash("Could not recheck that approval; the live inbox is unchanged.")
                        return
                    }
                    if ApprovalNotificationRoute.contains(
                        Data(result.output.utf8), reference: id, project: project) {
                        model.pendingWindowCommand = "approvals"
                        // Then the exact chat: its card is pinned above the composer.
                        ChatTabRouting.open(
                            project: project,
                            preferenceKey: ApprovalNotificationRoute.preferenceKey(
                                Data(result.output.utf8), reference: id, project: project),
                            model: model)
                    } else {
                        model.flash("That approval is no longer pending.")
                    }
                }
            }
    }
}

// WindowFrameAutosaver makes the host NSWindow remember its size + position
// across launches. SwiftUI's Window scene doesn't reliably restore the frame
// for a menubar/LSUIElement app whose window is opened programmatically, so we
// set an explicit frame-autosave name on the underlying NSWindow -- AppKit then
// saves the frame on every change.
//
// The restore is done SYNCHRONOUSLY in viewDidMoveToWindow, not via a
// DispatchQueue.main.async hop: the async version restored the saved frame one
// runloop tick AFTER the window was already on screen at SwiftUI's default
// size, producing a visible "open small, then snap to the remembered frame"
// jump on every launch. Doing it the instant the view joins the window (and
// disabling animation) collapses that into one step so there's no visible
// resize.
// MainWindowRegistry tracks the app's main content windows (weakly) so the
// multi-window lifecycle can answer "is this the last one?" without touching
// NSWindow identifiers (SwiftUI owns those for restoration). It also carries
// the tray-minimize suspension: minimizing to tray HIDES windows rather than
// closing them, so the last-window chat teardown must not fire for that path.
@MainActor
final class MainWindowRegistry {
    static let shared = MainWindowRegistry()
    private let table = NSHashTable<NSWindow>.weakObjects()
    private weak var lastActiveWindow: NSWindow?
    private var observers: [NSObjectProtocol] = []
    // True while the app is minimized to the tray (windows hidden, not
    // closed): suppresses the last-window teardown until restore.
    var trayMinimized = false

    init() {
        let center = NotificationCenter.default
        observers.append(center.addObserver(
            forName: NSWindow.didBecomeKeyNotification, object: nil, queue: .main
        ) { [weak self] note in
            guard let w = note.object as? NSWindow else { return }
            MainActor.assumeIsolated {
                guard let self, self.table.contains(w) else { return }
                self.lastActiveWindow = w
            }
        })
        observers.append(center.addObserver(
            forName: NSWindow.willCloseNotification, object: nil, queue: .main
        ) { [weak self] note in
            guard let w = note.object as? NSWindow else { return }
            MainActor.assumeIsolated {
                self?.table.remove(w)
                if self?.lastActiveWindow === w { self?.lastActiveWindow = nil }
            }
        })
    }

    deinit {
        for observer in observers { NotificationCenter.default.removeObserver(observer) }
    }

    func add(_ w: NSWindow) {
        table.add(w)
        if w.isKeyWindow {
            lastActiveWindow = w
        }
    }
    func liveWindows() -> [NSWindow] {
        table.allObjects.filter { $0.isVisible || $0.isMiniaturized }
    }
    func first() -> NSWindow? { liveWindows().first }
    func isRegistered(_ w: NSWindow) -> Bool { table.contains(w) }
    /// Any main window still registered, visible or not. willClose removes a
    /// really closed window, so this is the "not closed" census.
    var hasRegisteredWindows: Bool { !table.allObjects.isEmpty }

    // Minimize-to-tray explicitly orders windows out, so visibility cannot
    // decide whether summon needs to create one. Keep the visibility census
    // above for lifecycle/diagnostics; activation also reuses hidden entries
    // until willClose removes them. Prefer the user's current/last key window
    // rather than NSHashTable order when independent main windows are open.
    func activationWindow() -> NSWindow? {
        let windows = table.allObjects
        if let key = windows.first(where: { $0.isKeyWindow }) { return key }
        if let lastActiveWindow, table.contains(lastActiveWindow) { return lastActiveWindow }
        return windows.first(where: { $0.isMainWindow })
            ?? liveWindows().first ?? windows.first
    }
}

// WindowConfigurator does the multi-window TABBING/registry setup only. It does
// NOT touch the window frame: SwiftUI's WindowGroup(id:) already persists +
// restores the frame natively under its PER-INSTANCE "<id>-AppWindow-N" key
// (which correctly tracks the user's resizes). An earlier manual
// setFrameAutosaveName/setFrameUsingName("commandem-main") FOUGHT that -- it
// restored a stale bare "commandem-main" (stuck at the default size) AFTER
// SwiftUI had restored the real frame, shrinking the window to the default on
// every relaunch (the "tiny window" bug). Removed; SwiftUI owns the frame.
private struct WindowFrameAutosaver: NSViewRepresentable {
    func makeNSView(context: Context) -> NSView { AutosaverView() }
    func updateNSView(_ nsView: NSView, context: Context) {}

    private final class AutosaverView: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            // Multi-window configuration, once per window: register with the
            // lifecycle registry (weak); native TAB merging is deliberately
            // OFF (owner, 2026-10-08). It shipped `.preferred` +
            // addTabbedWindow (the pathem model: Cmd+N lands as a tab, drag
            // out for a separate window), but every main window titles
            // itself "Commandem" with no per-window project/pane label, so
            // two tabs read as two copies of the app rather than two windows
            // -- confusing, not a bug. `.disallowed` keeps multi-window (Cmd+N
            // / File > New Window / the toolbar "+" still open additional,
            // independent windows); each just opens and stays separate
            // rather than merging into one tabbed window.
            guard let w = window else { return }
            MainActor.assumeIsolated {
                MainWindowRegistry.shared.add(w)
                w.tabbingMode = .disallowed
                // Also drop AppKit's own Show Tab Bar / Show Previous/Next
                // Tab Window-menu items; with tabbingMode disallowed above
                // they have nothing to act on anyway.
                NSWindow.allowsAutomaticWindowTabbing = false
            }
        }
    }
}

// WindowDragArea makes its region drag the window. The custom full-width top bar
// (CommandemWindowView.windowTopBar) replaces the standard draggable title bar, so
// its empty areas need to move the window; buttons drawn on top keep their own
// clicks (they're controls), while a click-drag on the bar background performs a
// window drag.
struct WindowDragArea: NSViewRepresentable {
    /// Receives the hosting NSWindow so the owning view can tell which window
    /// it is (independent windows: see WindowCommandRoute).
    var handle: WindowHandle? = nil
#if DEBUG
    var appTestDriverGeneration: UUID? = nil
#endif
    func makeNSView(context: Context) -> NSView {
        let view = DragNSView()
        view.handle = handle
#if DEBUG
        view.setAppTestDriverGeneration(appTestDriverGeneration)
#endif
        return view
    }
    func updateNSView(_ nsView: NSView, context: Context) {
        (nsView as? DragNSView)?.handle = handle
#if DEBUG
        (nsView as? DragNSView)?.setAppTestDriverGeneration(appTestDriverGeneration)
#endif
    }
    private final class DragNSView: NSView {
        var handle: WindowHandle? {
            didSet { MainActor.assumeIsolated { handle?.window = window } }
        }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            MainActor.assumeIsolated { handle?.window = window }
#if DEBUG
            GuidedAppTestDriverSlice.updateWindowBinding(generation: appTestDriverGeneration, view: self)
#endif
        }
#if DEBUG
        private var appTestDriverGeneration: UUID?
        func setAppTestDriverGeneration(_ generation: UUID?) {
            appTestDriverGeneration = generation
            GuidedAppTestDriverSlice.updateWindowBinding(generation: generation, view: self)
        }
#endif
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
private let commandemTitlebarBarID = NSUserInterfaceItemIdentifier("commandem-titlebar-bar")
// Floor for the accessory row's content-driven height (Coordinator.layout());
// a top-level constant because Coordinator is nested in a generic type, where
// Swift disallows static stored properties.
private let commandemTitlebarMinAccessoryHeight: CGFloat = 28

// Pure geometry for TitlebarBarAccessory.Coordinator.layout(), extracted so
// it's unit-testable without a real NSWindow (committee audit, 2026-10-07:
// three same-day attempts at this row's height/centering shipped with no
// regression test for the arithmetic itself). A free enum, not a member of
// Coordinator, because Coordinator is nested inside a generic type
// (TitlebarBarAccessory<L, C, T>) -- referencing it from a test would
// require specifying concrete L/C/T type parameters for no reason, since
// none of this math touches them.
enum TitlebarGeometry {
    /// The accessory container's height: fills the measured title-bar band
    /// when one is available, but never below the content's own natural
    /// height or the hard floor. titlebarHeight is 0 (the "no band measurement
    /// available" case) when the caller could not or chose not to measure the
    /// band -- see CommandemApp.swift's hasVisibleTabBar guard, which passes
    /// 0 here while a native window tab bar is visible rather than risk
    /// including the tab bar's own height in a value this function has no way
    /// to tell apart from the toolbar's.
    static func targetHeight(floor: CGFloat, contentHeight: CGFloat, titlebarHeight: CGFloat) -> CGFloat {
        max(floor, contentHeight, titlebarHeight)
    }

    /// The vertical anchor every hosted group centers on: the traffic
    /// lights' measured centerline, or the container's own center if the
    /// lights could not be measured (not yet placed in a window) or the
    /// measurement fell outside the container's own bounds (wrong window,
    /// a coordinate-space mismatch).
    static func anchorY(lightsMidY: CGFloat?, containerHeight: CGFloat) -> CGFloat {
        guard let y = lightsMidY, y > 0, y < containerHeight else { return containerHeight / 2 }
        return y
    }

    /// Where to place one hosted view's origin so it's centered on anchorY,
    /// clamped so it never renders outside the container (a view taller than
    /// the container, or an anchor near an edge, must not produce a negative
    /// origin or one past the bottom).
    static func contentOriginY(anchorY: CGFloat, contentHeight: CGFloat, containerHeight: CGFloat) -> CGFloat {
        min(max(0, anchorY - contentHeight / 2), max(0, containerHeight - contentHeight))
    }
}

struct TitlebarBarAccessory<L: View, C: View, T: View>: NSViewRepresentable {
    // The IsolatedHost keyed-update contract, applied here (the 2026-08-09
    // detail:Roadmap capture put 308 samples in AppKitPopUpAdaptor.updateNSView
    // under this accessory): update() used to reassign all three hosts'
    // rootViews on EVERY CommandemWindow body eval, re-syncing the trailing
    // 28-symbol menu's popup adaptor with per-item accessibility resolution
    // each time. `key` names every BY-VALUE input the sections display;
    // rootViews reassign only when it changes. A missed input means a stale
    // control until the next key change -- extend the key at the call site,
    // never revert to unconditional reassignment.
    let key: AnyHashable
    @ViewBuilder var leading: () -> L
    @ViewBuilder var center: () -> C
    @ViewBuilder var trailing: () -> T

    func makeCoordinator() -> Coordinator { Coordinator() }
    func makeNSView(context: Context) -> NSView {
        let probe = NSView()
        context.coordinator.lastKey = key
        DispatchQueue.main.async { [weak probe] in
            guard let win = probe?.window, win.styleMask.contains(.titled) else { return }
            context.coordinator.install(in: win, leading: leading(), center: center(), trailing: trailing())
        }
        return probe
    }
    func updateNSView(_ nsView: NSView, context: Context) {
        guard context.coordinator.lastKey != key else { return }
        context.coordinator.lastKey = key
        context.coordinator.update(leading: leading(), center: center(), trailing: trailing())
    }

    final class Coordinator {
        var lastKey: AnyHashable?
        private weak var window: NSWindow?
        private var container: TitlebarPassthroughView?
        private var leadingHost: NSHostingView<TitlebarDensityScope<L>>?
        private var centerHost: NSHostingView<TitlebarDensityScope<C>>?
        private var trailingHost: NSHostingView<T>?
        // Latest section roots and the density the hosts currently show. Widths
        // per density come from throwaway probe hosts (a live host's
        // fittingSize lags a density change), cached until the roots change.
        private var density: TitlebarDensity = .full
        private var roots: (L, C)?
        private var probeSizes: [Int: NSSize] = [:]
        private var observers: [NSObjectProtocol] = []

        func install(in win: NSWindow, leading: L, center: C, trailing: T) {
            if win.titlebarAccessoryViewControllers.contains(where: { $0.identifier == commandemTitlebarBarID }) { return }
            window = win
            win.titleVisibility = .hidden
            // The native title-bar backing is a separate neutral fill that
            // showed beside the sidebar's tinted header as a color step;
            // TitlebarBandFill paints the detail half of the band instead.
            win.titlebarAppearsTransparent = true

            // The starting height matters less than it looks -- layout() runs
            // synchronously below and re-asserts the real, content-driven
            // height before the window ever paints. minAccessoryHeight is just
            // a sane floor, not the fix (see layout()'s comment on why a
            // static constant was never enough here).
            let container = TitlebarPassthroughView(frame: NSRect(x: 0, y: 0, width: 1, height: commandemTitlebarMinAccessoryHeight))
            container.autoresizesSubviews = false
            roots = (leading, center)
            let lh = NSHostingView(rootView: TitlebarDensityScope(density: .full, content: leading))
            let ch = NSHostingView(rootView: TitlebarDensityScope(density: .full, content: center))
            let th = NSHostingView(rootView: trailing)
            for h in [lh, ch, th] {
                h.translatesAutoresizingMaskIntoConstraints = true
                container.addSubview(h)
            }
            let vc = NSTitlebarAccessoryViewController()
            vc.identifier = commandemTitlebarBarID
            vc.layoutAttribute = .leading
            vc.view = container
            win.addTitlebarAccessoryViewController(vc)
            self.container = container; leadingHost = lh; centerHost = ch; trailingHost = th
            layout()
            // Re-layout on window resize AND on sidebar-divider drags (the
            // NavigationSplitView's NSSplitView posts didResizeSubviews).
            observers.append(NotificationCenter.default.addObserver(
                forName: NSWindow.didResizeNotification, object: win, queue: .main) { [weak self] _ in self?.layout() })
            // SCOPED + COALESCED (sweep #2): observed with object:nil, ANY
            // NSSplitView in the process fired this -- the Files pane's
            // HSplitView, the Diff split, and every OTHER window's divider,
            // so dragging in window A relayouted B's titlebar too (N windows
            // -> N x the work, at 60-120Hz during a drag). Now: only splits
            // inside THIS window count, and a burst collapses to one layout
            // per runloop turn.
            observers.append(NotificationCenter.default.addObserver(
                forName: NSSplitView.didResizeSubviewsNotification, object: nil, queue: .main) { [weak self] note in
                    guard let self else { return }
                    guard let sv = note.object as? NSView,
                          sv.window === self.window else { return }
                    self.scheduleLayout()
                })
        }

        func update(leading: L, center: C, trailing: T) {
            roots = (leading, center)
            probeSizes.removeAll()
            leadingHost?.rootView = TitlebarDensityScope(density: density, content: leading)
            centerHost?.rootView = TitlebarDensityScope(density: density, content: center)
            trailingHost?.rootView = trailing
            // COALESCED (2026-08-02): this ran the full layout() -- three
            // NSHostingView.fittingSize forcing synchronous SwiftUI layout,
            // one of them a Menu -- on EVERY CommandemWindow body eval. The
            // sweep named it; I fixed only the notification half, and the
            // 21:48 chat freeze capture still shows
            // TitlebarBarAccessory.updateNSView on the wedged main thread.
            scheduleLayout()
        }

        // The container starts ~inset px in (just past the traffic lights) and
        // spans to near the right edge, so we can place each section by absolute
        // window-x (container-x = windowX - inset):
        //   left group  -> RIGHT-aligned to the sidebar's right edge
        //   palette     -> centered on the WINDOW
        //   right group -> pinned to the far RIGHT edge
        // scheduleLayout collapses a burst (a live drag posts continuously)
        // into ONE layout on the next runloop turn.
        private var layoutScheduled = false
        private func scheduleLayout() {
            guard !layoutScheduled else { return }
            layoutScheduled = true
            DispatchQueue.main.async { [weak self] in
                self?.layoutScheduled = false
                self?.layout()
            }
        }

        // The accessory row's height, like its width, is reasserted on every
        // layout() pass. CORRECTION (2026-10-07): phase 675 read AppKit's 52pt
        // accessory default as the cause of the tall top bar and shrank the
        // container (52 -> 40, then 40 -> 32). Neither changed the band:
        // the band's height is the window toolbar style's (now .unifiedCompact,
        // set on the WindowGroup), and the container is bottom-anchored inside
        // it, so each shrink only pushed the content below the traffic lights.
        // The container now fills the band and centers on the lights.

        private func layout() {
            guard let w = window?.frame.width,
                  let c = container, let lh = leadingHost, let ch = centerHost, let th = trailingHost else { return }
            // Measured, not assumed (committee audit, 2026-10-07): a prior
            // version hard-coded inset=78 as "the traffic-light gutter ==
            // the container's window-x origin", but .unifiedCompact placed
            // the container's real origin at 72 -- the hard-coded value
            // silently drifted 6pt off after the toolbar-style change above,
            // offsetting the search pill from true center. Read the
            // container's actual window-x origin directly, the same
            // convert-to-window pattern anchorY below already uses for the
            // vertical axis, with the old constant as a startup-only
            // fallback (before AppKit has placed the view in a window).
            let inset: CGFloat = {
                let x = c.convert(CGPoint.zero, to: nil).x
                return x > 0 && x < w ? x : 78
            }()
            let rightPad: CGFloat = 6
            let cw = max(1, w - inset - rightPad)
            th.setFrameSize(th.fittingSize)
            // Solve the placement first: it picks the density, and the live
            // hosts are sized from the probe measurements at that density.
            let sidebarEdge = sidebarRightEdge() ?? 260
            let placement = TitlebarPlacement.solve(
                windowWidth: w, inset: inset, sidebarEdge: sidebarEdge, rightWidth: th.frame.width,
                leftWidth: { self.probe($0, leading: true).width },
                centerWidth: { self.probe($0, leading: false).width })
            if placement.density != density, let roots {
                density = placement.density
                lh.rootView = TitlebarDensityScope(density: density, content: roots.0)
                ch.rootView = TitlebarDensityScope(density: density, content: roots.1)
            }
            lh.setFrameSize(probe(density, leading: true))
            ch.setFrameSize(probe(density, leading: false))
            let contentHeight = max(lh.frame.height, ch.frame.height, th.frame.height)
            // FILL the title bar, then center on the traffic lights (Mission 675
            // follow-up, 2026-10-07, measured with a probe + an owner
            // screenshot). The band's height belongs to the window's toolbar
            // style; this container is BOTTOM-anchored inside it. Shrinking the
            // container (52 -> 40 -> 32pt, the two earlier attempts) never made
            // the band shorter -- it only slid the content down below the
            // traffic lights' centerline (probe: container 914..946 in a 952pt
            // window with a 38pt bar, lights at 933, content center 930).
            //
            // hasVisibleTabBar (committee audit finding, same day): with 2+
            // native window tabs, `frame.height - contentLayoutRect.height`
            // measures the toolbar PLUS the tab bar together (this adapter
            // has no reliable way to read the tab bar's own height alone),
            // and nothing re-triggers layout() when a tab is added/removed --
            // so an unguarded fill would read a too-tall band once and never
            // shrink back. Falls back to the pre-fill, content-driven sizing
            // (TitlebarGeometry.targetHeight's titlebarHeight=0 path) in that
            // case: a smaller, safe degraded row rather than a wrong, growing one.
            let hasVisibleTabBar = window?.tabGroup?.isTabBarVisible ?? false
            let titlebarHeight = (!hasVisibleTabBar ? window.map { $0.frame.height - $0.contentLayoutRect.height } : nil) ?? 0
            let targetHeight = TitlebarGeometry.targetHeight(
                floor: commandemTitlebarMinAccessoryHeight, contentHeight: contentHeight, titlebarHeight: titlebarHeight)
            c.frame.size = NSSize(width: cw, height: targetHeight)
            let h = c.frame.height
            // Vertical anchor: the traffic lights' centerline in container
            // coordinates, the alignment native title-bar content follows.
            // Falls back to the container's center if the lights can't be read.
            var measuredLightsMidY: CGFloat?
            if let win = window, let b = win.standardWindowButton(.closeButton), let sv = b.superview {
                measuredLightsMidY = c.convert(NSPoint(x: 0, y: sv.convert(b.frame, to: nil).midY), from: nil).y
            }
            let anchorY = TitlebarGeometry.anchorY(lightsMidY: measuredLightsMidY, containerHeight: h)
            func midY(_ v: NSView) -> CGFloat {
                TitlebarGeometry.contentOriginY(anchorY: anchorY, contentHeight: v.frame.height, containerHeight: h)
            }
            // Left group: right edge sits a margin INSIDE the sidebar's right
            // edge (not flush -- flush overlaps the divider and reads as
            // spilling into the detail). Never tuck under the traffic lights.
            // The placement keeps the three groups apart (see TitlebarDensity.swift).
            lh.setFrameOrigin(NSPoint(x: placement.leftX, y: midY(lh)))
            // Palette: window center unless that would cover a neighbor.
            ch.setFrameOrigin(NSPoint(x: placement.centerX, y: midY(ch)))
            // Right group: far right edge (small margin).
            th.setFrameOrigin(NSPoint(x: placement.rightX, y: midY(th)))
        }

        // Natural size of the leading or center group at a density, measured on
        // a throwaway host and cached until the section roots change.
        private func probe(_ d: TitlebarDensity, leading: Bool) -> NSSize {
            let key = d.rawValue * 2 + (leading ? 0 : 1)
            if let s = probeSizes[key] { return s }
            guard let roots else { return .zero }
            let size: NSSize = leading
                ? NSHostingView(rootView: TitlebarDensityScope(density: d, content: roots.0)).fittingSize
                : NSHostingView(rootView: TitlebarDensityScope(density: d, content: roots.1)).fittingSize
            probeSizes[key] = size
            return size
        }

        // The sidebar's right edge in window-x: the first pane of the window's
        // outermost NSSplitView (NavigationSplitView is backed by one). Read from
        // AppKit because SwiftUI preferences don't cross the column boundary
        // reliably. nil if not found (collapsed sidebar / unexpected hierarchy).
        // The window's OUTERMOST NSSplitView, cached (sweep #2). Two costs
        // fixed: Array.removeFirst() made the BFS O(n^2) over the whole view
        // tree (every realized transcript row's backing views), and the
        // early-return was gated on `first.frame.width > 1` -- which FAILS
        // with the sidebar collapsed, so the walk never returned early and
        // traversed everything on every notification. Now: find the split
        // once (index-based BFS, no removeFirst), cache it weakly, and read
        // its geometry each layout -- collapsed or not.
        private weak var cachedSplit: NSSplitView?

        private func sidebarRightEdge() -> CGFloat? {
            if let sv = cachedSplit, sv.window === window,
               let first = sv.arrangedSubviews.first {
                return first.convert(NSPoint(x: first.bounds.maxX, y: 0), to: nil).x
            }
            guard let content = window?.contentView else { return nil }
            var queue: [NSView] = [content]
            var i = 0
            while i < queue.count {
                let v = queue[i]; i += 1
                if let split = v as? NSSplitView, split.arrangedSubviews.first != nil {
                    cachedSplit = split
                    guard let first = split.arrangedSubviews.first else { return nil }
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
    @Environment(\.titlebarDensity) private var density
    var action: () -> Void
    var body: some View {
        Button(action: action) {
            if let width = density.pillWidth {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass").font(.caption)
                    Text("Search projects or run a command").font(.caption).lineLimit(1)
                    Spacer(minLength: 12)
                    // The ⌘K shortcut hint lives in the .help tooltip below, not on
                    // the pill -- the inline glyph was low-legibility on the bar.
                }
                .foregroundStyle(.secondary)
                .padding(.horizontal, 10).padding(.vertical, Space.xs)
                .frame(width: width, height: 22)
                .background(Color.secondary.opacity(0.18), in: Capsule())
                .overlay(Capsule().strokeBorder(.secondary.opacity(0.3)))
                .contentShape(Capsule())
            } else {
                // Icon-only: the narrowest the title bar gets.
                Image(systemName: "magnifyingglass").font(.body)
                    .foregroundStyle(.secondary)
                    .frame(width: 28, height: 22)
                    .contentShape(Rectangle())
            }
        }
        .buttonStyle(.plain)
        .help("Command palette (⌘K) · Search projects or run a command")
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

struct CommandemApp: App {
    init() {
        // Stored trace switches: send stdout/stderr to diagnostics/trace-<date>.log.
        DebugSwitches.redirectOutputIfNeeded()
        WindowFocusEvidence.observe()
#if DEBUG
        if WindowReuseNativeProbe.requested {
            WindowReuseNativeProbe.prepare(model: model)
            return // before singleton, orphan ledger, defaults, accounts or services
        }
#endif
        // SINGLETON GUARD (must be first): if another Commandem instance already
        // holds the lock, this one is a redundant duplicate -- quit IMMEDIATELY,
        // before any scene/window is built, so there's no window flash. (Good
        // hygiene against an accidental double-launch; the 15-min focus-steal
        // itself was the snapshot harness activating, fixed separately.)
        InstanceGuard.quitIfDuplicate()
        if SeededDemoWorkspace.active {
            // The admitted full app owns its registry, preferences and lock,
            // but must not adopt processes or start owner/global services.
            SnapshotDelegate.dockModel = model
            signal(SIGPIPE, SIG_IGN)
            return
        }
        // Before anything else can possibly spawn a chat proxy (a restored
        // pane's own .task/.onAppear could auto-connect one as soon as the
        // first scene renders): clean up any chat process a CRASHED previous
        // instance left running. Must run here, synchronously, not later --
        // any chat THIS instance spawns first would itself be recorded in
        // the same ledger, and a reconciler running after that could not
        // tell "a leftover orphan" from "a chat I just started" apart.
        // See ChatProcessLedger's own doc comment for the full mechanism.
        // PRIMARY ONLY (2026-09-27 incident): SnapshotTests launches this
        // binary with COMMANDEM_SNAPSHOT, which bypasses the singleton lock
        // and runs BESIDE the live app. It then reconciled the live app's
        // ledger and SIGTERMed its open chat proxies -- every full
        // `swift test` (every Swift commit's pre-commit hook) stalled every
        // open chat. Only the lock holder can be sure no other instance owns
        // the ledger's entries.
        if InstanceGuard.isPrimary {
            LiveChatRelaunchRecovery.preparePrimaryLaunch()
            AppResponsivenessEvidence.start()
            // Mission m-60289f3a: MUST run before reconcileOrphansFromPrevious
            // Launch below, which would otherwise SIGTERM a transport-capable
            // orphan as a plain dead-owner -- correct for an ordinary chat,
            // premature for one this step might still adopt. A no-op when the
            // feature has never been armed (every entry's transportDir is nil).
            ChatTransportAdoption.reserveAdoptableEntries(
                commandemPath: ChatTransportAdoption.resolveCommandemPathForLaunch())
            ChatProcessLedger.reconcileOrphansFromPreviousLaunch()
        }
        LiveSoak.prepareHomeWidgets()

        // Carry saved prefs across the Commandem->Commandem key rename BEFORE any
        // @AppStorage("commandem.*") reads, so settings survive the rebrand.
        PrefsMigration.run()

        // One-time: forget persisted Diff tabs (the old forced pin default;
        // see ChatTabPrefs.migrateAwayFromDiffOnce). Before any view state
        // mints, so no pane resurrects the old default first.
        ChatTabPrefs.migrateAwayFromDiffOnce()

        // Expose the model to the Dock icon's context menu (DockMenu.swift):
        // right-click the Dock mascot -> attention/active projects, one-click
        // jump. Weak static, so this never extends the model's lifetime.
        SnapshotDelegate.dockModel = model
        // The Dock menu is synchronous, so warm its non-secret Profile names
        // once at launch. Reopening the menu then reflects every configured
        // account even if no chat pane or Profile manager has been opened.
        let dockModel = model
        Task { @MainActor in
#if DEBUG
            guard !OperationLiveFixture.active else { return }
#endif
            // Saved Claude choices load before unrelated account inspections.
            await ClaudeModelCatalog.shared.loadPersisted(account: AgentAccountPrefs.global(agent: "claude"))
            for provider in ["claude", "codex"] {
                let account = AgentAccountPrefs.global(agent: provider)
                Task { @MainActor in
                    await ChatProviderModels.refreshCatalogue(agent: provider, account: account,
                        commandemPath: dockModel.commandemPath)
                }
            }
            for provider in AgentAccountProfiles.supportedProviders {
                await AgentAccountProfiles.refresh(provider, commandemPath: dockModel.commandemPath)
            }
            // What each Claude/Codex profile bills (subscription or API
            // credits), for the profile menu. One account check per profile,
            // no model request; failures just leave the label off.
            for provider in AccountBillingStore.providers {
                await AccountBillingStore.refresh(
                    provider: provider,
                    accounts: AgentAccountProfiles.accounts(for: provider).map(\.name),
                    commandemPath: dockModel.commandemPath)
            }
        }

        // One pref, two surfaces: adopt settings.toml's default_mode +
        // focus_window into the app at launch and write mode changes back
        // through `commandem prefs` (see PrefsSync's header).
#if DEBUG
        if !OperationLiveFixture.active {
        PrefsSync.shared.start(commandemPath: { [weak model] in model?.commandemPath })
        }
#else
        PrefsSync.shared.start(commandemPath: { [weak model] in model?.commandemPath })
#endif

        // Ignore SIGPIPE process-wide. The chat proxy is a subprocess we
        // write user turns to over a pipe (CommandemChat.send/decide); if it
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
        // Fresh installs only: write the 2026-12-10 first-run defaults.
        FreshInstallDefaults.seedAtLaunch()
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
    // CONTENT views (CommandemWindowView, MenuContent, MenuBarLabel, CommandemCommands)
    // each @ObservedObject the model, so they still update live; only the scene
    // STRUCTURE stops churning.
    @State private var model = CommandemApp.makeModel()
    @MainActor private static func makeModel() -> CommandemModel {
        if let demo = SeededDemoWorkspace.context {
            let value = CommandemModel(notificationCenter: NotificationCenterStore(),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            value.commandemPath = demo.cli.path
            return value
        }
#if DEBUG
        if let fixture = OperationLiveFixture.configuration {
            let value = CommandemModel(notificationCenter: NotificationCenterStore(),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            value.commandemPath = fixture.cli.path
            return value
        }
#endif
        return CommandemModel()
    }
    @State private var stream: CommandemStream?

    // App-wide theme: appearance mode + accent, applied at the window root so
    // they reach every view. Read here in the @main App so a change re-themes
    // the whole app live.
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGen  // live theme reload

    private var themeColorScheme: ColorScheme? {
        _ = themeGen  // re-derive accent/scheme when a theme is imported/activated
        // An imported theme carries its own light/dark; honor it so the chrome
        // matches the terminal/editor. Else follow the appearance-mode pref.
        if let t = ThemeStore.current { return t.isDark ? .dark : .light }
        return AppearanceMode(rawValue: appearanceMode)?.colorScheme
    }
    private var themeAccent: Color? {
        // An imported theme's accent wins; else the accent pref.
        if let t = ThemeStore.current { return Color(hex: t.accent) }
        return AccentChoice(rawValue: accentName)?.color
    }

    private var demoDisclosure: some View { DemoWorkspaceDisclosure(part: .whole) }

    @ViewBuilder private var mainWindowContent: some View {
        if SeededDemoWorkspace.active {
#if DEBUG
            if ProcessInfo.processInfo.environment["COMMANDEM_HARBOR_LAYOUT_COMPARISON"] == "ordinary" {
                CommandemWindowView(model: model)
                    .overlay(alignment: .bottomTrailing) { demoDisclosure.fixedSize() }
            } else if ProcessInfo.processInfo.environment["COMMANDEM_HARBOR_LAYOUT_COMPARISON"] == "legacy" {
                // Isolated negative control for the old nested-navigation defect.
                VStack(spacing: 0) { demoDisclosure; CommandemWindowView(model: model) }
            } else if DemoWorkspaceDisclosure.comparison == "inset" {
                // Negative control for an outer inset covering project controls.
                CommandemWindowView(model: model)
                    .safeAreaInset(edge: .top, spacing: 0) { demoDisclosure }
            } else {
                CommandemWindowView(model: model)
            }
#else
            CommandemWindowView(model: model)
#endif
        } else {
#if DEBUG
        if WindowReuseNativeProbe.active {
            WindowReuseNativeProbeView(model: model)
        } else {
            CommandemWindowView(model: model)
        }
#else
        CommandemWindowView(model: model)
#endif
        }
    }

    var body: some Scene {
        // The main window is the PRIMARY scene (declared first) so the app is a
        // proper windowed Dock app: a standard title bar AND a real
        // top-of-screen menu bar. When MenuBarExtra was the primary scene,
        // SwiftUI treated this as a menu-bar-extra app -- the window rendered
        // chrome-less (panes ran up into the title bar) and no main menu bar
        // appeared. Window-first fixes both; the MenuBarExtra (tray icon) is
        // still installed at launch as the secondary scene.
        // WindowGroup (was the single-instance Window): Cmd+N opens another
        // window, each with its OWN @SceneStorage project selection, and the
        // window configurator below opts them into macOS native tabbing --
        // pathem-style PROJECT TABS with zero custom tab chrome (drag a tab
        // out for a real second window; one project per screen). Registry-
        // owned chat/terminal state is shared, so two windows on the same
        // project mirror the one live session (correct under @Observable).
        WindowGroup("Commandem", id: CommandemApp.windowID) {
            mainWindowContent
                .modifier(RenderWindowScope(role: "main"))
                .frame(minWidth: 900, minHeight: 560)
                .tint(themeAccent)
                .themedForeground()
                .preferredColorScheme(themeColorScheme)
                .onOpenURL { url in
#if DEBUG
                    WindowReuseNativeProbe.beforeURL(url)
#endif
                    WindowFocusEvidence.withRoute(.url(url), senderPID: WindowFocusEvidence.senderPID(for: .url)) {
                        handleCommandemURL(url)
                    }
                    // Mission 711 continuation: the Oct 8 fix above makes an
                    // EXISTING, already-settled window claim a later URL --
                    // verified by the isolated WindowReuseNativeProbe
                    // fixture's own "reuse" control. It does not cover a
                    // COLD launch that itself carries the URL (Dock menu /
                    // Shortcuts / a clicked or typed commandem:// link while
                    // the app isn't running). Reproduced there
                    // (native_relaunch_runner.py --expect fresh/relaunch,
                    // both arms, repeatably): two INDEPENDENT mechanisms can
                    // each open a main window for that SAME launch --
                    // SwiftUI's own "no scenes yet -> open a default
                    // WindowGroup instance" bootstrap, and
                    // .handlesExternalEvents's own "no existing scene claims
                    // this event -> create one" for the URL itself. Gated to
                    // run exactly once, shortly after the FIRST external URL
                    // this process ever handles: a window opened later
                    // (Cmd+N) and a SECOND url delivered to an app that has
                    // been running for a while are both untouched (the
                    // collapse step below is a no-op whenever there is only
                    // one live main window, which is the overwhelmingly
                    // common case this already-shipped reuse fix covers).
                    if !CommandemApp.didReconcileColdLaunchWindowRace {
                        CommandemApp.didReconcileColdLaunchWindowRace = true
                        DispatchQueue.main.asyncAfter(
                            deadline: .now() + CommandemApp.coldLaunchWindowRaceGrace
                        ) {
                            CommandemApp.collapseToNewestWindow(
                                registry: .shared, close: { $0.close() })
                        }
                    }
#if DEBUG
                    WindowReuseNativeProbe.afterURL(url, model: model)
#endif
                }
                // An EXISTING main window claims every external URL
                // (commandem://open/..., the Dock menu's project list, the
                // Shortcuts "Open project" intent -- all of which arrive via
                // NSWorkspace.open, i.e. from OUTSIDE the scene). Without
                // this, WindowGroup's default delivers each external event
                // by instantiating a NEW window (demo-capstone demo take 6,
                // 2026-10-08: two windows confirmed via CGWindowList after one
                // `open commandem://open/p1-demo`). Before native tab merging
                // was disabled (Mission 708) each stray window silently became
                // a second "Commandem" tab. With no main window open, the
                // scene still creates one, which is the wanted behavior.
                .handlesExternalEvents(preferring: ["*"], allowing: ["*"])
                // Multi-window tabbing/registry setup. The window FRAME is
                // persisted + restored by SwiftUI's WindowGroup(id:) natively
                // (per-instance "<id>-AppWindow-N" key) -- no manual autosave
                // here (it caused the stale-frame "tiny window" regression).
                .background(WindowFrameAutosaver())
        }
        .defaultSize(width: 1080, height: 680)
        // Compact unified toolbar: the title-bar band's HEIGHT is owned by the
        // window's toolbar style, not by TitlebarBarAccessory (Mission 675
        // follow-up, 2026-10-07). An owner screenshot measured the real window's
        // band at ~51pt -- the same as a browser's tab row -- while every resize
        // of the accessory container only moved its content down inside that
        // band. .unifiedCompact is the native ~38pt title bar, the actual lever.
        .windowToolbarStyle(.unifiedCompact)
        // The real macOS app menu bar (top of screen) -- the command palette and
        // the key dashboards, not just the window toolbar + the menubar dropdown.
        .commands { CommandemCommands(model: model) }

        // Real Settings scene: app menu "Settings…" + Cmd-comma + the window
        // toolbar gear + the palette all open this (previously the ONLY way
        // to reach preferences -- including the default chat model -- was a
        // submenu buried in the tray dropdown).
        Settings {
            SettingsWindowView(model: model)
                .modifier(RenderWindowScope(role: "settings"))
                .tint(themeAccent)
                .themedForeground()
                .preferredColorScheme(themeColorScheme)
        }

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
#if DEBUG
                    guard !WindowReuseNativeProbe.requested else { return }
#endif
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
                    guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }
                    if LiveSnapshot.savedViewsOnly {
                        model.projects = Snapshot.fixtureModel().projects
                        model.commandemPath = "/usr/bin/false"
                        return // fixture-only; no stream, daemon or account mutation
                    }
                    guard !CommandemApp.didStartServices else { return }
                    CommandemApp.didStartServices = true
                    if SeededDemoWorkspace.active {
                        let s = CommandemStream(model: model)
                        s.start()
                        stream = s
                        CommandemStream.active = s
                        #if DEBUG
                        if let demo = SeededDemoWorkspace.context, demo.simulation != nil {
                            Task { await SeededDemoSimulationProbe.run(model: model, demo: demo) }
                        }
                        #endif
                        return // no notifications, automation or login item; probe is separately admitted
                    }
                    // Ask for notification permission once + register the click
                    // handler, so attention notifications open Commandem instead
                    // of Script Editor. Safe no-op outside a real app bundle.
                    NotificationManager.shared.bootstrap()
                    let s = CommandemStream(model: model)
                    s.start()
                    stream = s
                    CommandemStream.active = s
                    // Keep the unified unread count alive even before the
                    // Notifications pane opens and while all windows are
                    // closed, so the Dock/menu-bar badges behave like Mail.
                    model.notificationCenter.start(model: model)
                    model.needsYouStore.startPolling(model: model)
                    // "Not for me" dismissals survive a relaunch: read the Go corpus
                    // once, off the main thread (AttentionFeedback.swift).
                    AttentionFeedback.shared.loadAcknowledged(commandemPath: model.commandemPath,
                                                              onFailure: { model.flash($0) })
                    // Render-storm watchdog (POLARIS_TRACE_RENDERS=1; no-op
                    // otherwise). Real-time surface is a background osascript
                    // notification (fires even while main is pegged); the flash
                    // is the in-app echo, shown once the main thread frees.
                    // Before anything else: a crash during AppKit layout
                    // otherwise reports only AppKit frames, naming no pane and
                    // no mode (the 2026-08-21 04:04 report).
                    RenderWatch.installExceptionLogger()
                    InputDiagnostics.shared.install()
                    RenderWatch.startDefaultsTrace()
                    // Lag instruments: 5-minute memory samples and >=250 ms stalls,
                    // appended off main to <support>/diagnostics/ (LagInstruments.swift).
                    let diagnosticsDir = RenderWatch.diagnosticsRoot(
                        env: ProcessInfo.processInfo.environment, resolved: ThemeStore.supportDir,
                        temp: FileManager.default.temporaryDirectory, pid: ProcessInfo.processInfo.processIdentifier)
                        .appendingPathComponent("diagnostics", isDirectory: true)
                    // Dev mode only (COMMANDEM_DEV=1 or `prefs dev_mode true`), read once.
                    let devModePath = model.commandemPath
                    Task.detached {
                        await DevMode.configureAtLaunch(commandemPath: devModePath)
                        LagCapture.startLoggersIfDevMode(diagnosticsDir: diagnosticsDir)
                    }
                    RenderWatch.start { recorder, rate in
                        model.flash("\u{26A0} \(recorder.view) render storm (\(rate)x/s), pane=\(recorder.context.pane) window=\(recorder.context.window). See Console.")
                    }
                    // Staleness watch: a rebuild landing under a long-running
                    // process used to be invisible (nine hours of it, once).
                    // The menu gains a persistent "Relaunch to update" item;
                    // the flash is the one-time announcement.
                    AppUpdateWatch.start {
                        model.updateObservationRevision = AppUpdateWatch.observationRevision()
                        model.updateAvailable = true
                        model.flash("\u{2191} New build installed. Relaunch to update.")
                    }
                    // A background build that FAILED is the other way to be
                    // running stale code; surface it at launch, not only on
                    // the next activation.
                    AppUpdateWatch.recheckHookBuild(model)
                    // Per-account usage for the footer menu and Home: read
                    // from caches on a timer and on activation, never on a click.
                    AccountUsageStore.shared.start { model.commandemPath }
                    SquadronStore.shared.start { model.commandemPath }
                    // App-wide progress watcher (phase 322): completion
                    // follow-up + a periodic FREE status ping on the
                    // AutoContinue cadence, independent of any open pane.
                    ProgressWatch.start(model: model)
                    // Operator-note delivery (phase 178): drain `commandem
                    // announce`'s staged notes into live chats (write-through)
                    // or non-live composers (pendingDraft). App-lifetime poll,
                    // independent of any open pane; see AnnounceWatch.
                    NamedAnnounceWatch.commandemPathProvider = { [weak model] in model?.commandemPath }
                    AnnounceWatch.start()
                    // The Admiral's Lookout wakes: poll `commandem admiral`
                    // off the main thread and deliver each wake once to the
                    // Admiral tab (cursor and switch live in Go state).
                    AdmiralWakeWiring.install(model: model)
                    // Export Loadouts for the Go resolver (squadron templates).
                    Task.detached(priority: .utility) { LoadoutExport.syncToSupportDir() }
                    // The poll above fires at most ONCE per process by design
                    // (staleness cannot un-happen), which makes it a single
                    // point of failure: miss that one firing and the app never
                    // mentions it again, so the user keeps running old code --
                    // the exact nine-hour incident this was built to prevent,
                    // and what happened repeatedly today across several
                    // installs. So ALSO re-check whenever the app is
                    // reactivated. One stat, idempotent, and it means the
                    // answer is refreshed every time the user comes back to
                    // the app rather than never.
                    NotificationCenter.default.addObserver(
                        forName: NSApplication.didBecomeActiveNotification,
                        object: nil, queue: .main) { _ in
                            MainActor.assumeIsolated {
                                AppUpdateWatch.recheck(model)
                                refreshAgentAccountsOnActivation(model)
                            }
                    }
                    // Honor the initial opt-in; re-point the login item if the
                    // bundle moved (e.g. into /Applications). Never re-enables a
                    // user who turned it off.
                    LoginItem.reconcileAtLaunch()
                }
                // Open the main window once at launch. openWindow is a View
                // environment action (not available on App / the label
                // directly), so an invisible helper carries it.
                .background(LaunchWindowOpener(model: model))
        }
        .menuBarExtraStyle(.menu)
    }

    static let windowID = "commandem-main"

    // didOpenAtLaunch guards the one-shot auto-open (LaunchWindowOpener): the
    // menubar label re-renders on every badge change, so without this the
    // window would re-focus repeatedly. Static = once per process launch.
    static var didOpenAtLaunch = false

    // raiseOrOpen brings an existing main window to the front, or opens one if
    // none remains registered. Under WindowGroup a bare openWindow(id:) SPAWNS a new
    // window every call -- so the tray "Open", the summon hotkey, and the
    // launch opener all route here to get raise-don't-duplicate semantics
    // (Cmd+N remains the explicit "another window/tab" gesture).
#if DEBUG
    /// Presence is deliberate: an invalid fixture marker must not fall back to
    /// foreground activation before LiveSnapshot's existing validator refuses it.
    static func capturePresentationRequested(savedViewsOnly: Bool, marker: String?) -> Bool {
        savedViewsOnly && marker != nil
    }
#endif

    static func raiseOrOpen(_ openWindow: OpenWindowAction, because reason: StaticString,
                            file: StaticString = #fileID, line: UInt = #line) {
        WindowFocusEvidence.withRoute(.named(reason), file: file, line: line) {
            presentMainWindow(openWindow)
        }
    }

    private static func presentMainWindow(_ openWindow: OpenWindowAction) {
        // The live-snapshot harness on the host never activates the app or
        // takes key focus (owner directive 2026-11-28); a VM opts back in
        // with COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1.
        if LiveSnapshot.noActivate {
            raiseOrOpen(registry: .shared, prepare: {}, raise: { _ in }, open: {
                openWindow.requestMainWindow(because: "raise-main-window")
            }, activate: {}, capturePresentation: true,
                showWithoutActivation: { $0.requestFocus(.orderFrontRegardless, because: "snapshot-capture") })
            return
        }
        if SeededDemoWorkspace.active {
            raiseOrOpen(registry: .shared, prepare: {}, raise: { _ in }, open: {
                openWindow.requestMainWindow(because: "raise-main-window")
            }, activate: {}, capturePresentation: true,
                showWithoutActivation: { $0.requestFocus(.orderFront, because: "seeded-demo") })
            return
        }
#if DEBUG
        if capturePresentationRequested(savedViewsOnly: LiveSnapshot.savedViewsOnly,
                marker: ProcessInfo.processInfo.environment["COMMANDEM_CHAT_TAB_REDESIGN_CAPTURE"]) {
            raiseOrOpen(registry: .shared, prepare: {}, raise: { _ in }, open: {
                // SwiftUI owns cold scene creation. Avoid explicit AppKit focus
                // requests here; the actual scene's focus behavior needs capture.
                openWindow.requestMainWindow(because: "raise-main-window")
            }, activate: {}, capturePresentation: true,
                showWithoutActivation: { $0.requestFocus(.orderFront, because: "saved-view-capture") })
            return
        }
#endif
        raiseOrOpen(registry: .shared, prepare: {
            if NSApp.activationPolicy() != .regular {
                NSApp.setActivationPolicy(.regular)
                NSApp.unhide(nil)
            }
        }, raise: { DockReopen.bringForward($0) }, open: {
            openWindow.requestMainWindow(because: "raise-main-window")
        }, activate: { NSApp.requestActivation(because: "raise-main-window") })
    }

    // Production window choice with injectable AppKit effects: fixture tests
    // exercise this seam without activating the app or creating visible windows.
    static func raiseOrOpen(registry: MainWindowRegistry, prepare: () -> Void,
                            raise: (NSWindow) -> Void, open: () -> Void,
                            activate: () -> Void, capturePresentation: Bool = false,
                            showWithoutActivation: (NSWindow) -> Void = { _ in }) {
        registry.trayMinimized = false
        if capturePresentation {
            if let window = registry.activationWindow() {
                showWithoutActivation(window)
            } else {
                open()
            }
            return
        }
        prepare()
        if let w = registry.activationWindow() {
            raise(w)
        } else {
            open()
        }
        activate()
    }

    // Mission 711 continuation (see the .onOpenURL call site above for the
    // trigger/mechanism). didReconcileColdLaunchWindowRace is the SAME
    // one-shot-per-process-launch idiom as didOpenAtLaunch/didStartServices
    // just above: the guard lives at the call site, not inside the pure
    // function below, so the collapse step stays unit-testable in
    // isolation the same way raiseOrOpen's injectable-effects seam is.
    static var didReconcileColdLaunchWindowRace = false
    // Generous margin over the race's measured settling time (both windows
    // already registered within 400ms in every isolated-fixture
    // reproduction) without being so long a user could notice a stray
    // window lingering.
    static let coldLaunchWindowRaceGrace: TimeInterval = 0.75

    // Pure collapse step: fixture tests exercise this seam directly (same
    // injectable-effects pattern as raiseOrOpen above) without creating
    // visible windows. A no-op whenever at most one main window is live --
    // the overwhelmingly common case the Oct 8 .handlesExternalEvents fix
    // already covers correctly. Content is STATE-SHARED (one CommandemModel
    // for every window), so which NSWindow object survives is immaterial;
    // keeping the highest windowNumber keeps whichever was created LAST.
    static func collapseToNewestWindow(registry: MainWindowRegistry, close: (NSWindow) -> Void) {
        let live = registry.liveWindows()
        guard live.count > 1, let survivor = live.max(by: { $0.windowNumber < $1.windowNumber })
        else { return }
        for window in live where window !== survivor { close(window) }
    }

    // didStartServices guards the one-shot service startup (stream + login-item
    // reconcile + focus logger) against the same label-recreation churn. Without
    // it, reconcileAtLaunch re-registered the login item every ~15 min, spawning
    // duplicate app instances. Static = once per process launch.
    static var didStartServices = false

    // The tray glyph: the "fleet dispatch" brand mark -- a solid hub disc with
    // six ARROWHEADS radiating outward (command dispatched to the fleet),
    // matching the app icon (Tools/iconGen.swift, where the hub is the full
    // color wheel) and the website favicon. Monochrome because macOS template
    // images are system-recolored for the active menu bar. Replaced the
    // Commandem-era polar bear in the rename.
    static let commandGlyph: NSImage = {
        let s: CGFloat = 18
        let img = NSImage(size: NSSize(width: s, height: s), flipped: false) { _ in
            NSColor.black.set() // template -> recolored by the menu bar
            let c = NSPoint(x: s / 2, y: s / 2)
            let orbit: CGFloat = 6.0, aLen: CGFloat = 2.8, aHalfW: CGFloat = 1.35
            let hub: CGFloat = 3.0
            let tipR = orbit + aLen * 0.55, baseR = orbit - aLen * 0.45
            for i in 0..<6 {
                let a = CGFloat(i) * .pi / 3
                let dx = cos(a), dy = sin(a)
                let px = -dy, py = dx
                let tri = NSBezierPath()
                tri.lineJoinStyle = .round
                tri.lineWidth = 0.8
                tri.move(to: NSPoint(x: c.x + tipR * dx, y: c.y + tipR * dy))
                tri.line(to: NSPoint(x: c.x + baseR * dx + aHalfW * px, y: c.y + baseR * dy + aHalfW * py))
                tri.line(to: NSPoint(x: c.x + baseR * dx - aHalfW * px, y: c.y + baseR * dy - aHalfW * py))
                tri.close()
                tri.fill(); tri.stroke()
            }
            NSBezierPath(ovalIn: NSRect(x: c.x - hub, y: c.y - hub, width: 2 * hub, height: 2 * hub)).fill()
            return true
        }
        img.isTemplate = true
        return img
    }()

    private func handleCommandemURL(_ url: URL) {
        // BELT for the chat copy control: the per-block copy link is
        // commandem-chat://copyblock/N, handled in the transcript's text-view
        // delegate -- but NSTextView.delegate is WEAK, so an occasional miss
        // let the click reach the OS, which has no app for the (until now
        // UNREGISTERED) commandem-chat scheme -> "There is no application set
        // to open the URL commandem-chat://copyblock/0" (field report
        // 2026-08-22). Registering the scheme (Info.plist) routes those misses
        // here instead; copy the payload so it Just Works, no OS prompt.
        if url.scheme == "commandem-chat" {
            if url.host == "copyblock",
               let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
               let payload = TranscriptDoc.copyPayload(i) {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(payload, forType: .string)
                model.flash("Copied")
            }
            return // never let a commandem-chat link fall through to the OS
        }
        // commandem://diagnostics/capture-window -- capture the WindowServer's
        // composed pixels to a private diagnostic PNG. A permission-free
        // cacheDisplay fallback is accepted only when its sampled coverage is
        // complete enough to avoid the false black/white blocks reproduced on
        // 2026-09-28.
        if WindowDiagnosticRoute.isCapture(url) {
            do {
                let result = try WindowSelfCapture.captureLatest()
                let coverage = Int(result.opaqueFraction * 100)
                model.flash("Captured \(result.source.description) diagnostics (\(coverage)% coverage): \(result.url.lastPathComponent)")
            } catch {
                model.flash(UserErrorText.describe(error, fallback: "Couldn't capture window diagnostics."))
            }
            return
        }
        // commandem://staff/launch?intent=<id> -- the Admiral's seat launch. The id only
        // points at the intent file the Go verb wrote; never activates the app.
        if StaffLaunchRouter.isStaffLaunch(url) {
            StaffLaunchRouter.handle(url, root: ThemeStore.supportDir, starter: UnwiredStaffSeatStarter(),
                                     notice: { model.flash($0) })
            return
        }
        // commandem://relaunch -- the scriptable twin of the Relaunch button. Same
        // admission and chat pause; writes diagnostics/relaunch-receipt.json that
        // the new process completes with its pid and start time.
        if RelaunchRoute.isRelaunch(url) {
            AppUpdateWatch.relaunchFromURL()
            return
        }
        // commandem://diagnostics/input-state -- appends one input-state record
        // plus a window capture; works with no menus (Mission 1150).
        if WindowDiagnosticRoute.isInputState(url) {
            InputDiagnostics.shared.record(reason: "manual", capture: true) { result in
                switch result {
                case .success: model.flash("Input state recorded: diagnostics/input-state.log")
                case .failure(let error): model.flash(UserErrorText.describe(error, fallback: "Could not record input state."))
                }
            }
            return
        }
        // commandem://install?kind=...&slug=... -- opens Discover's review pane.
        // Never installs; the owner's click on the pane does.
        if InstallLinkRouter.isInstallURL(url) {
            InstallLinkRouter.route(url, model: model)
            NSApp.requestActivation(because: "url.install")
            return
        }
        // commandem://roadmap/<project>/<m-id|n> -- durable Mission deep link,
        // retaining the positional alias for older links.
        if url.scheme == "commandem", url.host == "roadmap" {
            if let request = MissionWindowRequest.from(url: url) {
                MissionWindowController.shared.open(request, model: model)
                return
            }
            let parts = Array(url.pathComponents.dropFirst()) // drop the leading "/"
            guard let project = parts.first, !project.isEmpty else { return }
            let vs = ChatRegistry.shared.viewState(for: project)
            vs.tab = .roadmap
            if parts.count >= 2 {
                let token = parts[1]
                if token.hasPrefix("m-") {
                    vs.roadmapFocus = TranscriptDoc.RoadmapRef(missionID: token)
                } else if let n = Int(token), n >= 1 {
                    vs.roadmapFocus = TranscriptDoc.RoadmapRef(mission: n)
                }
            }
            model.navigate(to: project, reason: "opened a mission ref via commandem:// link")
            return
        }
		if url.scheme == "commandem", url.host == "experiments" {
			let encoded = url.pathComponents.dropFirst().joined(separator: "/")
			let suite = encoded.removingPercentEncoding ?? encoded
			if !suite.isEmpty { UserDefaults.standard.set(suite, forKey: "commandem.experimentsSuite") }
			model.pendingWindowCommand = "experiments"
			NSApp.requestActivation(because: "url.experiments")
			return
		}
        if url.scheme == "commandem", url.host == "replay",
           let runID = url.pathComponents.dropFirst().first, !runID.isEmpty {
            model.pendingReplayRunID = runID
            model.pendingReplayCompareID = URLComponents(url: url, resolvingAgainstBaseURL: false)?
                .queryItems?.first(where: { $0.name == "compare" })?.value
            model.pendingWindowCommand = "replay"
            NSApp.requestActivation(because: "url.replay")
            return
        }
        // commandem://usage[/<project>] -- the Usage pane, optionally scoped.
        if url.scheme == "commandem", url.host == "usage" {
            let project = url.pathComponents.dropFirst().joined(separator: "/")
            model.pendingUsageProject = project.isEmpty ? nil : project
            model.pendingWindowCommand = WorkPane.usage.command
            NSApp.requestActivation(because: "url.usage")
            return
        }
        if url.scheme == "commandem", url.host == "debrief",
           let runID = url.pathComponents.dropFirst().first, !runID.isEmpty {
            model.openDebrief(runID: runID)
            NSApp.requestActivation(because: "url.debrief")
            return
        }
        if url.scheme == "commandem", url.host == "context" {
            let parts = url.pathComponents.dropFirst()
            guard let owner = parts.first, !owner.isEmpty else { return }
            model.pendingContextOwner = owner
            model.pendingContextTurn = parts.count > 1 ? Int(parts[1]) : nil
            model.pendingWindowCommand = "context"
            NSApp.requestActivation(because: "url.context")
            return
        }
        if url.scheme == "commandem", url.host == "inbox" {
            let parts = Array(url.pathComponents.dropFirst())
            guard parts.count == 2, parts[0] == "privacy-recovery",
                  PrivacyRecoveryDescriptor.isEpisodeID(parts[1]) else { return }
            model.openPrivacyRecovery(parts[1])
            NSApp.requestActivation(because: "url.inbox")
            return
        }
        // commandem://chat/open?lane=<@name|lane key|provider@UUID> -- select the
        // lane's project and focus its chat tab; a gone lane flashes "not found".
        if CLIChatOpenRoute.handle(url, model: model) { return }
        if ChatOpenRoute.isChatOpen(url) {
            if let ref = ChatOpenRoute.laneRef(url) {
                ChatOpenRoute.open(ref: ref, model: model)
                NSApp.requestActivation(because: "url.chat.open")
            } else {
                model.flash("That chat link names no lane.")
            }
            return
        }
        guard url.scheme == "commandem", url.host == "open" else { return }
        let project = url.pathComponents.dropFirst().joined(separator: "/")
        guard !project.isEmpty else { return }
        // An external link can move the selection with no click inside the
        // app -- name the cause when the window consumes it (the 2026-08-09
        // silent-navigation report).
        model.navigate(to: project, reason: "opened via commandem:// link")
    }

}

enum WindowDiagnosticRoute {
    static func isInputState(_ url: URL) -> Bool {
        url.scheme == "commandem"
            && url.host == "diagnostics"
            && url.pathComponents.dropFirst().first == "input-state"
    }
    static func isCapture(_ url: URL) -> Bool {
        url.scheme == "commandem"
            && url.host == "diagnostics"
            && url.pathComponents.dropFirst().first == "capture-window"
    }
}

enum ApprovalNotificationRoute {
    /// The chat tab a pending approval names, from the rechecked approvals JSON.
    static func preferenceKey(_ data: Data, reference: String, project: String) -> String? {
        guard let approvals = try? JSONDecoder().decode([ApprovalItem].self, from: data) else { return nil }
        return approvals.first {
            $0.id == reference && (project.isEmpty || $0.project == project)
        }?.preference_key
    }

    static func contains(_ data: Data, reference: String, project: String) -> Bool {
        guard !reference.isEmpty,
              let approvals = try? JSONDecoder().decode([ApprovalItem].self, from: data) else {
            return false
        }
        return approvals.contains {
            $0.id == reference && (project.isEmpty || $0.project == project)
        }
    }
}

// MenuBarLabel is the tray icon + "needs you" badge, split into its own
// @ObservedObject view so it updates on model changes WITHOUT re-evaluating the
// App's scene body. That separation is the focus-steal fix (see the App's
// `model` declaration): the App owns the model via @State (no observation), so a
// background attention/badge change refreshes THIS view alone and never
// re-asserts the Window scene to the front.
// Not `private`: MascotMoodUpdateTests hosts this view directly (off-screen,
// the same NSHostingView technique Snapshot.swift uses) to prove the mood ->
// Dock/tray icon wiring actually fires on a real SwiftUI render pass, not
// just that MascotDock's own coalescing state machine is internally
// consistent. Still not `public` -- test visibility only, like
// `MenuBarMascotIcon` below.
struct MenuBarLabel: View {
    let model: CommandemModel
    // Leaf clock only. Tests may supply a controlled instant/short interval;
    // production reevaluates off render every 15s and publishes only a change.
    var moodNow: () -> Date = Date.init
    var moodRefreshInterval: Duration = .seconds(15)
    @State private var resolvedMood: BearMood?
    // Tray glyph size in points. The macOS menu bar gives ~22pt of usable
    // height, so that is the ceiling; 18 (the old fixed value) left it reading
    // small against neighbouring apps' icons. Adjustable because "big enough"
    // is a per-display, per-eyesight judgement, not something to hard-code.
    @AppStorage("commandem.trayIconSize") private var trayIconSize: Int = 20
    private var notificationCount: Int {
        model.notificationCount
    }

    var body: some View {
        let observedMood = bearMood(model, now: moodNow())
        Label { Text(badgeText(model)) } icon: { menubarIcon(mood: resolvedMood ?? observedMood) }
            // TRAY layout-pass beacon (field wedge 39): the MenuBarExtra is
            // its own graph -- invisible to every window/pane site.
            .background(LayoutBeaconProbe(counter: .tray))
            // Drive the live Dock icon from the same mood. This view already
            // refreshes on every model change (and never re-asserts the window),
            // so it is the right place to keep the Dock face in sync.
            //
            // MoodLog.bodyObserved fires ONLY here, in the real running app's
            // onChange closure -- never from MascotMoodUpdateTests, which
            // calls MascotDock.apply directly or hosts this view off-screen
            // and asserts on appliedForTesting. So a `body-onchange` line in
            // mood_updates.log is direct, in-the-field proof that
            // MenuBarExtra's real label body re-evaluated and observed the
            // new mood -- the one fact the off-screen test cannot establish
            // (2026-10-12 audit of bcadd837). If the owner still sees a
            // frozen tray/Dock icon after this lands and the log shows NO
            // body-onchange line across a real mood change, the mechanism is
            // MenuBarExtra's private AppKit bridge failing to re-render this
            // view at all; if the line IS there but the corresponding `dock`
            // line never shows `applied-*`, the mechanism is in MascotDock's
            // own coalescing; if both show up correctly, the remaining
            // mechanism is the status item not repainting a changed image.
            .onChange(of: observedMood) { _, mood in
                adoptMood(mood, now: moodNow())
            }
            .onChange(of: notificationCount) { _, count in
                DockTile.apply(badge: count > 0 ? "\(count)" : nil)
            }
            .onAppear {
                adoptMood(observedMood, now: moodNow(), force: true)
                DockTile.apply(badge: notificationCount > 0 ? "\(notificationCount)" : nil)
            }
            .task {
                while !Task.isCancelled {
                    do { try await Task.sleep(for: moodRefreshInterval) }
                    catch { return }
                    guard !Task.isCancelled else { return }
                    let now = moodNow()
                    adoptMood(bearMood(model, now: now), now: now)
                }
            }
    }

    @MainActor
    private func adoptMood(_ mood: BearMood, now: Date, force: Bool = false) {
        guard force || resolvedMood != mood else { return }
        if resolvedMood != mood { resolvedMood = mood }
        MoodLog.bodyObserved(mood, contributors: moodContributors(mood, model: model, now: now))
        MascotDock.apply(mood)
    }

    private func menubarIcon(mood: BearMood) -> some View {
        // The mascot's FACE as a monochrome template, its expression following
        // the app state (resting quiet, smiling while agents run, wide-eyed on
        // attention, asleep offline). Adaptive, alerts-only: the template
        // follows the menu bar for the ambient states and takes an intentional
        // color ONLY for the states that want your eyes (attention, approvals,
        // chat waiting). A forced color on the ambient path resolves against the
        // APP's scheme, not the menu bar's, so only the un-tinted template
        // adapts correctly. Setting the tray also drives the live Dock icon.
        // Clamped to the menu bar's usable height: the drawing is fully
        // proportional (tray form zooms 1.72x around the content center, antenna
        // tip lands at ~1004 of 1024), so a larger canvas scales cleanly and
        // never clips -- but a glyph taller than the bar would be scaled down or
        // cropped by AppKit, so 22 is the ceiling.
        let px = CGFloat(min(max(trayIconSize, 14), 22))
        return MenuBarMascotIcon(
            mood: mood,
            pointSize: px,
            notificationCount: notificationCount)
            // MenuBarExtra hosts its label through a different AppKit bridge
            // than an ordinary window (there is no public API to drive that
            // bridge's redraw directly, and it cannot be exercised by an
            // off-screen NSHostingView test -- see MascotMoodUpdateTests'
            // header for what WAS proven: body re-renders and MascotDock.apply
            // runs correctly end-to-end). `Image(nsImage:)` changing to a
            // different cached NSImage, with the SwiftUI view's STRUCTURAL
            // shape unchanged, is the known class of MenuBarExtra content that
            // AppKit's status-item bridge is reported not to reliably repaint
            // without a forced identity change. `.id` makes every mood change
            // a brand-new view instance rather than an in-place content update,
            // the standard workaround for that class. Keyed on the resolved
            // expression (not raw mood) so an unrelated field change (e.g. an
            // attention COUNT with the same alert expression) does not force
            // a redundant identity churn.
            .id(MascotExpr.from(mood))
    }

    private func badgeText(_ m: CommandemModel) -> String {
        // The same deduplicated count shown on the in-app bell and Dock.
        let n = m.notificationCount
        return n == 0 ? "" : "\(n)"
    }
}

// The actual near-the-clock glyph, extracted so the 14/18/22pt notification
// treatment can be snapshot-tested at its real sizes. The number remains in
// MenuBarLabel's text; this red dot is the fast peripheral signal the text-only
// count lacked.
struct MenuBarMascotIcon: View {
    let mood: BearMood
    let pointSize: CGFloat
    let notificationCount: Int

    static func dotDiameter(for pointSize: CGFloat) -> CGFloat {
        min(6, max(4.5, pointSize * 0.28))
    }

    var body: some View {
        ZStack {
            mascotLayers
            if notificationCount > 0 {
                Circle()
                    .fill(Color.red)
                    .overlay(Circle().stroke(Color.white, lineWidth: 0.75))
                    .frame(width: Self.dotDiameter(for: pointSize),
                           height: Self.dotDiameter(for: pointSize))
                    .offset(x: pointSize * 0.34, y: -pointSize * 0.34)
                    .accessibilityHidden(true)
            }
        }
        .frame(width: pointSize, height: pointSize)
    }

    @ViewBuilder private var mascotLayers: some View {
        let expr = MascotExpr.from(mood)
        // TWO LAYERS (2026-08-16). The template carries face+stalk and the
        // original-colour bulb rides on top so macOS can still recolour the
        // face for the current menu-bar appearance.
        let face = Image(nsImage: MascotFace.image(expr, form: .tray, px: pointSize))
            .renderingMode(.template)
        let bulb = Image(nsImage: MascotFace.image(expr, form: .trayBulb, px: pointSize))
            .renderingMode(.original)
        switch mood {
        case .quiet, .working, .proud, .waitingInput:
            ZStack { face; bulb }
        case .offline:
            ZStack { face; bulb }.opacity(0.5)
        case .attention, .approvals, .failed:
            ZStack { face.foregroundStyle(mood.tint); bulb }
        }
    }
}

struct MenuContent: View {
    let model: CommandemModel
    @Environment(\.openWindow) private var openWindow
    @State private var loginItemError: String?
    @AppStorage(ChatModePrefs.defaultKey) private var defaultMode = "default"
    @AppStorage(ChatModelPrefs.defaultKey) private var defaultModel = "default"
    @AppStorage(ChatEffortPrefs.defaultKey) private var defaultEffort = "default"
    @AppStorage(AgentModelPreferences.key) private var agentModelCatalog = ""
    @AppStorage(ChatAppearancePrefs.colorKey) private var bubbleColor = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) private var chatFontDesign = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) private var chatFontSize = "100"
    @AppStorage(ChatAppearancePrefs.speedKey) private var animationSpeed = "Normal"
    @AppStorage(ChatBackgroundCatalog.key) private var chatBackground = "none"
    // App-wide theme prefs (also read in the @main App to re-theme live).
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemePrefs.presetKey) private var themePreset = "system"
    @AppStorage(StatusPalette.styleKey) private var statusStyle = StatusPalette.style.rawValue

    var body: some View {
        // Status header - Docker's "● Docker Desktop is running": a
        // non-interactive row with a colored dot. A Circle() shape
        // (not an SF symbol) so the green/orange fill survives NSMenu's
        // template tinting.
        let mood = bearMood(model)
        AdmiralTrayMenuItem()
        Divider()
        Label {
            Text(mood.isQuiet
                ? (model.streamConnected ? "Commandem is running" : "Commandem is reconnecting…")
                : mood.label)
        } icon: {
            Circle()
                .fill(mood.isQuiet ? (model.streamConnected ? Color.green : Color.orange) : mood.tint)
                .frame(width: 8, height: 8)
                .accessibilityHidden(true)
        }
        if let err = model.lastError {
            Text(err)
                .font(.subheadline)
                .foregroundStyle(.secondary)
        }

        // Stale-build banner. Sits directly under the status row because it
        // reports the same class of fact ("what you're looking at isn't what
        // you think"), and it is PERSISTENT on purpose: the post-commit
        // notification that preceded it was transient, and a missed banner is
        // how this process once ran nine hours behind the installed build.
        if model.updateAvailable {
            Divider()
            Button {
                AppUpdateWatch.relaunch(requester: .button)
            } label: {
                Label(RelaunchProgress.shared.inProgress
                          ? RelaunchProgress.buttonTitle(inProgress: true,
                                                         waiting: RelaunchProgress.shared.waitingChats)
                          : RelaunchProgress.buttonTitle(inProgress: false, waiting: 0),
                      systemImage: "arrow.clockwise.circle")
            }
        }
        UpdaterMenuItem()  // packaged builds only; see UpdaterController
        // Always-available changelog (opt-in reading; the update banner links
        // it too, but release notes shouldn't vanish between updates).
        Button {
            model.pendingWindowCommand = "changelog"
            CommandemAppControl.restoreFromTray()
            CommandemApp.raiseOrOpen(openWindow, because: "tray.changelog")
        } label: {
            Label("What's new", systemImage: "sparkles")
        }

        // Primary action sits right after the status row, not buried
        // below the dashboard - it's the most-used entry point.
        Button {
            // Restore the full Dock app if we'd minimized to the tray, then
            // bring the window forward.
            CommandemAppControl.restoreFromTray()
            CommandemApp.raiseOrOpen(openWindow, because: "tray.open")
        } label: {
            Label("Open Commandem Window", systemImage: "macwindow")
        }
        .keyboardShortcut("o")

        Button { CommandemAppControl.minimizeToTray() } label: {
            Label("Minimize to Tray", systemImage: "arrow.down.right.and.arrow.up.left")
        }

        Button {
            CommandemApp.raiseOrOpen(openWindow, because: "tray.monitor")
            model.pendingMonitor = true
        } label: {
            Label(ProductWorkspace.monitor.title, systemImage: ProductWorkspace.monitor.systemImage)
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
                            CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: a.id, allow: true,
                                                          source: "app_menu")
                        }
                        Button("Deny") {
                            CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: a.id, allow: false,
                                                          source: "app_menu")
                        }
                    } label: {
                        Label("\(a.project): \(a.tool)", systemImage: "hand.raised.fill")
                    }
                }
            }
        }
        if !model.attentionProjects.isEmpty {
            Section(BucketLabel.attention.long) {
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

        // Configuration hub: multi-provider account profiles and reusable
        // One row: accounts, usage and switching live in the sidebar footer
        // menu. The Claude-only sign-in submenu that sat here is gone; the
        // account sheet covers it for every provider.
        Button("Accounts and Usage…") {
            model.pendingWindowCommand = "profileMenu"
            CommandemAppControl.restoreFromTray()
            CommandemApp.raiseOrOpen(openWindow, because: "tray.accounts")
        }

        // Lag instrument (dev mode only; absent otherwise): a 10 s `sample` of this
        // app plus a CPU snapshot, written under diagnostics/lag by the CLI, off
        // main. Never activates the app.
        if let lagTitle = LagCapture.menuItemTitle {
            Button(lagTitle) {
                let path = model.commandemPath
                Task.detached {
                    let message = await LagCapture.run(commandemPath: path)
                    await MainActor.run { model.flash(message) }
                }
            }
        }

        Divider()

        // Settings rolled into one submenu - Docker's "Settings… ⌘,".
        // The inline pickers/toggle were the bulk of the "amateurish"
        // top-level clutter; they belong one level down.
        Menu {
            Button {
                openConfiguration(.allSettings)
            } label: {
                Text("Open All Settings…")
            }
            Divider()
            Text("Quick controls")
            Toggle("Launch at Login", isOn: Binding(
                get: { LoginItem.isEnabled },
                set: { want in
                    do {
                        try LoginItem.setEnabled(want)
                        loginItemError = nil
                    } catch {
                        loginItemError = UserErrorText.describe(error, fallback: "Could not change the login item.")
                    }
                }))
            if let e = loginItemError {
                Text("login item: \(e)")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            Toggle("Global hotkey to summon Commandem (\(GlobalHotKey.label))", isOn: Binding(
                get: { GlobalHotKeyPrefs.enabled },
                set: { GlobalHotKeyPrefs.enabled = $0 }))
            Divider()
            HStack {
                Text("Default agent mode")
                Spacer()
                ModeMenu(mode: $defaultMode)
            }
            // Button rows, never Picker, anywhere inside this tray menu. A
            // Picker in menu content is an AppKitPopUpAdaptor (NSPopUpButton)
            // that a Menu's EAGER content build re-syncs on every evaluation,
            // resolving an uncached AX label per item -- and the tray menu is
            // always present, under every pane. The 2026-08-08 hang capture
            // put 204 samples in AppKitPopUpAdaptor.PlatformView.updateNSView
            // + 136 in PlatformItemList.Item.accessibilityEffectiveText.
            // .pickerStyle(.inline) does NOT remove the adaptor (proven,
            // c05a8c6); the fix is the same Button + menuCheck rows the
            // composer and mode menus already use. Guarded by
            // RenderStormGuardTests.testNoPickersInsideMenuContent.
            Section("Default model") {
                ForEach(ChatProviderModels.models(for: "claude", selected: defaultModel,
                                                  preferencesRaw: agentModelCatalog), id: \.self) { m in
                    Button { defaultModel = m } label: {
                        menuCheck(ChatProviderModels.label(m, agent: "claude",
                                                           preferencesRaw: agentModelCatalog),
                                  selected: defaultModel == m)
                    }
                }
            }
            Section("Default effort") {
                ForEach(ChatEffortPrefs.all, id: \.self) { e in
                    Button { defaultEffort = e } label: {
                        menuCheck(e, selected: defaultEffort == e)
                    }
                }
            }
            Divider()
            // Appearance: the aesthetic theme controls. Mode + accent apply
            // app-wide; presets set mode/accent/bubble in one click.
            Menu {
                // Button + menuCheck rows, not Picker: see the adaptor note
                // at the top of this Settings menu.
                Section("Mode") {
                    ForEach(AppearanceMode.allCases, id: \.self) { m in
                        Button { appearanceMode = m.rawValue } label: {
                            menuCheck(m.label, selected: appearanceMode == m.rawValue)
                        }
                    }
                }
                Section("Accent") {
                    // Aesthetic accents here; the CB-safe ones live in Accessibility.
                    ForEach(AccentChoice.allCases.filter { !$0.rawValue.hasPrefix("cb") }, id: \.self) { a in
                        Button { accentName = a.rawValue } label: {
                            menuCheck(a.label, selected: accentName == a.rawValue)
                        }
                    }
                }
                Divider()
                Menu("Theme presets") {
                    ForEach(ThemeCatalog.aesthetic) { p in
                        Button("\(themePreset == p.id ? "✔︎ " : "")\(p.name)") { ThemePrefs.apply(p) }
                    }
                }
                Divider()
                Section("Chat bubble color") {
                    ForEach(ChatAppearancePrefs.bubbleColors, id: \.self) { c in
                        Button { bubbleColor = c } label: {
                            menuCheck(c, selected: bubbleColor == c)
                        }
                    }
                }
                Section("Chat background") {
                    ForEach(ChatBackgroundCatalog.all) { bg in
                        Button { chatBackground = bg.id } label: {
                            menuCheck(bg.name, selected: chatBackground == bg.id)
                        }
                    }
                }
                Section("Chat font") {
                    ForEach(ChatAppearancePrefs.fontDesigns, id: \.self) { f in
                        Button { chatFontDesign = f } label: {
                            menuCheck(f, selected: chatFontDesign == f)
                        }
                    }
                }
                Section("Chat text size") {
                    ForEach(ChatAppearancePrefs.fontSizes, id: \.self) { s in
                        Button { chatFontSize = s } label: {
                            menuCheck(s + "%", selected: chatFontSize == s)
                        }
                    }
                }
                Section("Text animation") {
                    ForEach(ChatAppearancePrefs.animationSpeeds, id: \.self) { s in
                        Button { animationSpeed = s } label: {
                            menuCheck(s, selected: animationSpeed == s)
                        }
                    }
                }
            } label: {
                Label("Appearance", systemImage: "paintbrush")
            }
            // Accessibility: high-contrast + color-blind-safe presets, kept
            // separate from aesthetic themes (the Appearance/Accessibility
            // split macOS itself uses).
            Menu {
                // Status-color scheme: Standard (green/red/orange), Stoplight
                // (traffic-light green/yellow/red -- some read it faster), or
                // Color-blind safe (Okabe-Ito). Drives the sidebar dots + every
                // pass/fail/up/down color across the app.
                Section("Status colors") {
                    ForEach(StatusPaletteStyle.allCases) { s in
                        Button { statusStyle = s.rawValue } label: {
                            menuCheck(s.label, selected: statusStyle == s.rawValue)
                        }
                    }
                }
                Divider()
                Text("Higher contrast and color-blind-safe (Okabe-Ito) presets.")
                    .font(.subheadline).foregroundStyle(.secondary)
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
                .font(.subheadline)
                .foregroundStyle(.secondary)
        } label: {
            Label("Settings", systemImage: "gearshape")
        }

        Divider()

        Button {
            NSApplication.shared.terminate(nil)
        } label: {
            Label("Quit Commandem", systemImage: "power")
        }
        .keyboardShortcut("q")
    }

    @ViewBuilder
    private func projectRow(_ p: CommandemProject, icon: String,
                            tint: Color) -> some View {
        Menu {
            Button("Open in \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: p.name)))") { dispatch { CommandemDispatch.open(commandemPath: $0, project: p.name) } }
            Button("Open in VS Code") { dispatch { CommandemDispatch.openCode(commandemPath: $0, project: p.name) } }
            Button("Open Terminal") { dispatch { CommandemDispatch.openTerminal(commandemPath: $0, project: p.name) } }
            Divider()
            Button("Dismiss") { dispatch { CommandemDispatch.ack(commandemPath: $0, project: p.name) } }
            Menu("Snooze") {
                // Default first (the adopted settings.toml pref), then the set.
                let def = SnoozePrefs.defaultDuration
                Button("Snooze \(SnoozePrefs.label(for: def)) (default)") {
                    dispatch { CommandemDispatch.snooze(commandemPath: $0, project: p.name, duration: def) }
                }
                Divider()
                ForEach(SnoozePrefs.options.filter { $0.duration != def }, id: \.duration) { opt in
                    Button("Snooze \(opt.label)") {
                        dispatch { CommandemDispatch.snooze(commandemPath: $0, project: p.name, duration: opt.duration) }
                    }
                }
            }
        } label: {
            HStack {
                Image(systemName: icon)
                    .foregroundStyle(tint)
                Text(p.name)
                    .font(.system(.callout, weight: .medium))
                Spacer()
                Text(summary(of: p))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
    }

    /// Wrap a dispatch call in a guard against missing commandemPath.
    /// If commandem isn't located, the click silently no-ops; the UI
    /// already surfaces the disconnected state in the header rows.
    private func dispatch(_ action: (String) -> Void) {
        guard let path = model.commandemPath else { return }
        action(path)
    }

    private func openConfiguration(_ destination: ConfigurationDestination) {
        model.openConfiguration(destination)
        CommandemAppControl.restoreFromTray()
        CommandemApp.raiseOrOpen(openWindow, because: "tray.configuration")
    }
}

/// One-line state summary mirroring the Go side's projectStateSummary +
/// gitTag + ghTag tags. Kept short enough to read in a menubar row.
// sidebarDetail is the sidebar's one-line text, single source of
// truth shared by the live sidebar (CommandemWindowView.rowDetail) and
// the snapshot harness so the audit is faithful: full summary for
// attention/active rows; for quiet rows only a git note (the colored
// dot already says "quiet/fine" - restating "checks passing" is
// noise).
func sidebarDetail(_ p: CommandemProject, attention: Bool, active: Bool) -> String {
    if attention || active { return summary(of: p) }
    guard let g = p.git else { return "" }
    var bits: [String] = []
    if let a = g.ahead, a > 0 { bits.append("\(a) ahead") }
    if let b = g.behind, b > 0 { bits.append("\(b) behind") }
    if g.dirty == true { bits.append("uncommitted changes") }
    return bits.joined(separator: ", ")
}

// activityDate is a project's most recent activity time: the freshest of its
// last git commit, its last Claude session, and its last codex/Gemini session
// (agentActivity). Nil when none is known. Backs the "Last active" row status
// text (recencyText) -- a broader signal than the old Claude-only "recently
// active" (a project you committed to but never chatted in still floats up).
// It is a FACTUAL instant ("when did something last actually happen"); it
// intentionally does NOT know about a live chat that is presently waiting on
// you -- see activitySortDate for the ordering key that does.
//
// agentActivity joined 2026-10-13 (owner report: Textem showed "last action
// 10 days ago" -- its stale git commit + claude.lastActivity -- while a codex
// session for it was being written that same day; nothing here knew about
// non-claude agent sessions at all). See CommandemProject.agentActivity.
func activityDate(_ p: CommandemProject) -> Date? {
    var best: Date?
    // lastActionTime already merges commit + finished agent run (Go-side); pair
    // it with Claude session recency and codex/gemini session recency.
    // (git.lastCommitTime is a fallback for an older Go binary that doesn't
    // emit lastActionTime.) parseGoTime (not parse) is load-bearing here:
    // these are all Go-emitted timestamps, and a zero-value one
    // ("0001-01-01T00:00:00Z") parses to a real Date that is NOT a real
    // event -- see GoTime's doc comment in ISODateCache.swift.
    for iso in [p.lastActionTime, p.git?.lastCommitTime, p.claude?.lastActivity, p.agentActivity] {
        guard let d = ISODateCache.parseGoTime(iso) else { continue }
        if best == nil || d > best! { best = d }
    }
    return best
}

// activitySortDate is the ORDERING key for the sidebar's "Activity" sort mode
// (sortRaw == "recent"). It is activityDate PLUS two overrides, both
// BLOCKING-ON-YOU signals Go already computes as unbounded-in-time active/
// attention (rules.Bucket), so the sort agrees with the bucket it's sorting
// within:
//   - a live chat has finished a turn and is waiting on you
//     (claude.waitingInput)
//   - a tool-approval gate ("Allow bash?") is awaiting your Allow/Deny
//     (pendingApprovals > 0 -- rules.Bucket's TOP-ranked attention reason,
//     outranking even failing checks)
// Both sort as happening right now.
//
// This exists because activityDate alone is NOT a reliable proxy for "what am
// I actively working on": its inputs (last commit, last finished agent run,
// last Claude/codex/Gemini session write) are all PAST events, and an
// ordinary project can rack up a more recent one (an automated commit, a
// background agent run finishing) than a chat or approval gate you are
// actively blocked on but haven't answered in a while. The owner's
// 2026-10-12 report -- "only 1 chat session was active and it wasn't shown at
// the top of the list" -- was exactly this for waitingInput; the 2026-10-13
// report ("a project stuck waiting for a notification approval ... didn't
// move to the top") is the SAME gap for pendingApprovals, which until now was
// never decoded onto CommandemProject at all (see its doc comment) so there
// was no per-project signal to check here.
// The override is sort-only -- it never changes the displayed recency text,
// which stays the honest "last known activity" instant.
func activitySortDate(_ p: CommandemProject) -> Date {
    if p.hasWaitingChat { return Date() }
    if (p.pendingApprovals ?? 0) > 0 { return Date() }
    return activityDate(p) ?? .distantPast
}

// recencyText is a compact "3h ago" for the project's most recent activity, or
// "" when unknown.
func recencyText(_ p: CommandemProject) -> String {
    guard let d = activityDate(p) else { return "" }
    return compactAgo(Date().timeIntervalSince(d)) + " ago"
}

// lastActionLine is the sidebar's "last performed action" status: a live
// project shows its running summary (that IS the current action); otherwise the
// last git commit rendered as a plain action ("committed <subject>") plus
// recency. V2 will NL-summarize the subject via local NLP and fold in agent
// runs / deploys / check transitions.
func lastActionLine(_ p: CommandemProject, active: Bool) -> String {
    if active {
        let s = summary(of: p)
        if !s.isEmpty { return s }
    }
    // Prefer the on-device NL summary (V2b, already clean), else the Go-computed
    // multi-source action (commit OR finished agent run, already prefix-
    // stripped), else fall back to the git commit subject (older Go binary).
    var action = ""
    if let s = p.lastActionSummary, !s.isEmpty {
        action = clipText(s, 44)
    } else if let a = p.lastAction, !a.isEmpty {
        action = clipText(a, 44)
    } else if let subj = p.git?.lastCommitSubject, !subj.isEmpty {
        action = "committed " + clipText(stripConventionalPrefix(subj), 40)
    }
    guard !action.isEmpty else {
        return recencyText(p) // nothing to show -> recency alone (may be "")
    }
    // Recency FIRST: it's short and the most glanceable bit, so in a narrow
    // sidebar row the one-line truncation eats the action's tail, never the
    // "3h ago". "3h ago · committed <subject>".
    let recency = recencyText(p)
    return recency.isEmpty ? action : "\(recency) · \(action)"
}

// stripConventionalPrefix drops a Conventional Commits "type(scope): " prefix so
// the status reads as the action itself, not the commit grammar
// ("smart-reply chips..." not "feat(cli): smart-reply chips...").
func stripConventionalPrefix(_ s: String) -> String {
    if let r = s.range(of: #"^[a-zA-Z]+(\([^)]*\))?!?:\s+"#, options: .regularExpression) {
        return String(s[r.upperBound...])
    }
    return s
}

// clipText truncates to n characters with a trailing ellipsis, trimmed.
func clipText(_ s: String, _ n: Int) -> String {
    guard s.count > n else { return s }
    return String(s.prefix(max(1, n - 1))).trimmingCharacters(in: .whitespaces) + "…"
}

// sidebarHoverCardActionCap bounds fullActionText below. A read cap is not a
// render cap (the project's own "a read/IO cap is not a render cap" render
// doctrine): the hover card wraps and lays out whatever this returns, so an
// unbounded source (a pathological commit subject, a runaway task string)
// must never reach SidebarHoverCardView unbounded. Generous relative to the
// row's 44-char display clip -- the point is to show the REST of the
// message, not to re-impose the same budget -- but still finite.
let sidebarHoverCardActionCap = 320

// fullActionText is the hover card's UNTRUNCATED counterpart to
// lastActionLine's action portion: the SAME source precedence (the live
// summary when the project is active, else lastActionSummary, else
// lastAction, else the commit subject), bounded by sidebarHoverCardActionCap
// rather than the row's 44-char display clip. nil when there's nothing to
// show.
//
// Exists because the sidebar hover card previously carried NO action text at
// all -- only a bucket pill, git state, tags, and "Last activity <recency>"
// -- so hovering a row whose one-line status had been clipText-truncated
// gave no way to read the rest (owner report, 2026-10-28: "the mouseover for
// sidebar projects doesn't include the last action when that text is
// truncated and the user expects to be able to read the rest of the
// message somehow, which logically would be from the mouseover tooltip").
func fullActionText(_ p: CommandemProject, active: Bool) -> String? {
    if active {
        let s = summary(of: p)
        if !s.isEmpty { return clipText(s, sidebarHoverCardActionCap) }
    }
    if let s = p.lastActionSummary, !s.isEmpty {
        return clipText(s, sidebarHoverCardActionCap)
    }
    if let a = p.lastAction, !a.isEmpty {
        return clipText(a, sidebarHoverCardActionCap)
    }
    if let subj = p.git?.lastCommitSubject, !subj.isEmpty {
        return "committed " + clipText(stripConventionalPrefix(subj), sidebarHoverCardActionCap)
    }
    return nil
}

// sidebarRowDetail is the sidebar row's status line for the user-chosen status
// field. Single source of truth shared by the live sidebar (rowDetail) AND the
// snapshot harness, so the visual audit stays faithful. Attention rows always
// lead with their actionable reason; a live/running project leads with its
// summary (that IS its current action) for the action/recency/branch fields.
func sidebarRowDetail(_ p: CommandemProject, statusMode: String,
                      attention: Bool, active: Bool) -> String {
    if attention {
        if let s = p.suggest, !s.isEmpty { return s }
        return summary(of: p)
    }
    switch statusMode {
    case "custom":
        // Starship-style row template (customizable-surfaces phase 2):
        // token substitution over the same fields the fixed modes use.
        // Parsed per call but the template is a short string and rows are
        // already Equatable-skipped; a memo can come if RenderWatch says so.
        let tpl = UserDefaults.standard.string(forKey: "commandem.rowTemplate")
            ?? "{action}"
        return renderRowTemplate(tpl, p, active: active)
    case "recency":
        if active { let s = summary(of: p); if !s.isEmpty { return s } }
        return recencyText(p)
    case "git":
        return sidebarDetail(p, attention: false, active: active)
    case "branch":
        if active { let s = summary(of: p); if !s.isEmpty { return s } }
        return p.git?.branch ?? ""
    default: // "action" -- last performed action + recency
        return lastActionLine(p, active: active)
    }
}

// renderRowTemplate substitutes the documented row tokens. Unknown tokens
// pass through literally (visible, so a typo is diagnosable at a glance).
func renderRowTemplate(_ tpl: String, _ p: CommandemProject, active: Bool) -> String {
    var out = tpl
    let git = p.git
    let repl: [String: String] = [
        "{name}": p.name,
        "{branch}": git?.branch ?? "",
        "{ahead}": (git?.ahead).flatMap { $0 > 0 ? "\($0)↑" : "" } ?? "",
        "{behind}": (git?.behind).flatMap { $0 > 0 ? "\($0)↓" : "" } ?? "",
        "{dirty}": (git?.dirty ?? false) ? "●" : "",
        "{action}": lastActionLine(p, active: active),
        "{ago}": recencyText(p),
        "{tags}": (p.tags ?? []).joined(separator: ","),
        "{stall}": (p.stalled ?? false) ? "⏳stalled" : "",
    ]
    for (k, v) in repl { out = out.replacingOccurrences(of: k, with: v) }
    return out.replacingOccurrences(of: "  ", with: " ")
        .trimmingCharacters(in: .whitespaces)
}

// Lenient RFC3339(Nano) parser: the Go side emits time.RFC3339Nano
// (up to 9 fractional digits + numeric offset), which ISO8601DateFormatter
// won't reliably parse. Strip the fractional seconds and parse the
// stable second+offset form. POSIX locale so it's locale-independent.
private let commandemRFC3339: DateFormatter = {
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
// activity within the focus window with a 1h future-skew grace).
// Reason-aware so it works with zero Claude history. Ambient only -
// never a notification, never a bucket change. The window follows the
// settings.toml `focus_window` pref (PrefsSync, default 30m matching
// rules.defaultFocusWindow) -- it used to hardcode 30m while the CLI
// honored an env override, so the two surfaces could disagree about
// "working now"; the pref is visible to both, ending the divergence.
func focusMarker(_ p: CommandemProject, window: TimeInterval = PrefsSync.focusWindowSeconds) -> String? {
    if p.vscodeOpen == true {
        return "working (vs code)"
    }
    guard let iso = p.claude?.lastActivity, !iso.isEmpty else { return nil }
    // Memoized: this is another PER-ROW parse in the sidebar render path.
    guard let d = ISODateCache.parse(iso) else { return nil }
    let secs = Date().timeIntervalSince(d)
    guard secs < window, secs > -3600 else { return nil }
    return "working \(compactAgo(secs)) ago"
}

func summary(of p: CommandemProject) -> String {
    // An attention project leads with its actionable reason (rules.Suggest,
    // from the stream) so the dropdown says WHAT needs attention, not just state.
    if p.bucket == "attention", let s = p.suggest, !s.isEmpty {
        return s
    }
    var parts: [String] = []
    if p.hasWaitingChat {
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

// CommandemCommands populates the top-of-screen macOS app menu bar (a "Commands"
// menu + New Project under File). Each item opens the window if needed and asks
// it to run an action via model.pendingWindowCommand -- the same indirection the
// menubar dropdown uses, because Commands can't reach the window's @State.
struct CommandemCommands: Commands {
    @FocusedValue(\.commandemProject) private var focusedProject
    let model: CommandemModel
    @Environment(\.openWindow) private var openWindow

    var body: some Commands {
        // Cmd-W closed the WHOLE app (no window-close command existed, so
        // the default fell through to terminate) -- reported 2026-07-28.
        // Close the current chat/file tab in its focused pane, else the
        // window. The local key monitor uses the same current-window action.
        // App menu: opens the sidebar footer's menu from the keyboard.
        // Packaged builds only: renders nothing without the Sparkle keys.
        CommandGroup(after: .appInfo) { UpdaterMenuItem() }
        CommandGroup(after: .appSettings) {
            // The Configure menu, folded in after Settings.
            Button(ConfigurationDestination.profiles.title + "…") {
                run(ConfigurationDestination.profiles.windowCommand)
            }
            Button(ConfigurationDestination.loadouts.title + "…") {
                run(ConfigurationDestination.loadouts.windowCommand)
            }
            Button(ConfigurationDestination.security.title + " Settings…") {
                run(ConfigurationDestination.security.windowCommand)
            }
            Divider()
            Button("Accounts and Usage") { run("profileMenu") }
                .keyboardShortcut("u", modifiers: [.control, .command])
        }
        CommandGroup(replacing: .saveItem) {
            Button("Close Tab", action: CloseTabShortcut.performCurrent)
            .keyboardShortcut("w", modifiers: .command)
            Button(ReopenClosedTab.title, action: CloseTabShortcut.undoCurrent)
                .keyboardShortcut("t", modifiers: [.command, .shift])
        }
        CommandGroup(replacing: .newItem) {
            // Cmd+N is the NEW WINDOW gesture (opens a separate window --
            // native tab merging is off, see WindowFrameAutosaver). Replacing
            // .newItem had silently deleted SwiftUI's automatic New Window
            // item, so Cmd+N no-oped after the WindowGroup migration --
            // caught by the scripted gesture verification, not by eye. New
            // Project moves to Cmd+Shift+N.
            Button("New Window") { openWindow.requestMainWindow(because: "new-window-menu") }
                .keyboardShortcut("n", modifiers: .command)
            Button("New Project…") { run("add") }
                .keyboardShortcut("n", modifiers: [.command, .shift])
            Button("New Project (Guided)…") { run("guidedNew") }
            // Cmd+T: a new CHAT TAB (Mission 662's ChatTabStrip "+", which had
            // no keyboard shortcut -- owner request, 2026-10-08). Targets the
            // PRIMARY pane of the selected project; with a companion pane
            // open there is no per-pane keyboard-focus signal to route to the
            // other one (disclosed scope, not silently assumed).
            Button("New Chat Tab") { run("newChatTab") }
                .keyboardShortcut("t", modifiers: .command)
                .disabled(focusedProject == nil)
            // Option+Tab / Option+Shift+Tab: previous/next chat tab (owner
            // request, 2026-10-10, superseding the initial Cmd+Shift+[ / ]
            // chord). Pairs with the existing Ctrl+Tab recent-PROJECT
            // switcher: Ctrl+Tab moves between projects, Option+Tab between
            // a project's own chat tabs. Same primary-pane targeting as New
            // Chat Tab.
            //
            // NOT bound here via `.keyboardShortcut` (2026-10-13 fix): the
            // owner reported Option+Tab CREATED A NEW tab instead of
            // cycling. Verified live (ChatTabCycleController's doc comment
            // has the full root-cause chain) that when this CommandGroup's
            // key-equivalent match doesn't intercept the key -- the same
            // unreliability DesktopGestures/FindShortcut/ProjectSwitcher/
            // QuickOpenSheet already hit for a non-trivial modifier/key
            // combo -- the keystroke falls through to the chat composer's
            // NSTextView, where AppKit's OWN standard key binding resolves
            // Option+Tab to `insertTabIgnoringFieldEditor:`, a text-editing
            // command. (The premise "Option+Tab has no such claim," which
            // used to justify binding it here, was wrong: AppKit does have
            // one, inside any text view.) `ChatTabCycleController` is a raw
            // NSEvent local monitor, the same proven pattern as Ctrl+Tab's
            // ProjectSwitcherController, installed in CommandemWindow.swift
            // and seeing the keyDown before any key-equivalent or menu
            // dispatch. These Buttons stay (Quick Open / File-menu click
            // discoverability); only the unreliable keyboard binding moved.
            // Prev / next / search live in ChatTabMenuItems so a test can assert the set. Search has its
            // chord (Cmd-Option-A) in KeyBindings, dispatched by the same local monitor as the others.
            ForEach(ChatTabMenuItems.all, id: \.command) { item in
                Button(item.title) { run(item.command) }
                    .disabled(focusedProject == nil)
            }
        }
        // A real menu bar: the ~25 dialogs + tab switching + project dispatch
        // that were only reachable via the tray / palette / shortcuts now have
        // discoverable top menus. Each dispatches through pendingWindowCommand
        // (the window has the selection/tab @State a Commands block can't reach).
        // Add to the EXISTING (macOS-provided) View menu rather than declaring
        // our own CommandMenu("View") -- a second CommandMenu with the same name
        // produced TWO "View" menus in the menu bar. CommandGroup(after: .sidebar)
        // folds these items into the system View menu (after its sidebar/toolbar
        // toggles), so there's one.
        CommandGroup(after: .sidebar) {
            Divider()
            Button("Command Palette…") { run("palette") }
                .keyboardShortcut("k", modifiers: .command)
            Button("Show Message Info") { TranscriptTextView.showMessageInfoInKeyWindow() }
                .keyboardShortcut("i", modifiers: .command)
            Divider()
            // Sidebar navigation. Commandem is keyboard-first with 40+
            // projects and had NO keyboard path BETWEEN them: Cmd-1..9
            // switches tabs WITHIN a project, and the palette needs you to
            // type a name. Stepping through the list is the one motion a
            // sidebar should always support.
            //
            // Ctrl-Opt arrows rather than plain Cmd-arrows: Cmd-Up/Down are
            // taken by text navigation inside the composer, and a shortcut
            // that hijacks "jump to top of my draft" would be worse than no
            // shortcut.
            Button("Next Project") { run("project:next") }
                .keyboardShortcut(.downArrow, modifiers: [.control, .option])
            Button("Previous Project") { run("project:prev") }
                .keyboardShortcut(.upArrow, modifiers: [.control, .option])
            Button("Next Active Guard Member") { run("guard:next") }
                .keyboardShortcut("]", modifiers: [.control, .command])
            Button("Previous Active Guard Member") { run("guard:prev") }
                .keyboardShortcut("[", modifiers: [.control, .command])
            Divider()
            Group {
                // Every destination, in toolbar order (ToolbarShortcuts.menuOrder).
                ForEach(ToolbarShortcuts.menuOrder, id: \.rawValue) { tab in
                    Button(tab.displayName) { run("tab:\(tab.rawValue)") }
                }
            }
            Divider()
            Menu("Theme") {
                Button("Preview themes…") {
                    ThemePickerController.shared.show(commandemPath: model.commandemPath, onKept: { model.refreshThemes() })
                }
                Divider()
                Button("Presets (no theme)") {
                    Task { await ThemeStore.deactivate(commandemPath: model.commandemPath); model.refreshThemes() }
                }
                if !model.themeNames.isEmpty { Divider() }
                ForEach(model.themeNames, id: \.self) { name in
                    Button {
                        Task { _ = await ThemeStore.activate(name, commandemPath: model.commandemPath); model.refreshThemes() }
                    } label: {
                        if name == model.activeThemeName { menuCheck(name, selected: true) }
                        else { Text(name) }
                    }
                }
                Divider()
                Button("Import all from VS Code") {
                    Task { _ = await ThemeStore.importAllVSCode(commandemPath: model.commandemPath); model.refreshThemes() }
                }
            }
        }
        CommandMenu("Project") {
            Button("Open in \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: focusedProject ?? "")))") { run("openClaude") }
            Button("Open in VS Code") { run("openCode") }
            Button("Open in Terminal") { run("openTerminal") }
            Divider()
            Button("Previous Project") { run("prevProject") }
            Button("Next Project") { run("nextProject") }
        }
        CommandMenu("Agents") {
            Group {
                Button(ProductWorkspace.bridge.title + "…") { run("bridge") }
                Button(ProductWorkspace.review.title + "…") { run("review") }
                Button("Receipts…") { run("receipts") }
                Button(ProductWorkspace.commandCenter.title + "…") { run("commandCenter") }
            }
            Divider()
            Button("Approvals") { run("approvals") }
            Button("Peer Reviews…") { run("reviews") }
        }
        CommandMenu("Tools") {
            Group {
                Button("Usage") { run("usage") }
                Button("Health in " + ProductWorkspace.monitor.title) { run("monitor:projects") }
                Button(ProductWorkspace.monitor.title) { run("monitor") }
                Button(ProductWorkspace.fleet.title + "…") { run("fleet") }
                Button("Log") { run("activity") }
            }
            Divider()
            Group {
                Button("Insights…") { run("insights") }
                Button("Plan…") { run("roadmapBoard") }
                Button("Manage Groups…") { run("manageGroups") }
                Menu("Workspace") { WorkspaceMenuContent(model: model) }
                AdvancedToolsSubmenu { run($0) }
            }
        }
        CommandGroup(after: .windowArrangement) {
            Button("Minimize to Tray") { CommandemAppControl.minimizeToTray() }
                .keyboardShortcut("m", modifiers: [.command, .shift])
        }
        CommandGroup(replacing: .help) {
            Button("Keyboard Shortcuts…") { run("shortcuts") }
            Button("Commandem Help…") { run("help") }
            Divider()
            CLIInstallMenuItems()
        }
    }

    private func run(_ cmd: String) {
        model.queueWindowCommand(cmd, because: "menu.command")
        CommandemApp.raiseOrOpen(openWindow, because: "menu.command")
    }
}

// CommandemAppControl holds the Dock<->tray transitions, shared by the app menu
// bar (CommandemCommands) and the tray dropdown (MenuContent).
@MainActor
enum CommandemAppControl {
    // Minimize to the menu-bar (the polar-bear MenuBarExtra, top-right): hide
    // the window (not close it -- live chats/terminals survive), then drop the
    // Dock icon + the top menu bar so the menu-bar icon is the only presence.
    // Order matters: hiding while still .regular hides the windows reliably;
    // hiding AFTER going .accessory can leave the window on screen. Also
    // orderOut the main window(s) directly as a belt-and-suspenders.
    static func minimizeToTray() {
        MainWindowRegistry.shared.trayMinimized = true
        for w in NSApp.windows where w.isVisible && w.canBecomeMain {
            w.orderOut(nil)
        }
        NSApp.hide(nil)
        NSApp.setActivationPolicy(.accessory)
    }

    // Restore the full Dock app from the tray.
    static func restoreFromTray() {
        MainWindowRegistry.shared.trayMinimized = false
        NSApp.setActivationPolicy(.regular)
        NSApp.unhide(nil)
        NSApp.requestActivation(because: "restore-from-tray")
    }
}

// The Project menu follows the frontmost window, including multiple windows.
private struct CommandemProjectFocusKey: FocusedValueKey {
    typealias Value = String
}
extension FocusedValues {
    var commandemProject: String? {
        get { self[CommandemProjectFocusKey.self] }
        set { self[CommandemProjectFocusKey.self] = newValue }
    }
}


/// The agent account lists were read once at launch, so an account added
/// afterwards (in the app's own flow, which refreshes itself, or outside it)
/// never reached the menus. Re-read them whenever the app becomes active: one
/// `account list` per provider through the async runner, never in a view body,
/// no file watcher. Billing is re-checked only for providers whose accounts
/// changed.
@MainActor
func refreshAgentAccountsOnActivation(_ model: CommandemModel) {
    Task { @MainActor in
        let changed = await AgentAccountProfiles.refreshAll(commandemPath: model.commandemPath)
        for provider in changed where AccountBillingStore.providers.contains(provider) {
            await AccountBillingStore.refresh(
                provider: provider,
                accounts: AgentAccountProfiles.accounts(for: provider).map(\.name),
                commandemPath: model.commandemPath)
        }
    }
}
