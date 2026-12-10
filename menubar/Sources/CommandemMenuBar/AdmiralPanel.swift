import SwiftUI

// The Admiral side panel (Mission m-dba62cfd). The Admiral left the Commandem
// project's tab strip: it is a toolbar button on every screen that opens this
// drawer over the right edge of the window, above whatever is there (the
// content does not reflow). The panel shows the Lookout header, the open
// escalations by level and then the Admiral's own chat, reusing the ordinary
// chat view on the namespace the tab used, so history carries over. Shells
// render: every number comes from `commandem admiral status --json`.

/// Per-window panel state (open, pinned, width). Written only on a discrete
/// user action, never per message or per frame.
@MainActor
final class AdmiralPanelState: ObservableObject {
    static let minWidth: Double = 320
    static let maxWidth: Double = 720
    static let defaultWidth: Double = 400

    static func clamp(_ w: Double) -> Double { min(maxWidth, max(minWidth, w)) }

    @Published private(set) var isOpen = false
    @Published private(set) var isPinned = false
    @Published private(set) var width: Double = AdmiralPanelState.defaultWidth
    /// STRIP (today's side pane) is the default when nothing is saved.
    @Published private(set) var size: AdmiralPanelSize = .strip
    @Published private(set) var side: AdmiralPanelSide = .right

    private let defaults: UserDefaults
    private var windowID: String?
    private var defaultsObserver: NSObjectProtocol?

    init(defaults: UserDefaults = TestPrefsOverride.defaults) { self.defaults = defaults }

    /// The window's live panel model, for the soak harness to READ BACK the state
    /// it actually reached. Set only under COMMANDEM_SOAK; never read in normal use.
    static weak var soakProbe: AdmiralPanelState?

    private func key(_ name: String) -> String? {
        windowID.map { "commandem.admiralPanel.\($0).\(name)" }
    }

    /// Loads this window's remembered state. Called once the scene's id is known.
    func bind(windowID id: String) {
        guard windowID != id else { return }
        windowID = id
        if LiveSoak.enabled { Self.soakProbe = self }
        if let k = key("open"), defaults.object(forKey: k) != nil { isOpen = defaults.bool(forKey: k) }
        if let k = key("pinned"), defaults.object(forKey: k) != nil { isPinned = defaults.bool(forKey: k) }
        if let k = key("width"), defaults.object(forKey: k) != nil { width = Self.clamp(defaults.double(forKey: k)) }
        // Size and side: this window's own saved choice, else the last choice made in any window
        // (a window whose scene id did not survive a relaunch), else the Strip on the right.
        // Reads only; a stored "mini" or the old "pane" reads as Strip without rewriting the file.
        if let sz = key("size").flatMap({ AdmiralPanelSize.stored(defaults.string(forKey: $0)) })
            ?? AdmiralPanelSize.stored(defaults.string(forKey: AdmiralPanelPrefs.lastSizeKey)) { size = sz }
        if let sd = key("side").flatMap({ AdmiralPanelSide.stored(defaults.string(forKey: $0)) })
            ?? AdmiralPanelSide.stored(defaults.string(forKey: AdmiralPanelPrefs.lastSideKey)) { side = sd }
        if defaultsObserver == nil {
            defaultsObserver = NotificationCenter.default.addObserver(
                forName: AdmiralPanelPrefs.defaultsChanged, object: nil, queue: .main) { [weak self] _ in
                    MainActor.assumeIsolated { self?.adoptDefaults() }
            }
        }
    }

    deinit { if let o = defaultsObserver { NotificationCenter.default.removeObserver(o) } }

    /// Settings changed the default size or side: this window adopts it (a discrete change).
    func adoptDefaults() {
        if let sz = AdmiralPanelSize.stored(defaults.string(forKey: AdmiralPanelPrefs.lastSizeKey)) { setSize(sz, remember: false) }
        if let sd = AdmiralPanelSide.stored(defaults.string(forKey: AdmiralPanelPrefs.lastSideKey)) { setSide(sd, remember: false) }
    }

    /// The size control and shortcut. A closed panel opens at its current size
    /// first; an open one moves to the next size. Written on the discrete action.
    func cycleSize() {
        guard isOpen else { open(); return }
        setSize(size.next)
    }

    /// Window command prefix for the live-snapshot driver: "admiralSize:strip",
    /// "admiralSize:half", "admiralSize:wide" or "admiralSize:closed" (a retired
    /// "mini" or "pane" reads as the strip), and "admiralSide:left" / "admiralSide:right".
    static let sizeCommandPrefix = "admiralSize:"
    static let sideCommandPrefix = "admiralSide:"

    /// Applies a size command; false when the text is not one.
    @discardableResult
    func apply(sizeCommand c: String) -> Bool {
        if c.hasPrefix(Self.sideCommandPrefix) {
            guard let sd = AdmiralPanelSide.stored(String(c.dropFirst(Self.sideCommandPrefix.count))) else { return false }
            open(); setSide(sd)
            return true
        }
        guard c.hasPrefix(Self.sizeCommandPrefix) else { return false }
        let arg = String(c.dropFirst(Self.sizeCommandPrefix.count))
        if arg == "closed" { close(); return true }
        guard let sz = AdmiralPanelSize.stored(arg) else { return false }
        open(); setSize(sz)
        return true
    }

    /// A discrete choice (header control, shortcut, Escape). Written only when the value
    /// changes: this window's key, and the last-choice default new windows start from.
    func setSize(_ new: AdmiralPanelSize, remember: Bool = true) {
        guard size != new else { return }
        size = new
        if let k = key("size") { defaults.set(new.rawValue, forKey: k) }
        if remember { defaults.set(new.rawValue, forKey: AdmiralPanelPrefs.lastSizeKey) }
    }

    func setSide(_ new: AdmiralPanelSide, remember: Bool = true) {
        guard side != new else { return }
        side = new
        if let k = key("side") { defaults.set(new.rawValue, forKey: k) }
        if remember { defaults.set(new.rawValue, forKey: AdmiralPanelPrefs.lastSideKey) }
    }

    @Published private(set) var shortcutFocus = 0

    func open() { set(open: true) }
    func openAndFocus() {
        open()
        shortcutFocus &+= 1
    }

    func close() {
        // The Admiral lives in this panel, not in a tab strip, so its close is
        // remembered here for "Reopen Closed Tab" (ReopenClosedTab).
        if isOpen { ReopenClosedTab.noteAdmiralPanelClosed() }
        set(open: false)
    }
    func toggle() { set(open: !isOpen) }

    func setPinned(_ on: Bool) {
        isPinned = on
        if let k = key("pinned") { defaults.set(on, forKey: k) }
    }

    /// Commit a resize (end of a drag), not every frame.
    func commitWidth(_ w: Double) {
        width = Self.clamp(w)
        if let k = key("width") { defaults.set(width, forKey: k) }
    }

    /// Escape steps an unpinned open panel down one size (whole area, side
    /// pane, strip) and closes it from the strip. A pinned panel ignores it.
    /// Returns whether it handled the key.
    @discardableResult
    func escape() -> Bool {
        guard isOpen, !isPinned else { return false }
        if let smaller = size.smaller { setSize(smaller) } else { close() }
        return true
    }

    private func set(open on: Bool) {
        guard isOpen != on else { return }
        isOpen = on
        if on { ReopenClosedTab.consumeAdmiralPanel() }
        if let k = key("open") { defaults.set(on, forKey: k) }
    }
}

enum AdmiralToolbarBadge {
    /// "" for none, the count up to 9, then "9+".
    static func text(_ count: Int) -> String {
        count <= 0 ? "" : (count > 9 ? "9+" : String(count))
    }
}

/// One scrolled document of the open escalations, highest level first.
enum AdmiralEscalationText {
    static func document(_ escalations: [AdmiralEscalation]) -> AttributedString {
        var out = AttributedString()
        let levels = Dictionary(grouping: escalations.prefix(AdmiralWakePacket.maxListed)) { min(3, max(0, $0.level)) }
        for level in levels.keys.sorted(by: >) {
            let rows = levels[level] ?? []
            var head = AttributedString("Level \(level) (\(rows.count))\n")
            head.font = .caption.bold()
            out += head
            for e in rows {
                var line = AttributedString("\(e.project): \(e.subject)\n")
                line.font = .callout
                out += line
                if !e.evidence.isEmpty {
                    var ev = AttributedString(e.evidence + "\n")
                    ev.font = .caption
                    ev.foregroundColor = .secondary
                    out += ev
                }
            }
        }
        let extra = escalations.count - AdmiralWakePacket.maxListed
        if extra > 0 { out += AttributedString("and \(extra) more\n") }
        return out
    }
}

/// What the drawer shows where the Admiral chat goes when the chat cannot be hosted yet.
enum AdmiralChatPlaceholder {
    static func text(projectCount: Int) -> String {
        projectCount == 0
            ? "Add a project to start \(AdmiralBranding.name). Its chat lives inside one of your projects."
            : "Starting \(AdmiralBranding.name)..."
    }
}

/// The titlebar button: icon plus a badge with the open escalation count.
struct AdmiralToolbarButton: View {
    @ObservedObject var store: AdmiralStatusStore = .shared
    @ObservedObject var panel: AdmiralPanelState
    @ObservedObject private var greeting = AdmiralLaunchGreetingStore.shared
    /// Observed so the tooltip follows a remapped global shortcut.
    @ObservedObject private var shortcuts = AdmiralShortcutSettings.shared

    var body: some View {
        icon
            .popover(isPresented: Binding(get: { greeting.bubble != nil },
                                          set: { if !$0 { greeting.dismiss() } }),
                     arrowEdge: .bottom) {
                if let report = greeting.bubble {
                    AdmiralLaunchBubble(report: report) { greeting.dismiss(); panel.open() }
                }
            }
    }

    private var icon: some View {
        let badge = AdmiralToolbarBadge.text(store.openEscalationCount)
        return Button { panel.toggle() } label: {
            ZStack(alignment: .topTrailing) {
                AdmiralBadgeView(size: 18)
                if !badge.isEmpty {
                    Text(badge).font(.system(size: 9, weight: .bold)).foregroundStyle(.white)
                        .padding(.horizontal, 4).background(Capsule().fill(Color.red))
                        .offset(x: 8, y: -6)
                        .accessibilityIdentifier("commandcenter.toolbar.admiral.badge")
                }
            }
        }
        .buttonStyle(.borderless)
        .foregroundStyle(panel.isOpen ? Color.accentColor : .secondary)
        .accessibilityIdentifier("commandcenter.toolbar.admiral")
        .help(AdmiralHotkeyHelp.toolbar(global: shortcuts.selection))
    }
}

/// The drawer's content. The chat is injected so snapshots can stand in for it.
struct AdmiralPanelSurface<Chat: View>: View {
    @Environment(\.renderContext) private var renderContext
    @ObservedObject var store: AdmiralStatusStore
    @ObservedObject var deliverer: AdmiralWakeDeliverer
    @ObservedObject var steps: AdmiralStepsStore = .shared
    /// Both lists start collapsed to one line so the chat keeps the room.
    @StateObject private var sections = AdmiralSectionsState()
    /// Snapshot seam: render the sections already expanded. Production leaves it false.
    var startExpanded = false
    var startEscalationsExpanded = false
    /// Snapshot seam: the status strip's problem detail already open.
    var startShowingProblems = false
    var size: AdmiralPanelSize = .strip
    var side: AdmiralPanelSide = .right
    var containerWidth: Double = 1000
    var setSize: (AdmiralPanelSize) -> Void = { _ in }
    var setSide: (AdmiralPanelSide) -> Void = { _ in }
    var alertAction: (AdmiralAlertAction) -> Void = { _ in }
    let commandemPath: String?
    /// The app model for the Guard row's click route; nil in snapshots.
    var model: CommandemModel? = nil
    let deliver: @MainActor (String) -> Void
    let isPinned: Bool
    let setPinned: (Bool) -> Void
    let close: () -> Void
    /// Reloads the Admiral chat tab in place (nil hides the button, e.g. no host chat yet).
    var reload: (() -> Void)? = nil
    /// Pop out into its own window (nil hides the action).
    var popOut: (() -> Void)? = nil
    /// Set only in the popped-out window: the header shows Dock back instead of the size controls.
    var dockBack: (() -> Void)? = nil
    @ViewBuilder let chat: () -> Chat

    var body: some View {
        let context = renderContext.inPane("admiral")
        let _ = RenderWatch.tick("AdmiralPanelSurface", context: context)
        let layout = AdmiralPanelLayout.make(size: size, paneWidth: 400, containerWidth: containerWidth)
        VStack(spacing: 0) {
            controls
            AdmiralTabHeader(store: store, deliverer: deliverer, commandemPath: commandemPath,
                             deliver: deliver, compact: true, steps: steps,
                             startShowingProblems: startShowingProblems, model: model)
            if layout.sideBySide {
                HStack(spacing: 0) {
                    chat().frame(maxWidth: .infinity, maxHeight: .infinity)
                    Divider()
                    VStack(spacing: 0) {
                        alerts
                        AdmiralStepsSection(store: steps, expanded: Binding(get: { sections.stepsExpanded }, set: { sections.setSteps($0) }), maxListHeight: 320)
                        AdmiralEscalationsSection(store: store, expanded: Binding(get: { sections.escalationsExpanded }, set: { sections.setEscalations($0) }), maxListHeight: 280)
                        Spacer(minLength: 0)
                    }
                    .frame(width: AdmiralPanelLayout.wideSideWidth)
                }
            } else {
                alerts
                AdmiralStepsSection(store: steps, expanded: Binding(get: { sections.stepsExpanded }, set: { sections.setSteps($0) }))
                AdmiralEscalationsSection(store: store, expanded: Binding(get: { sections.escalationsExpanded }, set: { sections.setEscalations($0) }))
                Divider()
                chat().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .environment(\.renderContext, context)
        .accessibilityIdentifier("admiral.panel")
        .onAppear {
            if startExpanded { sections.setSteps(true) }
            if startEscalationsExpanded { sections.setEscalations(true) }
        }
    }

    private var alerts: some View {
        AdmiralAlertsSection(alerts: steps.queue.alerts, hidden: steps.queue.hiddenAlerts, onAction: alertAction, onHandle: { text in
            await AdmiralWakeWiring.sendHandoff(text)
        }, onHide: { action in
            Task { @MainActor in await steps.hide(action) }
        })
    }

    private var controls: some View {
        HStack(spacing: Space.sm) {
            if let dockBack {
                Button("Dock back", action: dockBack).buttonStyle(.borderless).foregroundStyle(.secondary)
                    .accessibilityIdentifier("admiral.panel.dockback")
            } else {
                AdmiralSizeControl(size: size, setSize: setSize, side: side, setSide: setSide, popOut: popOut)
            }
            Spacer(minLength: 0)
            Button { setPinned(!isPinned) } label: {
                Image(systemName: isPinned ? "pin.fill" : "pin")
            }
            .buttonStyle(.borderless)
            .foregroundStyle(isPinned ? Color.accentColor : .secondary)
            .accessibilityIdentifier("admiral.panel.pin")
            .probeLayoutFrame("admiral.panel.pin")
            .help(isPinned ? "Unpin: Escape steps the panel down again" : "Pin: keep the panel open while you work")
            if let reload {
                Button(action: reload) { Image(systemName: "arrow.clockwise") }
                    .buttonStyle(.borderless).foregroundStyle(.secondary)
                    .accessibilityIdentifier("admiral.panel.reload")
                    .probeLayoutFrame("admiral.panel.reload")
                    .help(AdmiralHotkeyHelp.reload)
            }
            if dockBack == nil {
            Button(action: close) { Image(systemName: side.hideSystemImage) }
                .buttonStyle(.borderless).foregroundStyle(.secondary)
                .accessibilityLabel(AdmiralHotkeyHelp.close)
                .accessibilityIdentifier("admiral.panel.close")
                .probeLayoutFrame("admiral.panel.close")
                .help(AdmiralHotkeyHelp.close)
            }
        }
        // A fixed band with the row centered in it. The row used to carry top
        // padding only, so its buttons sat on the band's bottom edge.
        .padding(.horizontal, Space.md)
        .frame(height: AdmiralPanelHeader.controlsBandHeight)
    }
}

/// Geometry of the Admiral panel's control row.
enum AdmiralPanelHeader {
    static let controlsBandHeight: CGFloat = 28
}

/// Wraps the detail column: draws the drawer over its right edge.
struct AdmiralPanelHost<Content: View>: View {
    @ObservedObject var panel: AdmiralPanelState
    let model: CommandemModel
    let registry: ChatRegistry
    @ViewBuilder let content: () -> Content
    @SceneStorage("commandem.admiralPanel.windowID") private var windowID = ""
    @State private var dragStart: Double?
    @State private var liveWidth: Double?

    var body: some View {
        content()
            .overlay {
                if panel.isOpen {
                    GeometryReader { geo in
                        drawer(containerWidth: geo.size.width)
                            .frame(width: geo.size.width, height: geo.size.height, alignment: panel.side.alignment)
                    }
                    .transition(.move(edge: panel.side.moveEdge))
                }
            }
            .background(sizeShortcut)
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.isOpen)
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.size)
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.side)
            .onAppear {
                if windowID.isEmpty { windowID = UUID().uuidString }
                panel.bind(windowID: windowID)
                AdmiralTab.removeFromStrips(paneKeys: model.projects.map { ChatRegistry.storageKey(for: $0.name) })
            }
    }

    /// Cmd-Option-. cycles the size (Cmd-Shift-. toggles the panel). Kept in
    /// this type, not in CommandemWindow, whose body is at the type-check ceiling.
    private var sizeShortcut: some View {
        Button("") { panel.cycleSize() }.keyboardShortcut(".", modifiers: [.command, .option])
            .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
    }

    /// The drawer content, built from the same live objects whether it is docked or in its own window.
    @ViewBuilder private func surfaceView(containerWidth: Double, size: AdmiralPanelSize, side: AdmiralPanelSide,
                                          dockBack: (() -> Void)?) -> some View {
        let names = model.projects.map(\.name)
        let host = AdmiralTab.hostProject(in: names)
        AdmiralPanelSurface(
                store: .shared, deliverer: .shared, size: size, side: side, containerWidth: containerWidth,
                setSize: { panel.setSize($0) }, setSide: { panel.setSide($0) },
                alertAction: openAlertAction,
                commandemPath: model.commandemPath, model: model,
                deliver: { text in
                    if let h = host, let ns = AdmiralTab.storedNamespace {
                        registry.chat(project: h, key: ns, agent: registry.viewState(project: h, key: ns).chatAgent).pendingDraft = text
                    }
                },
                isPinned: panel.isPinned, setPinned: { panel.setPinned($0) }, close: { panel.close() },
                reload: host.flatMap { h in AdmiralTab.storedNamespace.map { ns in { AdmiralReload.request(registry.viewState(project: h, key: ns)) } } },
                popOut: dockBack == nil ? { popOutAdmiral() } : nil, dockBack: dockBack) {
                if let h = host, let ns = AdmiralTab.storedNamespace {
                    ChatTabHost(project: h, model: model, paneChat: nil,
                                chatState: registry.viewState(project: h, key: ns),
                                chatRegistry: registry, namespace: ns,
                                openRoadmapRef: nil, onOpenCrossSearchResult: nil)
                        .environment(\.admiralShortcutFocus, panel.shortcutFocus)
                } else {
                    Text(AdmiralChatPlaceholder.text(projectCount: names.count)).foregroundStyle(.secondary)
                        .multilineTextAlignment(.center).padding(Space.md)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
    }

    /// Pop out (Mission m-f94b0e58): the Admiral in its own window, same live model.
    private func popOutAdmiral() {
        let surface = surfaceView(containerWidth: 600, size: .half, side: .right,
                                  dockBack: { PopOutController.shared.dock(.admiral) })
        PopOutController.shared.popOut(.admiral, content: PopOutThemed(content: surface))
    }

    private func drawer(containerWidth: Double) -> some View {
        let names = model.projects.map(\.name)
        let host = AdmiralTab.hostProject(in: names)
        let layout = AdmiralPanelLayout.make(size: panel.size, paneWidth: liveWidth ?? panel.width, containerWidth: containerWidth)
        let side = panel.side
        let handle = Rectangle().fill(Color.clear).frame(width: 6)
            .contentShape(Rectangle())
            .onHover { inside in if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() } }
            .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
                .onChanged { g in
                    let base = dragStart ?? panel.width
                    dragStart = base
                    liveWidth = AdmiralPanelState.clamp(base + side.dragSign * g.translation.width)
                }
                .onEnded { _ in
                    if let w = liveWidth { panel.commitWidth(w) }
                    dragStart = nil; liveWidth = nil
                })
            .accessibilityIdentifier("admiral.panel.resize")
        let core = surfaceView(containerWidth: containerWidth, size: panel.size, side: side, dockBack: nil)
        let surface = PopOutDockSlot(kind: .admiral) { core }
            .frame(width: layout.width.map { CGFloat($0) }, alignment: side.alignment)
            .frame(maxWidth: layout.width == nil ? .infinity : nil)
            .background(.regularMaterial)
            .overlay(alignment: side.innerAlignment) { AdmiralEdgeLine() }
            .shadow(color: .black.opacity(0.18), radius: 8, x: side.shadowX)
        // The resize handle sits on the panel's inner edge: left of a right dock, right of a left dock.
        return HStack(spacing: 0) {
            if side == .right {
                if layout.resizable { handle }
                surface
            } else {
                surface
                if layout.resizable { handle }
            }
        }
        .background(escapeKey)
    }

    private func openAlertAction(_ action: AdmiralAlertAction) {
        switch action.destination {
        case .accounts:
            model.openSettings(.agents)
        case .policy:
            model.openSettings(.security)
        case .project, .checks:
            guard let project = action.target, model.projects.contains(where: { $0.name == project }) else { return }
            if action.destination == .checks { registry.viewState(for: project).tab = .activity }
            model.navigate(to: project, reason: "opened from Admiral Alerts")
        }
    }

    @ViewBuilder private var escapeKey: some View {
        if !panel.isPinned {
            Button("") { panel.escape() }.keyboardShortcut(.cancelAction)
                .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
        }
    }
}
